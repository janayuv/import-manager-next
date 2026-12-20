package gmail_agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	gmailAgentConfigKey    = "gmail_agent_config"
	defaultCompanyID       = "comp_default"
	defaultPollingInterval = 15
	defaultLookbackDays    = 7
	maxLookbackDays        = 90
	maxPollingInterval     = 1440
)

// AIExtractor abstracts multimodal logistics email extraction (satisfied by *ai.Service).
type AIExtractor interface {
	ExtractLogisticsEmail(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error)
}

// VendorMemory abstracts hardened self-learning vendor memory (satisfied by *ai.Service).
type VendorMemory interface {
	ResolveOrCreateVendorProfile(senderHeader, entityKind, entityID, displayName string) (models.AIVendorProfile, error)
	ResolveExpenseTypeAlias(profileID, rawLabel string) (expenseTypeID, expenseTypeName string, applied *models.AppliedVendorRuleRef)
	BuildSanitizedVendorPromptBlock(profileID string) (string, []models.AppliedVendorRuleRef)
	RecordCorrectionEvent(in models.AICorrectionEventInput) (models.AICorrectionOutcome, error)
}

// ExpenseStager delegates expense invoice creation, server-side tax resolution, & attachment storage to *expenses.Service.
type ExpenseStager interface {
	ResolveExpenseTaxDefaults(serviceProviderID string, expenseTypeIDs []string) (models.ExpenseTaxResolution, error)
	CreateExpenseInvoice(req models.ExpenseInvoiceRequest) (models.ExpenseInvoice, error)
	UploadAttachment(expenseID, fileName, fileType, base64Data string) (models.ExpenseAttachment, error)
}

// BOEStager delegates BOE creation & attachment storage to *boe.Service.
type BOEStager interface {
	Create(in models.BOEDetailInput) (models.BOEDetail, error)
	SaveAttachmentWithCategory(calcID, boeID, docCategory, fileName string, content []byte) (models.BOEAttachment, error)
}

// PaymentStager delegates supplier payment creation & allocation to *payment_po.Service.
type PaymentStager interface {
	CreatePayment(input models.PaymentInput) (models.Payment, error)
}

// Service manages per-company Gmail OAuth2 authorization, polling configuration, and staging workflows.
type Service struct {
	db                   *sql.DB
	security             *security.Service
	audit                *audit.Service
	secrets              crypto.SecretStore
	restoreCtrl          *connection.RestoreControl
	aiExtractor          AIExtractor
	scheduledAIExtractor AIExtractor
	vendorMemory         VendorMemory
	expensesSvc          ExpenseStager
	boeSvc               BOEStager
	paymentPOSvc         PaymentStager
	companyID            string
	dbKey                string
	httpClient           *http.Client
	AuthBaseURL          string
	TokenURL             string
	APIBaseURL           string
	RedirectURI          string

	mu           sync.Mutex
	syncMu       sync.Mutex
	aiInFlightMu       sync.Mutex
	aiInFlight         map[string]bool
	proposalInFlightMu sync.Mutex
	proposalInFlight   map[string]bool
	pendingState       string
	oauthSrv     *http.Server
	oauthLn      net.Listener
	eventEmitter func(name string, data any)
}

func (s *Service) tryAcquireEmailAI(emailID string) bool {
	s.aiInFlightMu.Lock()
	defer s.aiInFlightMu.Unlock()
	if s.aiInFlight == nil {
		s.aiInFlight = make(map[string]bool)
	}
	if s.aiInFlight[emailID] {
		return false
	}
	s.aiInFlight[emailID] = true
	return true
}

func (s *Service) releaseEmailAI(emailID string) {
	s.aiInFlightMu.Lock()
	defer s.aiInFlightMu.Unlock()
	delete(s.aiInFlight, emailID)
}

func (s *Service) tryAcquireProposalApproval(proposalID string) bool {
	s.proposalInFlightMu.Lock()
	defer s.proposalInFlightMu.Unlock()
	if s.proposalInFlight == nil {
		s.proposalInFlight = make(map[string]bool)
	}
	if s.proposalInFlight[proposalID] {
		return false
	}
	s.proposalInFlight[proposalID] = true
	return true
}

func (s *Service) releaseProposalApproval(proposalID string) {
	s.proposalInFlightMu.Lock()
	defer s.proposalInFlightMu.Unlock()
	delete(s.proposalInFlight, proposalID)
}

// NewService creates a per-company Gmail AI Agent service.
func NewService(db *sql.DB, sec *security.Service, aud *audit.Service, secrets crypto.SecretStore, companyID string, dbKey string) *Service {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	cid := strings.TrimSpace(companyID)
	if cid == "" {
		cid = defaultCompanyID
	}
	return &Service{
		db:          db,
		security:    sec,
		audit:       aud,
		secrets:     secrets,
		companyID:   cid,
		dbKey:       dbKey,
		httpClient:  &http.Client{Transport: transport},
		AuthBaseURL: DefaultAuthBaseURL,
		TokenURL:    DefaultTokenURL,
		APIBaseURL:  DefaultAPIBaseURL,
		RedirectURI: DefaultRedirectURI,
	}
}

// SetDB rebinds the service to an active company database handle and company ID.
func (s *Service) SetDB(db *sql.DB, companyID string) {
	s.closeActiveOAuthListener()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db = db
	cid := strings.TrimSpace(companyID)
	if cid == "" {
		cid = defaultCompanyID
	}
	s.companyID = cid
	s.pendingState = ""
}

// SetRestoreControl attaches the process-wide RestoreControl barrier for sync and scheduled polling guards.
func (s *Service) SetRestoreControl(rc *connection.RestoreControl) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restoreCtrl = rc
}

// SetEventEmitter attaches an optional callback for emitting Wails UI events (e.g. gmail:prep_needed).
func (s *Service) SetEventEmitter(fn func(name string, data any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.eventEmitter = fn
}

// SetAIExtractor attaches the logistics AI extractor used for interactive and sync extraction.
func (s *Service) SetAIExtractor(ai AIExtractor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aiExtractor = ai
}

// SetScheduledAIExtractor attaches an optional scheduler-facing AI extractor (e.g. *ai.SystemLogisticsExtractor)
// used during unauthenticated background polling, falling back to SetAIExtractor when unset.
func (s *Service) SetScheduledAIExtractor(ai AIExtractor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scheduledAIExtractor = ai
}

// SetVendorMemory wires hardened self-learning vendor memory into Gmail Agent 2.0.
func (s *Service) SetVendorMemory(vm VendorMemory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vendorMemory = vm
}

// SetExpensesService wires *expenses.Service so STAGE_EXPENSE_BILL uses canonical validation, tax math, idempotency, allocation, and attachment storage.
func (s *Service) SetExpensesService(svc ExpenseStager) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expensesSvc = svc
}

// SetBOEService wires *boe.Service so STAGE_BOE and ATTACH_COMPLIANCE_DOC use canonical BOE validation, auditing, and boe_attachments storage.
func (s *Service) SetBOEService(svc BOEStager) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boeSvc = svc
}

// SetPaymentPOService wires *payment_po.Service so STAGE_PAYMENT uses canonical voucher numbering, allocations, and audit logging.
func (s *Service) SetPaymentPOService(svc PaymentStager) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paymentPOSvc = svc
}

func (s *Service) getAIExtractor(scheduled bool) AIExtractor {
	s.mu.Lock()
	defer s.mu.Unlock()
	if scheduled && s.scheduledAIExtractor != nil {
		return s.scheduledAIExtractor
	}
	return s.aiExtractor
}

func (s *Service) emitEvent(name string, data any) {
	s.mu.Lock()
	fn := s.eventEmitter
	s.mu.Unlock()
	if fn != nil {
		fn(name, data)
	}
}

func (s *Service) isRestoring() bool {
	s.mu.Lock()
	rc := s.restoreCtrl
	s.mu.Unlock()
	return rc != nil && rc.IsRestoring()
}

func (s *Service) activeDB() *sql.DB {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db
}

func (s *Service) activeCompanyID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.companyID == "" {
		return defaultCompanyID
	}
	return s.companyID
}

func gmailErr(msg string, err error) error {
	if err != nil {
		return fmt.Errorf("GMAIL_AGENT_ERROR: %s: %w", msg, err)
	}
	return fmt.Errorf("GMAIL_AGENT_ERROR: %s", msg)
}

func defaultConfig() models.GmailAgentConfig {
	return models.GmailAgentConfig{
		Enabled:                true,
		ReuseDriveOAuthClient:  true,
		AllowedSenders:         []string{},
		PollingIntervalMinutes: defaultPollingInterval,
		LookbackDays:           defaultLookbackDays,
	}
}

func normalizeAllowedSenders(senders []string) []string {
	seen := make(map[string]struct{}, len(senders))
	out := make([]string, 0, len(senders))
	for _, raw := range senders {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == "" {
			continue
		}
		if _, exists := seen[s]; exists {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func (s *Service) loadConfigUnlocked() (models.GmailAgentConfig, error) {
	return loadConfigFromDB(s.activeDB())
}

func loadConfigFromDB(db *sql.DB) (models.GmailAgentConfig, error) {
	cfg := defaultConfig()
	if db == nil {
		return cfg, nil
	}
	var raw string
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, gmailAgentConfigKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return cfg, gmailErr("read config", err)
	}
	if strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return defaultConfig(), nil
	}
	if cfg.AllowedSenders == nil {
		cfg.AllowedSenders = []string{}
	} else {
		cfg.AllowedSenders = normalizeAllowedSenders(cfg.AllowedSenders)
	}
	if cfg.LookbackDays <= 0 {
		cfg.LookbackDays = defaultLookbackDays
	} else if cfg.LookbackDays > maxLookbackDays {
		cfg.LookbackDays = maxLookbackDays
	}
	if cfg.PollingIntervalMinutes < 0 {
		cfg.PollingIntervalMinutes = 0
	} else if cfg.PollingIntervalMinutes > maxPollingInterval {
		cfg.PollingIntervalMinutes = maxPollingInterval
	}
	if normProvider, ok := ai.NormalizeSupportedProvider(cfg.AIProvider); ok {
		cfg.AIProvider = normProvider
	} else {
		cfg.AIProvider = ""
	}
	cfg.AIModel = strings.TrimSpace(cfg.AIModel)
	return cfg, nil
}

func (s *Service) saveConfigUnlocked(cfg models.GmailAgentConfig) error {
	db := s.activeDB()
	if db == nil {
		return gmailErr("database handle unavailable", nil)
	}
	if cfg.AllowedSenders == nil {
		cfg.AllowedSenders = []string{}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return gmailErr("marshal config", err)
	}
	if _, err := db.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		gmailAgentConfigKey, string(raw),
	); err != nil {
		return gmailErr("persist config", err)
	}
	return nil
}

// GetConfig returns the active company's Gmail AI Agent configuration from app_settings.
func (s *Service) GetConfig() (models.GmailAgentConfig, error) {
	if _, err := s.security.RequireAnyPermission(security.PermDataRead, security.PermBackupSettings); err != nil {
		return models.GmailAgentConfig{}, err
	}
	return s.loadConfigUnlocked()
}

// SaveConfig validates and persists Gmail AI Agent sender and polling settings while preserving sync state.
func (s *Service) SaveConfig(in models.SaveGmailAgentConfigInput) (models.GmailAgentConfig, error) {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return models.GmailAgentConfig{}, err
	}
	prev, err := s.loadConfigUnlocked()
	if err != nil {
		return models.GmailAgentConfig{}, err
	}

	polling := in.PollingIntervalMinutes
	if polling < 0 {
		polling = 0
	} else if polling > maxPollingInterval {
		polling = maxPollingInterval
	}

	lookback := in.LookbackDays
	if lookback <= 0 {
		lookback = defaultLookbackDays
	} else if lookback > maxLookbackDays {
		lookback = maxLookbackDays
	}

	aiProvider := ""
	if normProvider, ok := ai.NormalizeSupportedProvider(in.AIProvider); ok {
		aiProvider = normProvider
	}
	aiModel := strings.TrimSpace(in.AIModel)

	next := models.GmailAgentConfig{
		Enabled:                in.Enabled,
		ReuseDriveOAuthClient:  in.ReuseDriveOAuthClient,
		AllowedSenders:         normalizeAllowedSenders(in.AllowedSenders),
		PollingIntervalMinutes: polling,
		LookbackDays:           lookback,
		AIProvider:             aiProvider,
		AIModel:                aiModel,
		LastSyncAt:             prev.LastSyncAt,
		LastSyncStatus:         prev.LastSyncStatus,
		LastSyncError:          prev.LastSyncError,
		LastSyncNewCount:       prev.LastSyncNewCount,
	}

	if err := s.saveConfigUnlocked(next); err != nil {
		return models.GmailAgentConfig{}, err
	}
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("gmail_agent", "config", "UPSERT", sess.UserID, prev, next, nil)
	}
	return next, nil
}
