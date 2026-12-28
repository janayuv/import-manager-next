package tally

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/repositories"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe_entry"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/validation"
)

const (
	defaultCompanyID           = "comp_default"
	defaultReadTimeoutSeconds  = 10
	defaultWriteTimeoutSeconds = 15
	maxTimeoutSeconds          = 120
	EntryKindBoth              = "BOTH"
)

var activeLockStatuses = []string{"PUSHING", "PUSHED", "UNKNOWN", "INCIDENT", "MANUAL_DONE"}

const activeLockStatusSQL = "'PUSHING', 'PUSHED', 'UNKNOWN', 'INCIDENT', 'MANUAL_DONE'"

func isActiveLockStatus(status string) bool {
	for _, s := range activeLockStatuses {
		if s == status {
			return true
		}
	}
	return false
}

var errWaitingForCompanySwitch = errors.New("Waiting for company switch to finish")

// Service orchestrates Tally Prime master sync, name mapping, preview construction,
// 5-check pre-flight safety verification, offline XML export, and concurrency-safe live voucher pushes.
type Service struct {
	mu                sync.Mutex
	switching         bool
	pushInProgress    atomic.Bool
	db                *sql.DB
	companyID         string
	companyIDProvider func() string
	boeEntry          *boe_entry.Service
	sec               *security.Service
	audit             *audit.Service
	aiRunner          TallyAIRunner
	clientOpts        []ClientOption
}

// NewService constructs a Tally Prime integration Service.
func NewService(
	db *sql.DB,
	boeEntry *boe_entry.Service,
	sec *security.Service,
	aud *audit.Service,
	companyIDProvider func() string,
) *Service {
	cid := ""
	if companyIDProvider != nil {
		cid = strings.TrimSpace(companyIDProvider())
	}
	if cid == "" {
		cid = defaultCompanyID
	}
	return &Service{
		db:                db,
		companyID:         cid,
		companyIDProvider: companyIDProvider,
		boeEntry:          boeEntry,
		sec:               sec,
		audit:             aud,
	}
}

// SetClientOptions configures optional TallyClient options (primarily for test DNS injection).
func (s *Service) SetClientOptions(opts ...ClientOption) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clientOpts = append([]ClientOption(nil), opts...)
}

// IsPushInProgress reports whether a live Tally voucher push is currently holding the service mutex.
func (s *Service) IsPushInProgress() bool {
	return s.pushInProgress.Load()
}

// BeginDBSwitch waits for any active Tally push or operation to complete and blocks new
// calls until SetDB rebinds the service to the new company database.
func (s *Service) BeginDBSwitch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.switching = true
}

// SetDB rebinds the service to an active company database handle and company ID after waiting
// for any in-flight Tally push to complete, and recovers any stuck PUSHING rows to UNKNOWN.
func (s *Service) SetDB(db *sql.DB, companyID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.switching = false
	s.db = db
	cid := strings.TrimSpace(companyID)
	if cid == "" && s.companyIDProvider != nil {
		cid = strings.TrimSpace(s.companyIDProvider())
	}
	if cid == "" {
		cid = defaultCompanyID
	}
	s.companyID = cid
	if db != nil {
		_ = s.recoverInterruptedPushesLocked(db)
	}
}

// RecoverInterruptedPushes transitions any crash-interrupted PUSHING rows in the active DB to UNKNOWN.
func (s *Service) RecoverInterruptedPushes() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	return s.recoverInterruptedPushesLocked(s.db)
}

func (s *Service) recoverInterruptedPushesLocked(db *sql.DB) error {
	if db == nil {
		return nil
	}
	const recoveryMsg = "Interrupted before Tally response was received; run Verify in Tally"
	for _, table := range []string{"tally_voucher_logs", "tally_expense_logs", "tally_payment_logs"} {
		query := fmt.Sprintf(`
			UPDATE %s
			SET status = 'UNKNOWN',
			    error_message = CASE
			        WHEN COALESCE(error_message, '') = '' THEN ?
			        ELSE error_message
			    END
			WHERE status = 'PUSHING'`, table)
		if _, err := db.Exec(query, recoveryMsg); err != nil {
			return fmt.Errorf("recover interrupted %s pushes: %w", table, err)
		}
	}
	return nil
}

func (s *Service) resolveCompanyIDLocked() string {
	cid := strings.TrimSpace(s.companyID)
	if cid == "" && s.companyIDProvider != nil {
		cid = strings.TrimSpace(s.companyIDProvider())
	}
	if cid == "" {
		cid = defaultCompanyID
	}
	return cid
}

func (s *Service) newTallyClient(settings models.TallySettings) (*TallyClient, error) {
	readSec := settings.ReadTimeoutSec
	if readSec <= 0 {
		readSec = defaultReadTimeoutSeconds
	}
	writeSec := settings.WriteTimeoutSec
	if writeSec <= 0 {
		writeSec = defaultWriteTimeoutSeconds
	}
	serverURL := strings.TrimSpace(settings.ServerURL)
	if serverURL == "" {
		serverURL = "http://localhost:9000"
	}
	return NewTallyClient(
		serverURL,
		time.Duration(readSec)*time.Second,
		time.Duration(writeSec)*time.Second,
		s.clientOpts...,
	)
}

func (s *Service) requirePerm(perm string) (security.SessionInfo, error) {
	if s.sec == nil {
		return security.SessionInfo{UserID: "system", Role: string(security.RoleAdministrator)}, nil
	}
	return s.sec.RequirePermission(perm)
}

// GetSettings returns the singleton Tally Prime configuration for the active company.
func (s *Service) GetSettings() (models.TallySettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallySettings{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return models.TallySettings{}, err
	}
	db := s.db
	if db == nil {
		return models.TallySettings{}, errors.New("database is not initialized")
	}
	return loadTallySettings(db)
}

// SaveSettings validates and updates Tally Prime integration settings inside a transaction with audit logging.
// Toggling live_push_enabled requires the Administrator role.
func (s *Service) SaveSettings(in models.TallySettingsInput) (models.TallySettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallySettings{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallySettings{}, err
	}
	db := s.db
	if db == nil {
		return models.TallySettings{}, errors.New("database is not initialized")
	}

	serverURL := strings.TrimSpace(in.ServerURL)
	if serverURL == "" {
		serverURL = "http://localhost:9000"
	}
	if err := ValidateTallyServerURL(serverURL); err != nil {
		return models.TallySettings{}, err
	}

	lockDateNorm := ""
	if raw := strings.TrimSpace(in.TallyLockDate); raw != "" {
		norm, dErr := validation.NormalizeDate(raw)
		if dErr != nil || norm == "" {
			return models.TallySettings{}, fmt.Errorf("invalid tally lock date %q", raw)
		}
		lockDateNorm = norm
	}

	invRefType := normalizeRefType(in.InvoiceSupplierRefType, "New Ref")
	if invRefType == "" {
		return models.TallySettings{}, fmt.Errorf("invalid invoiceSupplierRefType %q (allowed: New Ref, Agst Ref)", in.InvoiceSupplierRefType)
	}
	boeRefType := normalizeRefType(in.BOEAdvanceRefType, "New Ref")
	if boeRefType == "" {
		return models.TallySettings{}, fmt.Errorf("invalid boeAdvanceRefType %q (allowed: New Ref, Agst Ref)", in.BOEAdvanceRefType)
	}

	readTimeout := clampTimeout(in.ReadTimeoutSec, defaultReadTimeoutSeconds)
	writeTimeout := clampTimeout(in.WriteTimeoutSec, defaultWriteTimeoutSeconds)

	expDefaultVchDate := strings.ToUpper(strings.TrimSpace(in.ExpenseDefaultVoucherDate))
	if expDefaultVchDate == "" {
		expDefaultVchDate = DefaultVoucherDateToday
	}
	switch expDefaultVchDate {
	case DefaultVoucherDateToday, DefaultVoucherDateVendorInvoice, DefaultVoucherDateCHAInvoice:
	default:
		return models.TallySettings{}, fmt.Errorf("invalid expenseDefaultVoucherDate %q (allowed: TODAY, VENDOR_INVOICE, CHA_INVOICE)", in.ExpenseDefaultVoucherDate)
	}

	expLineRefSource := strings.ToUpper(strings.TrimSpace(in.ExpenseLineRefSource))
	if expLineRefSource == "" {
		expLineRefSource = RefSourceAuto
	}
	switch expLineRefSource {
	case RefSourceAuto, RefSourceShipmentInvoice, RefSourceVendorInvoice:
	default:
		return models.TallySettings{}, fmt.Errorf("invalid expenseLineRefSource %q (allowed: AUTO, SHIPMENT_INVOICE, VENDOR_INVOICE)", in.ExpenseLineRefSource)
	}

	expGoLiveNorm := ""
	if raw := strings.TrimSpace(in.ExpenseGoLiveDate); raw != "" {
		norm, dErr := validation.NormalizeDate(raw)
		if dErr != nil || norm == "" {
			return models.TallySettings{}, fmt.Errorf("invalid expense go-live date %q", raw)
		}
		expGoLiveNorm = norm
	}

	before, err := loadTallySettings(db)
	if err != nil {
		return models.TallySettings{}, err
	}

	isAdmin := strings.EqualFold(strings.TrimSpace(sess.Role), string(security.RoleAdministrator))
	if in.LivePushEnabled != before.LivePushEnabled && !isAdmin {
		return models.TallySettings{}, errors.New("only an Administrator can enable or disable live Tally push")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	livePushInt := 0
	if in.LivePushEnabled {
		livePushInt = 1
	}
	requireDeliveryInt := 0
	if in.RequireDeliveryForPush {
		requireDeliveryInt = 1
	}
	aiStrictInt := 0
	if in.AIFirewallStrictBlock {
		aiStrictInt = 1
	}
	liveDupInt := 0
	if in.LiveDuplicateCheckEnabled {
		liveDupInt = 1
	}
	aiFirewallInt := 0
	if in.AIFirewallEnabled {
		aiFirewallInt = 1
	}

	after := models.TallySettings{
		ID:                        1,
		ServerURL:                 serverURL,
		TallyCompanyName:          strings.TrimSpace(in.TallyCompanyName),
		TallyCompanyGUID:          strings.TrimSpace(in.TallyCompanyGUID),
		TallyLockDate:             lockDateNorm,
		InvoiceVoucherType:        defaultIfEmpty(in.InvoiceVoucherType, "Purchase"),
		BOEVoucherType:            defaultIfEmpty(in.BOEVoucherType, "Import Purchases"),
		DefaultPurchaseLedger:     defaultIfEmpty(in.DefaultPurchaseLedger, "Raw Materials - Imported"),
		IGSTLedger:                defaultIfEmpty(in.IGSTLedger, "IGST Receivable (IMPORT)"),
		CustomsDutyLedger:         defaultIfEmpty(in.CustomsDutyLedger, "Customs Duty Paid(Raw Matl)"),
		CustomsAdvanceLedger:      defaultIfEmpty(in.CustomsAdvanceLedger, "Customs Duty Advance"),
		BOERefPrefix:              strings.TrimSpace(in.BOERefPrefix),
		InvoiceSupplierRefType:    invRefType,
		BOEAdvanceRefType:         boeRefType,
		ReadTimeoutSec:            readTimeout,
		WriteTimeoutSec:           writeTimeout,
		LivePushEnabled:           in.LivePushEnabled,
		RequireDeliveryForPush:    in.RequireDeliveryForPush,
		AIFirewallStrictBlock:     in.AIFirewallStrictBlock,
		LiveDuplicateCheckEnabled: in.LiveDuplicateCheckEnabled,
		AIFirewallEnabled:         in.AIFirewallEnabled,
		ExpenseVoucherType:        defaultIfEmpty(in.ExpenseVoucherType, "Expenses Journal"),
		ExpenseCGSTLedger:         defaultIfEmpty(in.ExpenseCGSTLedger, "CGST Receivable"),
		ExpenseSGSTLedger:         defaultIfEmpty(in.ExpenseSGSTLedger, "SGST Receivable"),
		ExpenseIGSTLedger:         defaultIfEmpty(in.ExpenseIGSTLedger, "IGST Receivable"),
		ExpenseTDSLedger:          defaultIfEmpty(in.ExpenseTDSLedger, "TDS - Contract"),
		ExpenseRoundOffLedger:     defaultIfEmpty(in.ExpenseRoundOffLedger, "Round Off"),
		ExpenseDefaultVoucherDate: expDefaultVchDate,
		ExpenseLineRefSource:      expLineRefSource,
		ExpenseNarrationTemplate:  defaultIfEmpty(in.ExpenseNarrationTemplate, DefaultExpenseNarrationTemplate),
		ExpenseGoLiveDate:         expGoLiveNorm,
		PaymentVoucherType:        defaultIfEmpty(in.PaymentVoucherType, defaultIfEmpty(before.PaymentVoucherType, "Payment")),
		ForexGainLedger:           defaultIfEmpty(in.ForexGainLedger, defaultIfEmpty(before.ForexGainLedger, "Foreign Exchange Gain")),
		ForexLossLedger:           defaultIfEmpty(in.ForexLossLedger, defaultIfEmpty(before.ForexLossLedger, "Foreign Exchange Loss")),
		BankChargesLedger:         defaultIfEmpty(in.BankChargesLedger, defaultIfEmpty(before.BankChargesLedger, "Bank Charges")),
		LastSyncedAt:              before.LastSyncedAt,
		UpdatedAt:                 now,
		UpdatedBy:                 sess.UserID,
	}

	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if _, execErr := tx.Exec(`
			INSERT INTO tally_settings (
				id, server_url, tally_company_name, tally_company_guid, tally_lock_date,
				invoice_voucher_type, boe_voucher_type, default_purchase_ledger, igst_ledger,
				customs_duty_ledger, customs_advance_ledger, boe_ref_prefix,
				invoice_supplier_ref_type, boe_advance_ref_type, read_timeout_sec, write_timeout_sec,
				live_push_enabled, require_delivery_for_push, ai_firewall_strict_block,
				live_duplicate_check_enabled, ai_firewall_enabled,
				expense_voucher_type, expense_cgst_ledger, expense_sgst_ledger, expense_igst_ledger,
				expense_tds_ledger, expense_round_off_ledger, expense_default_voucher_date,
				expense_line_ref_source, expense_narration_template, expense_go_live_date,
				payment_voucher_type, forex_gain_ledger, forex_loss_ledger, bank_charges_ledger,
				last_synced_at, updated_at, updated_by
			) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				server_url = excluded.server_url,
				tally_company_name = excluded.tally_company_name,
				tally_company_guid = excluded.tally_company_guid,
				tally_lock_date = excluded.tally_lock_date,
				invoice_voucher_type = excluded.invoice_voucher_type,
				boe_voucher_type = excluded.boe_voucher_type,
				default_purchase_ledger = excluded.default_purchase_ledger,
				igst_ledger = excluded.igst_ledger,
				customs_duty_ledger = excluded.customs_duty_ledger,
				customs_advance_ledger = excluded.customs_advance_ledger,
				boe_ref_prefix = excluded.boe_ref_prefix,
				invoice_supplier_ref_type = excluded.invoice_supplier_ref_type,
				boe_advance_ref_type = excluded.boe_advance_ref_type,
				read_timeout_sec = excluded.read_timeout_sec,
				write_timeout_sec = excluded.write_timeout_sec,
				live_push_enabled = excluded.live_push_enabled,
				require_delivery_for_push = excluded.require_delivery_for_push,
				ai_firewall_strict_block = excluded.ai_firewall_strict_block,
				live_duplicate_check_enabled = excluded.live_duplicate_check_enabled,
				ai_firewall_enabled = excluded.ai_firewall_enabled,
				expense_voucher_type = excluded.expense_voucher_type,
				expense_cgst_ledger = excluded.expense_cgst_ledger,
				expense_sgst_ledger = excluded.expense_sgst_ledger,
				expense_igst_ledger = excluded.expense_igst_ledger,
				expense_tds_ledger = excluded.expense_tds_ledger,
				expense_round_off_ledger = excluded.expense_round_off_ledger,
				expense_default_voucher_date = excluded.expense_default_voucher_date,
				expense_line_ref_source = excluded.expense_line_ref_source,
				expense_narration_template = excluded.expense_narration_template,
				expense_go_live_date = excluded.expense_go_live_date,
				payment_voucher_type = excluded.payment_voucher_type,
				forex_gain_ledger = excluded.forex_gain_ledger,
				forex_loss_ledger = excluded.forex_loss_ledger,
				bank_charges_ledger = excluded.bank_charges_ledger,
				updated_at = excluded.updated_at,
				updated_by = excluded.updated_by`,
			after.ServerURL, after.TallyCompanyName, after.TallyCompanyGUID, after.TallyLockDate,
			after.InvoiceVoucherType, after.BOEVoucherType, after.DefaultPurchaseLedger, after.IGSTLedger,
			after.CustomsDutyLedger, after.CustomsAdvanceLedger, after.BOERefPrefix,
			after.InvoiceSupplierRefType, after.BOEAdvanceRefType, after.ReadTimeoutSec, after.WriteTimeoutSec,
			livePushInt, requireDeliveryInt, aiStrictInt, liveDupInt, aiFirewallInt,
			after.ExpenseVoucherType, after.ExpenseCGSTLedger, after.ExpenseSGSTLedger, after.ExpenseIGSTLedger,
			after.ExpenseTDSLedger, after.ExpenseRoundOffLedger, after.ExpenseDefaultVoucherDate,
			after.ExpenseLineRefSource, after.ExpenseNarrationTemplate, after.ExpenseGoLiveDate,
			after.PaymentVoucherType, after.ForexGainLedger, after.ForexLossLedger, after.BankChargesLedger,
			after.LastSyncedAt, after.UpdatedAt, after.UpdatedBy,
		); execErr != nil {
			return fmt.Errorf("save tally_settings: %w", execErr)
		}
		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(tx, "tally_settings", "1", "UPDATE", sess.UserID, before, after, nil); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.TallySettings{}, err
	}
	return after, nil
}

// GetMappings returns all configured supplier-to-ledger and goods-category-to-purchase-ledger mappings.
func (s *Service) GetMappings() (models.TallyMappingsBundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyMappingsBundle{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return models.TallyMappingsBundle{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyMappingsBundle{}, errors.New("database is not initialized")
	}
	return loadMappingsBundle(db)
}

// SaveMappings persists supplier and goods-category Tally ledger mappings inside a transaction with audit logging.
func (s *Service) SaveMappings(in models.TallyMappingsInput) (models.TallyMappingsBundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyMappingsBundle{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyMappingsBundle{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyMappingsBundle{}, errors.New("database is not initialized")
	}

	before, err := loadMappingsBundle(db)
	if err != nil {
		return models.TallyMappingsBundle{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		for _, sm := range in.SupplierMappings {
			sid := strings.TrimSpace(sm.SupplierID)
			if sid == "" {
				return errors.New("supplier mapping supplierId is required")
			}
			ledger := strings.TrimSpace(sm.TallyLedgerName)
			if ledger == "" {
				if _, dErr := tx.Exec(`DELETE FROM tally_supplier_mappings WHERE supplier_id = ?`, sid); dErr != nil {
					return fmt.Errorf("delete supplier mapping %q: %w", sid, dErr)
				}
				continue
			}
			if _, uErr := tx.Exec(`
				INSERT INTO tally_supplier_mappings (id, supplier_id, tally_ledger_name, updated_at, updated_by)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(supplier_id) DO UPDATE SET
					tally_ledger_name = excluded.tally_ledger_name,
					updated_at = excluded.updated_at,
					updated_by = excluded.updated_by`,
				uuid.NewString(), sid, ledger, now, sess.UserID,
			); uErr != nil {
				return fmt.Errorf("upsert supplier mapping %q: %w", sid, uErr)
			}
		}

		for _, cm := range in.CategoryMappings {
			cat := strings.TrimSpace(cm.GoodsCategory)
			if cat == "" {
				return errors.New("category mapping goodsCategory is required")
			}
			ledger := strings.TrimSpace(cm.TallyPurchaseLedger)
			if ledger == "" {
				if _, dErr := tx.Exec(`DELETE FROM tally_category_mappings WHERE goods_category = ? COLLATE NOCASE`, cat); dErr != nil {
					return fmt.Errorf("delete category mapping %q: %w", cat, dErr)
				}
				continue
			}
			if _, uErr := tx.Exec(`
				INSERT INTO tally_category_mappings (id, goods_category, tally_purchase_ledger, updated_at, updated_by)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(goods_category) DO UPDATE SET
					tally_purchase_ledger = excluded.tally_purchase_ledger,
					updated_at = excluded.updated_at,
					updated_by = excluded.updated_by`,
				uuid.NewString(), cat, ledger, now, sess.UserID,
			); uErr != nil {
				return fmt.Errorf("upsert category mapping %q: %w", cat, uErr)
			}
		}

		afterTx, aLoadErr := loadMappingsBundleTx(tx)
		if aLoadErr != nil {
			return aLoadErr
		}
		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(tx, "tally_mappings", "bulk", "UPDATE", sess.UserID, before, afterTx, nil); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.TallyMappingsBundle{}, err
	}
	return loadMappingsBundle(db)
}

// GetCachedMasters returns cached Tally ledgers and voucher types synced into SQLCipher.
func (s *Service) GetCachedMasters() (models.TallyCachedMasters, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyCachedMasters{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return models.TallyCachedMasters{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyCachedMasters{}, errors.New("database is not initialized")
	}

	ledgers, err := loadCachedLedgers(db)
	if err != nil {
		return models.TallyCachedMasters{}, err
	}
	vtypes, err := loadCachedVoucherTypes(db)
	if err != nil {
		return models.TallyCachedMasters{}, err
	}
	settings, err := loadTallySettings(db)
	if err != nil {
		return models.TallyCachedMasters{}, err
	}

	return models.TallyCachedMasters{
		Ledgers:      ledgers,
		VoucherTypes: vtypes,
		LastSyncedAt: settings.LastSyncedAt,
	}, nil
}

// TestConnection tests read-only XML-over-HTTP connectivity against Tally Prime and lists loaded companies.
func (s *Service) TestConnection(serverURL string, readTimeoutSec int) (models.TallyConnectionResult, error) {
	s.mu.Lock()
	if s.switching {
		s.mu.Unlock()
		return models.TallyConnectionResult{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermTallyPush); err != nil {
		s.mu.Unlock()
		return models.TallyConnectionResult{}, err
	}
	db := s.db
	if db == nil {
		s.mu.Unlock()
		return models.TallyConnectionResult{}, errors.New("database is not initialized")
	}
	settings, err := loadTallySettings(db)
	if err != nil {
		s.mu.Unlock()
		return models.TallyConnectionResult{}, err
	}
	if strings.TrimSpace(serverURL) != "" {
		settings.ServerURL = strings.TrimSpace(serverURL)
	}
	if readTimeoutSec > 0 {
		settings.ReadTimeoutSec = clampTimeout(readTimeoutSec, defaultReadTimeoutSeconds)
	}
	client, err := s.newTallyClient(settings)
	s.mu.Unlock()
	if err != nil {
		return models.TallyConnectionResult{}, err
	}

	companies, callErr := client.GetLoadedCompanies(context.Background())
	if callErr != nil {
		return models.TallyConnectionResult{
			Connected: false,
			ServerURL: settings.ServerURL,
			Message:   callErr.Error(),
		}, nil
	}

	return models.TallyConnectionResult{
		Connected:       true,
		ServerURL:       settings.ServerURL,
		LoadedCompanies: companies,
		Message:         fmt.Sprintf("Connected to Tally Prime (%d loaded company/companies)", len(companies)),
	}, nil
}

// SyncFromTally fetches loaded companies, Ledgers, and VoucherTypes read-only from Tally Prime
// and refreshes the local SQLCipher cache tables.
func (s *Service) SyncFromTally() (models.TallySyncResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallySyncResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallySyncResult{}, err
	}
	db := s.db
	if db == nil {
		return models.TallySyncResult{}, errors.New("database is not initialized")
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return models.TallySyncResult{}, err
	}
	client, err := s.newTallyClient(settings)
	if err != nil {
		return models.TallySyncResult{}, err
	}

	ctx := context.Background()
	companies, err := client.GetLoadedCompanies(ctx)
	if err != nil {
		return models.TallySyncResult{}, fmt.Errorf("fetch loaded companies: %w", err)
	}
	if len(companies) == 0 {
		return models.TallySyncResult{}, errors.New("no company is currently loaded in Tally Prime")
	}

	var targetCompanyName string
	if strings.TrimSpace(settings.TallyCompanyGUID) != "" || strings.TrimSpace(settings.TallyCompanyName) != "" {
		_, matched, blockReasons, _ := CheckLoadedCompanyGUID(settings, companies)
		if len(blockReasons) > 0 || matched == nil {
			return models.TallySyncResult{}, errors.New(strings.Join(blockReasons, "; "))
		}
		targetCompanyName = matched.Name
	} else {
		targetCompanyName = companies[0].Name
	}

	ledgers, err := client.FetchLedgers(ctx, targetCompanyName)
	if err != nil {
		return models.TallySyncResult{}, fmt.Errorf("fetch Tally ledgers: %w", err)
	}
	vtypes, err := client.FetchVoucherTypes(ctx, targetCompanyName)
	if err != nil {
		return models.TallySyncResult{}, fmt.Errorf("fetch Tally voucher types: %w", err)
	}

	syncedAt := time.Now().UTC().Format(time.RFC3339)
	err = transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if _, dErr := tx.Exec(`DELETE FROM tally_ledger_cache`); dErr != nil {
			return fmt.Errorf("clear ledger cache: %w", dErr)
		}
		for _, l := range ledgers {
			bw := 0
			if l.IsBillwiseOn {
				bw = 1
			}
			if _, iErr := tx.Exec(`
				INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at)
				VALUES (?, ?, ?, ?)
				ON CONFLICT(name) DO UPDATE SET
					parent_group = excluded.parent_group,
					is_billwise_on = excluded.is_billwise_on,
					synced_at = excluded.synced_at`,
				strings.TrimSpace(l.Name), strings.TrimSpace(l.ParentGroup), bw, syncedAt,
			); iErr != nil {
				return fmt.Errorf("insert cached ledger %q: %w", l.Name, iErr)
			}
		}

		if _, dErr := tx.Exec(`DELETE FROM tally_voucher_type_cache`); dErr != nil {
			return fmt.Errorf("clear voucher type cache: %w", dErr)
		}
		for _, vt := range vtypes {
			if _, iErr := tx.Exec(`
				INSERT INTO tally_voucher_type_cache (name, parent_type, numbering_method, synced_at)
				VALUES (?, ?, ?, ?)
				ON CONFLICT(name) DO UPDATE SET
					parent_type = excluded.parent_type,
					numbering_method = excluded.numbering_method,
					synced_at = excluded.synced_at`,
				strings.TrimSpace(vt.Name), strings.TrimSpace(vt.ParentType), strings.TrimSpace(vt.NumberingMethod), syncedAt,
			); iErr != nil {
				return fmt.Errorf("insert cached voucher type %q: %w", vt.Name, iErr)
			}
		}

		if _, uErr := tx.Exec(`
			UPDATE tally_settings
			SET last_synced_at = ?, updated_at = ?, updated_by = ?
			WHERE id = 1`, syncedAt, syncedAt, sess.UserID,
		); uErr != nil {
			return fmt.Errorf("update tally_settings last_synced_at: %w", uErr)
		}
		return nil
	})
	if err != nil {
		return models.TallySyncResult{}, err
	}

	return models.TallySyncResult{
		LedgerCount:      len(ledgers),
		VoucherTypeCount: len(vtypes),
		LoadedCompanies:  companies,
		SyncedAt:         syncedAt,
		Message:          fmt.Sprintf("Synced %d ledgers and %d voucher types from %q", len(ledgers), len(vtypes), targetCompanyName),
	}, nil
}

// ListPushLogs returns tally_voucher_logs entries for shipmentID (or recent logs if shipmentID is empty).
func (s *Service) ListPushLogs(shipmentID string) ([]models.TallyVoucherLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return nil, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return nil, err
	}
	db := s.db
	if db == nil {
		return nil, errors.New("database is not initialized")
	}
	return queryPushLogs(db, shipmentID)
}

func queryPushLogs(db *sql.DB, shipmentID string) ([]models.TallyVoucherLog, error) {

	sid := strings.TrimSpace(shipmentID)
	var rows *sql.Rows
	var err error
	if sid != "" {
		rows, err = db.Query(`
			SELECT `+tallyLogColumns+`
			FROM tally_voucher_logs
			WHERE shipment_id = ?
			ORDER BY pushed_at DESC, rowid DESC`, sid)
	} else {
		rows, err = db.Query(`
			SELECT ` + tallyLogColumns + `
			FROM tally_voucher_logs
			ORDER BY pushed_at DESC, rowid DESC
			LIMIT 500`)
	}
	if err != nil {
		return nil, fmt.Errorf("query tally_voucher_logs: %w", err)
	}
	defer rows.Close()

	var logs []models.TallyVoucherLog
	for rows.Next() {
		l, scanErr := scanTallyLog(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		logs = append(logs, l)
	}
	return logs, rows.Err()
}

// ListEligibleShipments lists shipments with BOE calculations/links alongside eligibility,
// push statuses, and post-push source-hash drift diffs.
func (s *Service) ListEligibleShipments(search string) ([]models.TallyPushQueueRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return nil, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return nil, err
	}
	db := s.db
	if db == nil {
		return nil, errors.New("database is not initialized")
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return nil, err
	}

	where := []string{
		"s.deleted_at IS NULL",
		fmt.Sprintf(`(EXISTS (SELECT 1 FROM boe_calculations bc WHERE bc.shipment_id = s.id AND bc.deleted_at IS NULL)
		  OR COALESCE(s.boe_id, '') != ''
		  OR EXISTS (SELECT 1 FROM tally_voucher_logs tvl WHERE tvl.shipment_id = s.id AND tvl.status IN (%s, 'XML_EXPORTED')))`, activeLockStatusSQL),
	}
	var args []any
	if q := strings.TrimSpace(search); q != "" {
		like := "%" + q + "%"
		where = append(where, `(
			s.id LIKE ? OR
			s.invoice_number LIKE ? OR
			COALESCE(sup.supplier_name, '') LIKE ? OR
			COALESCE(sup.short_name, '') LIKE ? OR
			COALESCE(s.goods_category, '') LIKE ? OR
			EXISTS (SELECT 1 FROM boe_details bd WHERE bd.id = s.boe_id AND bd.deleted_at IS NULL AND bd.be_number LIKE ?)
		)`)
		args = append(args, like, like, like, like, like, like)
	}

	query := fmt.Sprintf(`
		SELECT s.id, s.supplier_id, COALESCE(sup.supplier_name, ''), COALESCE(sup.short_name, ''),
		       s.invoice_number, s.invoice_date, COALESCE(s.goods_category, ''),
		       s.invoice_value, s.invoice_currency, COALESCE(s.boe_id, ''),
		       COALESCE(s.status, 'docs-rcvd'),
		       COALESCE(s.factory_delivery_date, ''),
		       COALESCE(s.date_of_delivery, ''),
		       COALESCE(NULLIF(TRIM(s.factory_delivery_date), ''), NULLIF(TRIM(s.date_of_delivery), ''), '')
		FROM shipments s
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		WHERE %s
		ORDER BY s.invoice_date DESC, s.id DESC`, strings.Join(where, " AND "))

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query tally queue shipments: %w", err)
	}
	defer rows.Close()

	type shipRow struct {
		sh           models.Shipment
		supShortName string
		deliveryDate string
	}
	var baseRows []shipRow
	shipmentIDs := make([]string, 0)
	for rows.Next() {
		var sr shipRow
		if scanErr := rows.Scan(
			&sr.sh.ID, &sr.sh.SupplierID, &sr.sh.SupplierName, &sr.supShortName,
			&sr.sh.InvoiceNumber, &sr.sh.InvoiceDate, &sr.sh.GoodsCategory,
			&sr.sh.InvoiceValue, &sr.sh.InvoiceCurrency, &sr.sh.BOEID,
			&sr.sh.Status, &sr.sh.FactoryDeliveryDate, &sr.sh.DateOfDelivery,
			&sr.deliveryDate,
		); scanErr != nil {
			return nil, fmt.Errorf("scan tally queue shipment: %w", scanErr)
		}
		baseRows = append(baseRows, sr)
		shipmentIDs = append(shipmentIDs, sr.sh.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(baseRows) == 0 {
		return []models.TallyPushQueueRow{}, nil
	}

	calcsByShipment, err := batchLoadLatestBOECalculations(db, shipmentIDs)
	if err != nil {
		return nil, err
	}

	ctxByShipment := make(map[string]models.BOECalculationContext, len(baseRows))
	boeIDSet := make(map[string]struct{}, len(baseRows))
	boeIDs := make([]string, 0, len(baseRows))
	for _, sr := range baseRows {
		ctx := newBaseBOECalculationContext(sr.sh)
		if calc, ok := calcsByShipment[sr.sh.ID]; ok {
			applySavedCalcRow(&ctx, sr.sh, calc)
		}
		ctxByShipment[sr.sh.ID] = ctx

		targetBOEID := strings.TrimSpace(sr.sh.BOEID)
		if targetBOEID == "" {
			targetBOEID = strings.TrimSpace(ctx.Params.BOEID)
		}
		if targetBOEID != "" {
			if _, seen := boeIDSet[targetBOEID]; !seen {
				boeIDSet[targetBOEID] = struct{}{}
				boeIDs = append(boeIDs, targetBOEID)
			}
		}
	}

	boeByID, err := batchLoadBOEDetails(db, boeIDs)
	if err != nil {
		return nil, err
	}

	displayLogs, err := batchLoadRankedTallyLogs(db, shipmentIDs, false)
	if err != nil {
		return nil, err
	}
	baselineLogs, err := batchLoadRankedTallyLogs(db, shipmentIDs, true)
	if err != nil {
		return nil, err
	}
	containersByShipment, err := batchLoadContainerDeliverySummaries(db, shipmentIDs)
	if err != nil {
		return nil, err
	}

	out := make([]models.TallyPushQueueRow, 0, len(baseRows))
	for _, sr := range baseRows {
		ctx := ctxByShipment[sr.sh.ID]
		targetBOEID := strings.TrimSpace(sr.sh.BOEID)
		if targetBOEID == "" {
			targetBOEID = strings.TrimSpace(ctx.Params.BOEID)
		}
		var boe *models.BOEDetail
		if targetBOEID != "" {
			boe = boeByID[targetBOEID]
		}

		containers := containersByShipment[sr.sh.ID]
		deliveryDone := IsShipmentDeliveryDone(sr.sh.Status, sr.sh.FactoryDeliveryDate, sr.sh.DateOfDelivery, containers)
		eligible, badge := EvaluateEligibilityWithDelivery(ctx, boe, settings.RequireDeliveryForPush, containers)

		row := models.TallyPushQueueRow{
			ShipmentID:        sr.sh.ID,
			BOEID:             ctx.Params.BOEID,
			BOECalcID:         ctx.Params.ID,
			SupplierID:        sr.sh.SupplierID,
			SupplierName:      sr.sh.SupplierName,
			SupplierShortName: sr.supShortName,
			InvoiceNumber:     sr.sh.InvoiceNumber,
			InvoiceDate:       sr.sh.InvoiceDate,
			InvoiceCurrency:   sr.sh.InvoiceCurrency,
			InvoiceValue:      sr.sh.InvoiceValue,
			GoodsCategory:     sr.sh.GoodsCategory,
			DeliveryDate:      sr.deliveryDate,
			DeliveryDone:      deliveryDone,
			ShipmentStatus:    sr.sh.Status,
			Eligible:          eligible,
			EligibilityBadge:  badge,
		}
		if !eligible {
			row.IneligibleReason = badge
		}
		if boe != nil {
			row.BOEID = boe.ID
			row.BENumber = boe.BENumber
			row.BEDate = boe.BEDate
		}

		currentInputs, currentHash, hasInputs := computeCurrentSourceInputsBestEffort(ctx, boe)
		if hasInputs {
			row.InvoiceAmountINR = currentInputs.InvoiceAmountINR
			row.CustomsDutyTotalINR = currentInputs.GrandTotalINR
		}

		if invLog, ok := displayLogs[shipmentKindKey{shipmentID: sr.sh.ID, entryKind: EntryKindInvoice}]; ok {
			row.InvoiceStatus = invLog.Status
			row.InvoiceVoucherNumber = invLog.TallyVoucherNumber
			row.InvoiceLogID = invLog.ID
		}
		if boeLog, ok := displayLogs[shipmentKindKey{shipmentID: sr.sh.ID, entryKind: EntryKindBOE}]; ok {
			row.BOEStatus = boeLog.Status
			row.BOEVoucherNumber = boeLog.TallyVoucherNumber
			row.BOELogID = boeLog.ID
		}

		var invBaseline *models.TallyVoucherLog
		if l, ok := baselineLogs[shipmentKindKey{shipmentID: sr.sh.ID, entryKind: EntryKindInvoice}]; ok {
			invBaseline = &l
		}
		if invChanged, invDiffs := evaluateKindDriftFromLog(EntryKindInvoice, invBaseline, ctx, boe, currentInputs, currentHash, hasInputs); invChanged {
			row.InvoiceChangedAfterPush = true
			row.ChangedAfterPush = true
			row.DriftDiffs = append(row.DriftDiffs, invDiffs...)
		}

		var boeBaseline *models.TallyVoucherLog
		if l, ok := baselineLogs[shipmentKindKey{shipmentID: sr.sh.ID, entryKind: EntryKindBOE}]; ok {
			boeBaseline = &l
		}
		if boeChanged, boeDiffs := evaluateKindDriftFromLog(EntryKindBOE, boeBaseline, ctx, boe, currentInputs, currentHash, hasInputs); boeChanged {
			row.BOEChangedAfterPush = true
			row.ChangedAfterPush = true
			row.DriftDiffs = append(row.DriftDiffs, boeDiffs...)
		}

		out = append(out, row)
	}

	return out, nil
}

// PreviewShipmentVouchers builds both Invoice Entry and BOE Entry previews alongside eligibility and logs.
func (s *Service) PreviewShipmentVouchers(shipmentID string) (models.TallyShipmentPreviews, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyShipmentPreviews{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return models.TallyShipmentPreviews{}, err
	}
	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyShipmentPreviews{}, errors.New("database is not initialized")
	}

	ctx, boe, sup, settings, err := s.loadContextAndMasters(db, shipmentID)
	if err != nil {
		return models.TallyShipmentPreviews{}, err
	}
	containers, err := loadContainerDeliverySummary(db, strings.TrimSpace(shipmentID))
	if err != nil {
		return models.TallyShipmentPreviews{}, err
	}
	eligible, reason := EvaluateEligibilityWithDelivery(ctx, boe, settings.RequireDeliveryForPush, containers)

	out := models.TallyShipmentPreviews{
		ShipmentID: strings.TrimSpace(shipmentID),
		Eligible:   eligible,
	}
	if !eligible {
		out.IneligibleReason = reason
	}

	invInput, err := buildMapperInputForShipment(db, compID, EntryKindInvoice, ctx, boe, sup, settings, models.TallyPushRequest{})
	if err == nil {
		invPrev, pErr := BuildVoucherPreview(invInput)
		if pErr != nil {
			out.InvoiceError = pErr.Error()
		} else {
			out.Invoice = &invPrev
		}
	} else {
		out.InvoiceError = err.Error()
	}

	boeInput, err := buildMapperInputForShipment(db, compID, EntryKindBOE, ctx, boe, sup, settings, models.TallyPushRequest{})
	if err == nil {
		boePrev, pErr := BuildVoucherPreview(boeInput)
		if pErr != nil {
			out.BOEError = pErr.Error()
		} else {
			out.BOE = &boePrev
		}
	} else {
		out.BOEError = err.Error()
	}

	if logs, lErr := queryPushLogs(db, shipmentID); lErr == nil {
		out.Logs = logs
	}
	return out, nil
}

// RunSafetyCheck runs the full 5-check pre-flight safety suite (advisory) for a voucher push request.
func (s *Service) RunSafetyCheck(req models.TallyPushRequest) (models.TallySafetyReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallySafetyReport{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermTallyPush); err != nil {
		return models.TallySafetyReport{}, err
	}
	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallySafetyReport{}, errors.New("database is not initialized")
	}
	preloaded, err := s.prepareSafetyInputsLocked(db, compID, req)
	if err != nil {
		return models.TallySafetyReport{}, err
	}

	eval, err := s.evaluateSafetyFromInputs(context.Background(), db, preloaded, false)
	if err != nil {
		return models.TallySafetyReport{}, err
	}
	return eval.report, nil
}

// ExportVoucherXML runs offline-only safety checks, builds Create-only Tally XML, and logs XML_EXPORTED.
func (s *Service) ExportVoucherXML(req models.TallyPushRequest) (models.TallyXMLResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyXMLResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyXMLResult{}, err
	}

	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyXMLResult{}, errors.New("database is not initialized")
	}

	eval, err := s.evaluateSafety(context.Background(), db, compID, req, true)
	if err != nil {
		return models.TallyXMLResult{}, err
	}
	if !eval.report.CanExportXML || eval.preview == nil {
		return models.TallyXMLResult{
			EntryKind:           eval.report.EntryKind,
			BooksPeriodVerified: false,
			SafetyReport:        eval.report,
		}, fmt.Errorf("XML export blocked: %s", strings.Join(eval.report.BlockingReasons, "; "))
	}

	companyNameForXML := strings.TrimSpace(eval.settings.TallyCompanyName)
	xmlBytes, err := BuildCreateVoucherXML(companyNameForXML, *eval.preview, eval.preview.EntryKind == EntryKindBOE)
	if err != nil {
		return models.TallyXMLResult{}, err
	}

	snapshotBytes, _ := json.Marshal(eval.preview.SourceInputs)
	logID := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)

	logRow := models.TallyVoucherLog{
		ID:                 logID,
		ShipmentID:         eval.preview.ShipmentID,
		BOEID:              eval.preview.BOEID,
		BOECalcID:          eval.preview.BOECalcID,
		EntryKind:          eval.preview.EntryKind,
		VoucherType:        eval.preview.VoucherType,
		VoucherDate:        eval.preview.VoucherDate,
		TotalAmountINR:     eval.preview.TotalAmountINR,
		PrimaryRefNo:       eval.preview.PrimaryRefNo,
		BOERefNo:           eval.preview.BOERefNo,
		RefType:            eval.preview.RefType,
		Narration:          eval.preview.Narration,
		RemoteID:           eval.preview.RemoteID,
		Status:             "XML_EXPORTED",
		TallyCompanyGUID:   strings.TrimSpace(eval.settings.TallyCompanyGUID),
		SourceHash:         eval.preview.SourceHash,
		SourceSnapshotJSON: string(snapshotBytes),
		RequestXML:         string(xmlBytes),
		PushedBy:           sess.UserID,
		PushedAt:           now,
	}

	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if iErr := insertTallyLogTx(tx, logRow); iErr != nil {
			return iErr
		}
		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", logID, "INSERT", sess.UserID, nil, logRow, map[string]any{"action": "XML_EXPORTED"}); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.TallyXMLResult{}, err
	}

	return models.TallyXMLResult{
		LogID:               logID,
		EntryKind:           eval.preview.EntryKind,
		FileName:            fmt.Sprintf("tally-%s-%s.xml", strings.ToLower(eval.preview.EntryKind), sanitizeFileSegment(eval.preview.ShipmentID)),
		RemoteID:            eval.preview.RemoteID,
		TallyCompanyName:    companyNameForXML,
		BooksPeriodVerified: false,
		Notice:              "Books period not verified (offline XML export)",
		XMLContent:          string(xmlBytes),
		SafetyReport:        eval.report,
	}, nil
}

// PushVoucher re-runs all 5 live pre-flight checks under the service mutex, guards transmission
// with a pre-HTTP PUSHING transaction, and records the Tally outcome on the captured company DB.
func (s *Service) PushVoucher(req models.TallyPushRequest) (models.TallyPushResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyPushResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyPushResult{}, err
	}

	s.pushInProgress.Store(true)
	defer s.pushInProgress.Store(false)

	db := s.db
	compID := s.resolveCompanyIDLocked()
	return s.pushVoucherLocked(db, compID, sess, req)
}

// PushBothVouchers executes INVOICE then BOE sequentially under the service mutex, reporting
// each voucher's outcome independently without cross-voucher rollback.
func (s *Service) PushBothVouchers(invoiceReq, boeReq models.TallyPushRequest) (models.TallyPushBothResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyPushBothResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyPushBothResult{}, err
	}

	s.pushInProgress.Store(true)
	defer s.pushInProgress.Store(false)

	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyPushBothResult{}, errors.New("database is not initialized")
	}

	if strings.TrimSpace(invoiceReq.EntryKind) == "" {
		invoiceReq.EntryKind = EntryKindInvoice
	}
	if strings.TrimSpace(boeReq.EntryKind) == "" {
		boeReq.EntryKind = EntryKindBOE
	}

	invRes, invErr := s.pushVoucherLocked(db, compID, sess, invoiceReq)
	if invErr != nil {
		invRes.EntryKind = EntryKindInvoice
		if invRes.Status == "" {
			invRes.Status = "FAILED"
		}
		if invRes.Message == "" {
			invRes.Message = invErr.Error()
		}
	}

	boeRes, boeErr := s.pushVoucherLocked(db, compID, sess, boeReq)
	if boeErr != nil {
		boeRes.EntryKind = EntryKindBOE
		if boeRes.Status == "" {
			boeRes.Status = "FAILED"
		}
		if boeRes.Message == "" {
			boeRes.Message = boeErr.Error()
		}
	}

	allOK := invErr == nil && boeErr == nil && invRes.Status == "PUSHED" && boeRes.Status == "PUSHED"
	summary := fmt.Sprintf("Invoice: %s; BOE: %s", invRes.Status, boeRes.Status)

	return models.TallyPushBothResult{
		Invoice:      &invRes,
		BOE:          &boeRes,
		AllSucceeded: allOK,
		Summary:      summary,
	}, nil
}

func (s *Service) pushVoucherLocked(
	db *sql.DB,
	compID string,
	sess security.SessionInfo,
	req models.TallyPushRequest,
) (models.TallyPushResult, error) {
	if db == nil {
		return models.TallyPushResult{}, errors.New("database is not initialized")
	}

	ctx := context.Background()
	eval, err := s.evaluateSafety(ctx, db, compID, req, false)
	if err != nil {
		return models.TallyPushResult{EntryKind: strings.ToUpper(strings.TrimSpace(req.EntryKind))}, err
	}

	if !eval.report.CanPush || eval.preview == nil || eval.matchedCompany == nil || eval.client == nil {
		msg := strings.Join(eval.report.BlockingReasons, "; ")
		if msg == "" {
			msg = "pre-flight safety check failed"
		}
		return models.TallyPushResult{
			EntryKind:    eval.report.EntryKind,
			Status:       "BLOCKED",
			Message:      msg,
			SafetyReport: eval.report,
		}, fmt.Errorf("push blocked: %s", msg)
	}

	preview := *eval.preview
	matchedCo := *eval.matchedCompany
	snapshotBytes, _ := json.Marshal(preview.SourceInputs)
	now := time.Now().UTC().Format(time.RFC3339)

	// Check 5 adoption: if prior XML_EXPORTED voucher was found in Tally by REMOTEID, adopt without re-creating.
	if eval.adoptExisting != nil && eval.xmlExportLogID != "" {
		existing := *eval.adoptExisting
		xmlLogID := eval.xmlExportLogID

		err = transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
			beforeLog, bErr := loadTallyLogByIDTx(tx, xmlLogID)
			if bErr != nil {
				return bErr
			}
			if _, uErr := tx.Exec(`
				UPDATE tally_voucher_logs
				SET status = 'PUSHED',
				    tally_master_id = ?,
				    tally_voucher_number = ?,
				    tally_company_guid = ?,
				    boe_id = ?,
				    boe_calc_id = ?,
				    voucher_type = ?,
				    voucher_date = ?,
				    total_amount_inr = ?,
				    primary_ref_no = ?,
				    boe_ref_no = ?,
				    ref_type = ?,
				    narration = ?,
				    source_hash = ?,
				    source_snapshot_json = ?,
				    error_message = '',
				    pushed_by = ?,
				    pushed_at = ?
				WHERE id = ?`,
				existing.MasterID, existing.VoucherNumber, matchedCo.GUID,
				preview.BOEID, preview.BOECalcID, preview.VoucherType, preview.VoucherDate,
				preview.TotalAmountINR, preview.PrimaryRefNo, preview.BOERefNo, preview.RefType,
				preview.Narration, preview.SourceHash, string(snapshotBytes),
				sess.UserID, now, xmlLogID,
			); uErr != nil {
				return fmt.Errorf("adopt XML_EXPORTED log %q: %w", xmlLogID, uErr)
			}
			afterLog, aErr := loadTallyLogByIDTx(tx, xmlLogID)
			if aErr != nil {
				return aErr
			}
			if s.audit != nil {
				if audErr := s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", xmlLogID, "UPDATE", sess.UserID, beforeLog, afterLog, map[string]any{
					"adopted":  true,
					"remoteId": preview.RemoteID,
				}); audErr != nil {
					return audErr
				}
			}
			return nil
		})
		if err != nil {
			return models.TallyPushResult{}, err
		}

		return models.TallyPushResult{
			LogID:              xmlLogID,
			EntryKind:          preview.EntryKind,
			Status:             "PUSHED",
			Adopted:            true,
			RemoteID:           preview.RemoteID,
			TallyMasterID:      existing.MasterID,
			TallyVoucherNumber: existing.VoucherNumber,
			Message:            fmt.Sprintf("Adopted previously exported XML voucher from Tally (Voucher #%s)", existing.VoucherNumber),
			SafetyReport:       eval.report,
		}, nil
	}

	// Build Create-only XML using the live matched Tally company name
	xmlBytes, err := BuildCreateVoucherXML(matchedCo.Name, preview, preview.EntryKind == EntryKindBOE)
	if err != nil {
		return models.TallyPushResult{
			EntryKind:    preview.EntryKind,
			Status:       "BLOCKED",
			Message:      err.Error(),
			SafetyReport: eval.report,
		}, err
	}

	logID := uuid.NewString()
	pushingRow := models.TallyVoucherLog{
		ID:                 logID,
		ShipmentID:         preview.ShipmentID,
		BOEID:              preview.BOEID,
		BOECalcID:          preview.BOECalcID,
		EntryKind:          preview.EntryKind,
		VoucherType:        preview.VoucherType,
		VoucherDate:        preview.VoucherDate,
		TotalAmountINR:     preview.TotalAmountINR,
		PrimaryRefNo:       preview.PrimaryRefNo,
		BOERefNo:           preview.BOERefNo,
		RefType:            preview.RefType,
		Narration:          preview.Narration,
		RemoteID:           preview.RemoteID,
		Status:             "PUSHING",
		TallyCompanyGUID:   matchedCo.GUID,
		SourceHash:         preview.SourceHash,
		SourceSnapshotJSON: string(snapshotBytes),
		RequestXML:         string(xmlBytes),
		PushedBy:           sess.UserID,
		PushedAt:           now,
	}

	// 1. Pre-HTTP PUSHING transaction insert (enforces idx_tally_active_push before transmitting)
	if err := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if iErr := insertTallyLogTx(tx, pushingRow); iErr != nil {
			return iErr
		}
		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", logID, "INSERT", sess.UserID, nil, pushingRow, map[string]any{"phase": "PUSHING"}); aErr != nil {
				return aErr
			}
		}
		return nil
	}); err != nil {
		return models.TallyPushResult{}, err
	}

	// 2. Transmit Create-only voucher XML to Tally Prime
	outcome, sendErr := eval.client.SendCreateVoucher(ctx, xmlBytes)

	// 3. Record outcome on captured db
	result := models.TallyPushResult{
		LogID:        logID,
		EntryKind:    preview.EntryKind,
		RemoteID:     preview.RemoteID,
		SafetyReport: eval.report,
	}

	if sendErr != nil {
		// Ambiguous timeout / transport error -> UNKNOWN (holds lock until VerifyPushStatus)
		result.Status = "UNKNOWN"
		result.Message = fmt.Sprintf("Tally push timed out or transport failed (%v); run Verify in Tally", sendErr)

		if uErr := updateLogOutcomeTx(db, s.audit, sess.UserID, pushingRow, "UNKNOWN", "", "", 0, "", result.Message); uErr != nil {
			return result, uErr
		}
		return result, nil
	}

	respSummaryBytes, _ := json.Marshal(outcome)
	respSummary := string(respSummaryBytes)

	vchNo := firstNonEmpty(outcome.VoucherNumber, preview.VoucherNumber)

	if outcome.AlteredIncident {
		result.Status = "INCIDENT"
		result.TallyMasterID = outcome.MasterID
		result.TallyVoucherNumber = vchNo
		result.AlteredCount = outcome.Altered
		result.Message = fmt.Sprintf("CRITICAL: Tally reported ALTERED=%d for Create request (MasterID %s); run Verify in Tally or Reset Push Lock", outcome.Altered, outcome.MasterID)

		if uErr := updateLogOutcomeTx(db, s.audit, sess.UserID, pushingRow, "INCIDENT", outcome.MasterID, vchNo, outcome.Altered, respSummary, result.Message); uErr != nil {
			return result, uErr
		}
		return result, nil
	}

	if outcome.Success {
		result.Status = "PUSHED"
		result.TallyMasterID = outcome.MasterID
		result.TallyVoucherNumber = vchNo
		result.Message = fmt.Sprintf("Pushed %s voucher to Tally (MasterID %s, Voucher #%s)", preview.EntryKind, outcome.MasterID, vchNo)

		if uErr := updateLogOutcomeTx(db, s.audit, sess.UserID, pushingRow, "PUSHED", outcome.MasterID, vchNo, 0, respSummary, ""); uErr != nil {
			return result, uErr
		}
		return result, nil
	}

	errMsg := strings.TrimSpace(outcome.LineError)
	if errMsg == "" {
		errMsg = fmt.Sprintf("Tally rejected voucher (CREATED=%d, ALTERED=%d, ERRORS=%d, EXCEPTIONS=%d)", outcome.Created, outcome.Altered, outcome.Errors, outcome.Exceptions)
	}
	result.Status = "FAILED"
	result.Message = errMsg
	if uErr := updateLogOutcomeTx(db, s.audit, sess.UserID, pushingRow, "FAILED", outcome.MasterID, outcome.VoucherNumber, outcome.Altered, respSummary, errMsg); uErr != nil {
		return result, uErr
	}
	return result, nil
}

// VerifyPushStatus queries live Tally by REMOTEID for an UNKNOWN, INCIDENT, or XML_EXPORTED log
// and resolves it to PUSHED (if found) or FAILED (if absent).
func (s *Service) VerifyPushStatus(logID string) (models.TallyVerifyResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyVerifyResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}

	db := s.db
	if db == nil {
		return models.TallyVerifyResult{}, errors.New("database is not initialized")
	}

	logRow, err := loadTallyLogByID(db, logID)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}
	switch logRow.Status {
	case "UNKNOWN", "INCIDENT", "XML_EXPORTED":
	case "MANUAL_DONE":
		return models.TallyVerifyResult{}, fmt.Errorf("cannot verify log %q: manual entries are not verified against Tally", logRow.ID)
	default:
		return models.TallyVerifyResult{}, fmt.Errorf("cannot verify log %q in status %q (only UNKNOWN, INCIDENT, or XML_EXPORTED can be verified)", logRow.ID, logRow.Status)
	}

	if err := checkConflictingActivePushLock(db, logRow.ShipmentID, logRow.EntryKind, logRow.ID); err != nil {
		return models.TallyVerifyResult{}, err
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}
	client, err := s.newTallyClient(settings)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}

	ctx := context.Background()
	companies, err := client.GetLoadedCompanies(ctx)
	if err != nil {
		return models.TallyVerifyResult{}, fmt.Errorf("fetch loaded Tally companies: %w", err)
	}
	_, matchedCo, blockReasons, _ := CheckLoadedCompanyGUID(settings, companies)
	if len(blockReasons) > 0 || matchedCo == nil {
		return models.TallyVerifyResult{}, errors.New(strings.Join(blockReasons, "; "))
	}

	_, fyStart, fyEnd, err := indianFinancialYear(logRow.VoucherDate)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}

	existing, err := client.FindExistingVoucher(ctx, matchedCo.Name, fyStart, fyEnd, logRow.VoucherType, logRow.RemoteID, "", 0)
	if err != nil {
		return models.TallyVerifyResult{}, fmt.Errorf("query Tally by REMOTEID %q: %w", logRow.RemoteID, err)
	}

	prevStatus := logRow.Status
	res := models.TallyVerifyResult{
		LogID:          logRow.ID,
		RemoteID:       logRow.RemoteID,
		PreviousStatus: prevStatus,
	}

	if existing != nil {
		res.FoundInTally = true
		res.CurrentStatus = "PUSHED"
		res.TallyMasterID = existing.MasterID
		res.TallyVoucherNumber = existing.VoucherNumber
		res.Message = fmt.Sprintf("Verified in Tally: found voucher #%s (MasterID %s)", existing.VoucherNumber, existing.MasterID)

		err = transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
			if cErr := checkConflictingActivePushLock(tx, logRow.ShipmentID, logRow.EntryKind, logRow.ID); cErr != nil {
				return cErr
			}
			if _, uErr := tx.Exec(`
				UPDATE tally_voucher_logs
				SET status = 'PUSHED',
				    tally_master_id = ?,
				    tally_voucher_number = ?,
				    tally_company_guid = ?,
				    error_message = ''
				WHERE id = ?`,
				existing.MasterID, existing.VoucherNumber, matchedCo.GUID, logRow.ID,
			); uErr != nil {
				return fmt.Errorf("resolve log %q to PUSHED: %w", logRow.ID, uErr)
			}
			afterRow, aErr := loadTallyLogByIDTx(tx, logRow.ID)
			if aErr != nil {
				return aErr
			}
			if s.audit != nil {
				return s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", logRow.ID, "UPDATE", sess.UserID, logRow, afterRow, map[string]any{
					"action":       "VERIFY_PUSH_STATUS",
					"foundInTally": true,
				})
			}
			return nil
		})
		if err != nil {
			return models.TallyVerifyResult{}, err
		}
		return res, nil
	}

	res.FoundInTally = false
	res.CurrentStatus = "FAILED"
	res.Message = fmt.Sprintf("Verified in Tally: no voucher found with REMOTEID %q; lock released", logRow.RemoteID)
	errMsg := res.Message

	err = transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if _, uErr := tx.Exec(`
			UPDATE tally_voucher_logs
			SET status = 'FAILED',
			    error_message = ?
			WHERE id = ?`,
			errMsg, logRow.ID,
		); uErr != nil {
			return fmt.Errorf("resolve log %q to FAILED: %w", logRow.ID, uErr)
		}
		afterRow, aErr := loadTallyLogByIDTx(tx, logRow.ID)
		if aErr != nil {
			return aErr
		}
		if s.audit != nil {
			return s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", logRow.ID, "UPDATE", sess.UserID, logRow, afterRow, map[string]any{
				"action":       "VERIFY_PUSH_STATUS",
				"foundInTally": false,
			})
		}
		return nil
	})
	if err != nil {
		return models.TallyVerifyResult{}, err
	}
	return res, nil
}

// ResetPushLock confirms the voucher is absent in live Tally by REMOTEID and transitions
// a PUSHED or INCIDENT log row to RESET (preserving the immutable audit trail).
func (s *Service) ResetPushLock(logID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return err
	}
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		return errors.New("reset reason is required")
	}

	db := s.db
	if db == nil {
		return errors.New("database is not initialized")
	}

	logRow, err := loadTallyLogByID(db, logID)
	if err != nil {
		return err
	}
	if logRow.Status != "PUSHED" && logRow.Status != "INCIDENT" {
		return fmt.Errorf("cannot reset push lock for log %q in status %q (allowed: PUSHED, INCIDENT)", logRow.ID, logRow.Status)
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return err
	}
	client, err := s.newTallyClient(settings)
	if err != nil {
		return err
	}

	ctx := context.Background()
	companies, err := client.GetLoadedCompanies(ctx)
	if err != nil {
		return fmt.Errorf("fetch loaded Tally companies: %w", err)
	}
	_, matchedCo, blockReasons, _ := CheckLoadedCompanyGUID(settings, companies)
	if len(blockReasons) > 0 || matchedCo == nil {
		return errors.New(strings.Join(blockReasons, "; "))
	}

	_, fyStart, fyEnd, err := indianFinancialYear(logRow.VoucherDate)
	if err != nil {
		return err
	}
	existing, err := client.FindExistingVoucher(ctx, matchedCo.Name, fyStart, fyEnd, logRow.VoucherType, logRow.RemoteID, "", 0)
	if err != nil {
		return fmt.Errorf("verify voucher absence in Tally before reset: %w", err)
	}
	if existing != nil {
		return fmt.Errorf("cannot reset push lock: voucher still exists in Tally (MasterID %s, Voucher #%s) — delete it in Tally first", existing.MasterID, existing.VoucherNumber)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	return transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if _, uErr := tx.Exec(`
			UPDATE tally_voucher_logs
			SET status = 'RESET',
			    reset_reason = ?,
			    reset_by = ?,
			    reset_at = ?
			WHERE id = ?`,
			cleanReason, sess.UserID, now, logRow.ID,
		); uErr != nil {
			return fmt.Errorf("reset push lock for log %q: %w", logRow.ID, uErr)
		}
		afterRow, aErr := loadTallyLogByIDTx(tx, logRow.ID)
		if aErr != nil {
			return aErr
		}
		if s.audit != nil {
			return s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", logRow.ID, "UPDATE", sess.UserID, logRow, afterRow, map[string]any{
				"action": "RESET_PUSH_LOCK",
				"reason": cleanReason,
			})
		}
		return nil
	})
}

// MarkManualEntryDone records one or both vouchers of a shipment as manually entered in Tally Prime
// without requiring live Tally connectivity, delivery completion, or BOE reconciliation.
func (s *Service) MarkManualEntryDone(req models.TallyManualDoneRequest) (models.TallyManualDoneResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyManualDoneResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyManualDoneResult{}, err
	}

	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyManualDoneResult{}, errors.New("database is not initialized")
	}

	sid := strings.TrimSpace(req.ShipmentID)
	if sid == "" {
		return models.TallyManualDoneResult{}, errors.New("shipmentId is required")
	}

	reqKind := strings.ToUpper(strings.TrimSpace(req.EntryKind))
	var kinds []string
	switch reqKind {
	case EntryKindInvoice:
		kinds = []string{EntryKindInvoice}
	case EntryKindBOE:
		kinds = []string{EntryKindBOE}
	case EntryKindBoth:
		kinds = []string{EntryKindInvoice, EntryKindBOE}
	default:
		return models.TallyManualDoneResult{}, fmt.Errorf("invalid tally entry kind %q (allowed: INVOICE, BOE, BOTH)", req.EntryKind)
	}

	operatorVoucherDate := ""
	if rawDate := strings.TrimSpace(req.VoucherDate); rawDate != "" {
		norm, dErr := validation.NormalizeDate(rawDate)
		if dErr != nil || norm == "" {
			return models.TallyManualDoneResult{}, fmt.Errorf("invalid voucher date %q", rawDate)
		}
		operatorVoucherDate = norm
	}
	trimmedVoucherNo := strings.TrimSpace(req.TallyVoucherNumber)
	trimmedNote := strings.TrimSpace(req.Note)

	sh, shErr := repositories.NewShipmentRepository(db).GetByID(sid)
	if shErr != nil {
		return models.TallyManualDoneResult{}, shErr
	}
	calcCtx, boe, err := loadSavedShipmentCalcAndBOE(db, sh)
	if err != nil {
		return models.TallyManualDoneResult{}, err
	}

	var sup models.Supplier
	if strings.TrimSpace(calcCtx.Shipment.SupplierID) != "" {
		if loadedSup, sErr := repositories.NewSupplierRepository(db).GetByID(calcCtx.Shipment.SupplierID); sErr == nil {
			sup = loadedSup
		}
	}
	settings, err := loadTallySettings(db)
	if err != nil {
		return models.TallyManualDoneResult{}, err
	}
	settings = withDefaultTallySettings(settings)

	currentInputs, currentHash, hasInputs := computeCurrentSourceInputsBestEffort(calcCtx, boe)
	sourceHash := ""
	sourceSnapshotJSON := ""
	if hasInputs {
		if snapBytes, mErr := json.Marshal(currentInputs); mErr == nil {
			sourceHash = currentHash
			sourceSnapshotJSON = string(snapBytes)
		}
	}

	previewsByKind := make(map[string]*models.TallyVoucherPreview, len(kinds))
	if boe != nil {
		for _, kind := range kinds {
			mapperIn, mapErr := buildMapperInputForShipment(db, compID, kind, calcCtx, boe, sup, settings, models.TallyPushRequest{
				ShipmentID:  sid,
				EntryKind:   kind,
				VoucherDate: operatorVoucherDate,
				Narration:   trimmedNote,
			})
			if mapErr == nil {
				if p, pErr := BuildVoucherPreview(mapperIn); pErr == nil {
					previewsByKind[kind] = &p
				}
			}
		}
	}

	fallbackBOEID := strings.TrimSpace(calcCtx.Params.BOEID)
	if boe != nil && strings.TrimSpace(boe.ID) != "" {
		fallbackBOEID = strings.TrimSpace(boe.ID)
	} else if fallbackBOEID == "" {
		fallbackBOEID = strings.TrimSpace(calcCtx.Shipment.BOEID)
	}
	fallbackBOECalcID := strings.TrimSpace(calcCtx.Params.ID)
	fallbackBOERefNo := ""
	if boe != nil {
		fallbackBOERefNo = strings.TrimSpace(boe.BENumber)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var result models.TallyManualDoneResult
	var markedKinds []string

	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		result = models.TallyManualDoneResult{ShipmentID: sid}
		markedKinds = nil

		lockQuery := fmt.Sprintf(`
			SELECT id, status, COALESCE(tally_voucher_number, '')
			FROM tally_voucher_logs
			WHERE shipment_id = ? AND entry_kind = ?
			  AND status IN (%s)
			ORDER BY pushed_at DESC, rowid DESC
			LIMIT 1`, activeLockStatusSQL)

		for _, kind := range kinds {
			var activeID, activeStatus, activeVchNo string
			qErr := tx.QueryRow(lockQuery, sid, kind).Scan(&activeID, &activeStatus, &activeVchNo)
			if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
				return fmt.Errorf("check active tally lock for %s: %w", kind, qErr)
			}
			if qErr == nil && isActiveLockStatus(activeStatus) {
				switch activeStatus {
				case "PUSHING":
					return fmt.Errorf("cannot mark %s done manually: a push is already in progress (log %s)", kind, activeID)
				case "UNKNOWN":
					return fmt.Errorf("cannot mark %s done manually: previous push status is UNKNOWN — run Verify in Tally first (log %s)", kind, activeID)
				case "INCIDENT":
					return fmt.Errorf("cannot mark %s done manually: previous push recorded an ALTERED incident — verify or reset lock first (log %s)", kind, activeID)
				case "PUSHED", "MANUAL_DONE":
					if reqKind == EntryKindBoth {
						result.Skipped = append(result.Skipped, kind)
						continue
					}
					if activeStatus == "PUSHED" {
						if activeVchNo != "" {
							return fmt.Errorf("%s voucher is already pushed (Voucher #%s, log %s)", kind, activeVchNo, activeID)
						}
						return fmt.Errorf("%s voucher is already pushed (log %s)", kind, activeID)
					}
					if activeVchNo != "" {
						return fmt.Errorf("%s voucher is already marked done manually (Voucher #%s, log %s)", kind, activeVchNo, activeID)
					}
					return fmt.Errorf("%s voucher is already marked done manually (log %s)", kind, activeID)
				}
			}

			previewPtr := previewsByKind[kind]
			vType := settings.InvoiceVoucherType
			if kind == EntryKindBOE {
				vType = settings.BOEVoucherType
			}
			vDate := operatorVoucherDate
			totalAmt := int64(0)
			primaryRef := strings.TrimSpace(calcCtx.Shipment.InvoiceNumber)
			boeRef := fallbackBOERefNo
			refType := ""
			boeID := fallbackBOEID
			boeCalcID := fallbackBOECalcID

			if previewPtr != nil {
				if strings.TrimSpace(previewPtr.VoucherType) != "" {
					vType = previewPtr.VoucherType
				}
				if vDate == "" {
					vDate = strings.TrimSpace(previewPtr.VoucherDate)
				}
				totalAmt = previewPtr.TotalAmountINR
				primaryRef = previewPtr.PrimaryRefNo
				boeRef = previewPtr.BOERefNo
				refType = previewPtr.RefType
				if strings.TrimSpace(previewPtr.BOEID) != "" {
					boeID = previewPtr.BOEID
				}
				if strings.TrimSpace(previewPtr.BOECalcID) != "" {
					boeCalcID = previewPtr.BOECalcID
				}
			}

			logID := uuid.NewString()
			logRow := models.TallyVoucherLog{
				ID:                 logID,
				ShipmentID:         sid,
				BOEID:              boeID,
				BOECalcID:          boeCalcID,
				EntryKind:          kind,
				VoucherType:        vType,
				VoucherDate:        vDate,
				TotalAmountINR:     totalAmt,
				PrimaryRefNo:       primaryRef,
				BOERefNo:           boeRef,
				RefType:            refType,
				Narration:          trimmedNote,
				RemoteID:           "MANUAL-" + uuid.NewString(),
				Status:             "MANUAL_DONE",
				TallyVoucherNumber: trimmedVoucherNo,
				TallyCompanyGUID:   strings.TrimSpace(settings.TallyCompanyGUID),
				SourceHash:         sourceHash,
				SourceSnapshotJSON: sourceSnapshotJSON,
				PushedBy:           sess.UserID,
				PushedAt:           now,
			}

			if iErr := insertTallyLogTx(tx, logRow); iErr != nil {
				return iErr
			}
			if s.audit != nil {
				if aErr := s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", logID, "INSERT", sess.UserID, nil, logRow, map[string]any{"action": "MARK_MANUAL_DONE"}); aErr != nil {
					return aErr
				}
			}

			rowCopy := logRow
			if kind == EntryKindInvoice {
				result.Invoice = &rowCopy
			} else {
				result.BOE = &rowCopy
			}
			markedKinds = append(markedKinds, kind)
		}
		return nil
	})
	if err != nil {
		return models.TallyManualDoneResult{}, err
	}

	switch {
	case len(markedKinds) == 0 && len(result.Skipped) > 0:
		result.Message = fmt.Sprintf("Entries already completed (skipped: %s)", strings.Join(result.Skipped, ", "))
	case len(result.Skipped) > 0:
		result.Message = fmt.Sprintf("Marked %s done manually (skipped: %s)", strings.Join(markedKinds, ", "), strings.Join(result.Skipped, ", "))
	default:
		result.Message = fmt.Sprintf("Marked %s done manually", strings.Join(markedKinds, " and "))
	}
	return result, nil
}

// UndoManualEntryDone transitions a MANUAL_DONE log row to RESET with a required reason
// and audit trail, without requiring live Tally connectivity.
func (s *Service) UndoManualEntryDone(logID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return err
	}
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		return errors.New("undo reason is required")
	}

	db := s.db
	if db == nil {
		return errors.New("database is not initialized")
	}

	logRow, err := loadTallyLogByID(db, logID)
	if err != nil {
		return err
	}
	if logRow.Status != "MANUAL_DONE" {
		return fmt.Errorf("cannot undo manual entry for log %q in status %q (only MANUAL_DONE can be undone)", logRow.ID, logRow.Status)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	return transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if _, uErr := tx.Exec(`
			UPDATE tally_voucher_logs
			SET status = 'RESET',
			    reset_reason = ?,
			    reset_by = ?,
			    reset_at = ?
			WHERE id = ?`,
			cleanReason, sess.UserID, now, logRow.ID,
		); uErr != nil {
			return fmt.Errorf("undo manual entry for log %q: %w", logRow.ID, uErr)
		}
		afterRow, aErr := loadTallyLogByIDTx(tx, logRow.ID)
		if aErr != nil {
			return aErr
		}
		if s.audit != nil {
			return s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", logRow.ID, "UPDATE", sess.UserID, logRow, afterRow, map[string]any{
				"action": "UNDO_MANUAL_DONE",
				"reason": cleanReason,
			})
		}
		return nil
	})
}

// --- Internal safety & persistence helpers ---

type safetyEvalResult struct {
	report         models.TallySafetyReport
	preview        *models.TallyVoucherPreview
	settings       models.TallySettings
	matchedCompany *models.TallyLoadedCompany
	client         *TallyClient
	xmlExportLogID string
	adoptExisting  *TallyExistingVoucher
}

type safetyInputs struct {
	req          models.TallyPushRequest
	kind         string
	calcCtx      models.BOECalculationContext
	boe          *models.BOEDetail
	sup          models.Supplier
	settings     models.TallySettings
	preview      *models.TallyVoucherPreview
	previewErr   error
	cachedVTypes []models.TallyVoucherType
}

func (s *Service) prepareSafetyInputsLocked(db *sql.DB, compID string, req models.TallyPushRequest) (safetyInputs, error) {
	kind := strings.ToUpper(strings.TrimSpace(req.EntryKind))
	if kind != EntryKindInvoice && kind != EntryKindBOE {
		return safetyInputs{}, fmt.Errorf("invalid tally entry kind %q", req.EntryKind)
	}

	calcCtx, boe, sup, settings, err := s.loadContextAndMasters(db, req.ShipmentID)
	if err != nil {
		return safetyInputs{}, err
	}

	var previewPtr *models.TallyVoucherPreview
	var previewErr error
	mapperIn, mapErr := buildMapperInputForShipment(db, compID, kind, calcCtx, boe, sup, settings, req)
	if mapErr != nil {
		previewErr = mapErr
	} else {
		p, pErr := BuildVoucherPreview(mapperIn)
		if pErr != nil {
			previewErr = pErr
		} else {
			previewPtr = &p
		}
	}

	cachedVTypes, _ := loadCachedVoucherTypes(db)
	return safetyInputs{
		req:          req,
		kind:         kind,
		calcCtx:      calcCtx,
		boe:          boe,
		sup:          sup,
		settings:     settings,
		preview:      previewPtr,
		previewErr:   previewErr,
		cachedVTypes: cachedVTypes,
	}, nil
}

func (s *Service) evaluateSafety(
	ctx context.Context,
	db *sql.DB,
	compID string,
	req models.TallyPushRequest,
	offlineOnly bool,
) (safetyEvalResult, error) {
	in, err := s.prepareSafetyInputsLocked(db, compID, req)
	if err != nil {
		return safetyEvalResult{}, err
	}
	return s.evaluateSafetyFromInputs(ctx, db, in, offlineOnly)
}

func (s *Service) evaluateSafetyFromInputs(
	ctx context.Context,
	db *sql.DB,
	in safetyInputs,
	offlineOnly bool,
) (safetyEvalResult, error) {
	req := in.req
	kind := in.kind
	calcCtx := in.calcCtx
	boe := in.boe
	settings := in.settings
	previewPtr := in.preview
	previewErr := in.previewErr
	cachedVTypes := in.cachedVTypes

	report := models.TallySafetyReport{
		ShipmentID:          strings.TrimSpace(req.ShipmentID),
		EntryKind:           kind,
		LivePushEnabled:     settings.LivePushEnabled,
		BooksPeriodVerified: false,
	}

	// Check 1: Local lock & eligibility
	chk1, xmlLogID, blk1 := CheckLocalLockAndEligibility(db, calcCtx, boe, kind, previewPtr, req.ExpectedSourceHash, settings.RequireDeliveryForPush)

	if offlineOnly {
		chk2, blk2, warn2 := CheckMathInputsAndBooksPeriod(previewPtr, calcCtx, settings, cachedVTypes, nil, true)
		if previewErr != nil && len(blk2) == 0 {
			blk2 = append(blk2, previewErr.Error())
			chk2.Status = checkStatusBlock
			chk2.Passed = false
			chk2.Message = previewErr.Error()
		}

		var detChk6 []models.TallyAIAuditFinding
		if settings.AIFirewallEnabled {
			detChk6 = runDeterministicShipmentFirewall(previewPtr)
		}
		chk6, blk6, warn6 := buildCheck6Firewall(db, targetKindShipmentVoucher, strings.TrimSpace(req.ShipmentID), kind, settings, previewPtr, detChk6)

		report.Checks = []models.TallySafetyCheck{
			chk1,
			chk2,
			{ID: "loaded_company_guid", Name: "Loaded Tally Company Match", Status: checkStatusSkipped, Passed: true, Message: "Skipped in offline XML export mode"},
			{ID: "live_masters_and_billwise", Name: "Live Masters & Bill-wise Check", Status: checkStatusSkipped, Passed: true, Message: "Skipped in offline XML export mode"},
			{ID: "live_duplicate_check", Name: "Live Tally Duplicate Check", Status: checkStatusSkipped, Passed: true, Message: "Skipped in offline XML export mode"},
			chk6,
		}
		report.BlockingReasons = append(report.BlockingReasons, blk1...)
		report.BlockingReasons = append(report.BlockingReasons, blk2...)
		report.BlockingReasons = append(report.BlockingReasons, blk6...)
		report.Warnings = append(report.Warnings, warn2...)
		report.Warnings = append(report.Warnings, warn6...)
		report.Warnings = append(report.Warnings, "Books period not verified (offline XML export)")
		report.CanExportXML = len(report.BlockingReasons) == 0 && previewPtr != nil
		report.CanPush = false

		return safetyEvalResult{
			report:         report,
			preview:        previewPtr,
			settings:       settings,
			xmlExportLogID: xmlLogID,
		}, nil
	}

	// Live mode: evaluate Check 3 (Loaded Company), Check 4 (Live Masters + Billwise), Check 2 (with live BooksFrom + live VoucherTypes), and Check 5 (Duplicate/Adopt).
	var client *TallyClient
	var matchedCo *models.TallyLoadedCompany
	var chk3, chk4, chk5 models.TallySafetyCheck
	var blk3, blk4, blk5 []string
	var warn3, warn4, warn5 []string
	var liveVTypes []models.TallyVoucherType
	var adoptExisting *TallyExistingVoucher

	client, clientErr := s.newTallyClient(settings)
	if clientErr != nil {
		msg := fmt.Sprintf("invalid Tally server configuration: %v", clientErr)
		chk3 = models.TallySafetyCheck{ID: "loaded_company_guid", Name: "Loaded Tally Company Match", Status: checkStatusBlock, Passed: false, Message: msg}
		chk4 = models.TallySafetyCheck{ID: "live_masters_and_billwise", Name: "Live Masters & Bill-wise Check", Status: checkStatusSkipped, Passed: false, Message: msg}
		chk5 = models.TallySafetyCheck{ID: "live_duplicate_check", Name: "Live Tally Duplicate Check", Status: checkStatusSkipped, Passed: false, Message: msg}
		blk3 = []string{msg}
	} else {
		companies, compErr := client.GetLoadedCompanies(ctx)
		if compErr != nil {
			msg := fmt.Sprintf("Tally Prime unreachable (%v)", compErr)
			chk3 = models.TallySafetyCheck{ID: "loaded_company_guid", Name: "Loaded Tally Company Match", Status: checkStatusBlock, Passed: false, Message: msg}
			chk4 = models.TallySafetyCheck{ID: "live_masters_and_billwise", Name: "Live Masters & Bill-wise Check", Status: checkStatusSkipped, Passed: false, Message: "Skipped because Tally is unreachable"}
			chk5 = models.TallySafetyCheck{ID: "live_duplicate_check", Name: "Live Tally Duplicate Check", Status: checkStatusSkipped, Passed: false, Message: "Skipped because Tally is unreachable"}
			blk3 = []string{msg}
		} else {
			chk3, matchedCo, blk3, warn3 = CheckLoadedCompanyGUID(settings, companies)
			if matchedCo != nil && previewPtr != nil {
				chk4, liveVTypes, blk4, warn4 = CheckLiveMastersAndBillwise(ctx, client, matchedCo.Name, previewPtr)
				if settings.LiveDuplicateCheckEnabled {
					chk5, adoptExisting, blk5, warn5 = CheckLiveDuplicateAndAdopt(ctx, client, matchedCo.Name, *previewPtr, xmlLogID)
				} else {
					chk5 = models.TallySafetyCheck{
						ID:      "live_duplicate_check",
						Name:    "Live Tally Duplicate Check",
						Status:  checkStatusSkipped,
						Passed:  true,
						Message: "Disabled in Tally Settings (Check 5 skipped)",
					}
				}
			} else {
				skipMsg := "Skipped because configured Tally company is not loaded"
				if previewErr != nil {
					skipMsg = previewErr.Error()
				}
				chk4 = models.TallySafetyCheck{ID: "live_masters_and_billwise", Name: "Live Masters & Bill-wise Check", Status: checkStatusSkipped, Passed: false, Message: skipMsg}
				chk5 = models.TallySafetyCheck{ID: "live_duplicate_check", Name: "Live Tally Duplicate Check", Status: checkStatusSkipped, Passed: false, Message: skipMsg}
			}
		}
	}

	vTypesForCheck2 := cachedVTypes
	if len(liveVTypes) > 0 {
		vTypesForCheck2 = liveVTypes
	}
	chk2, blk2, warn2 := CheckMathInputsAndBooksPeriod(previewPtr, calcCtx, settings, vTypesForCheck2, matchedCo, false)
	if previewErr != nil && len(blk2) == 0 {
		blk2 = append(blk2, previewErr.Error())
		chk2.Status = checkStatusBlock
		chk2.Passed = false
		chk2.Message = previewErr.Error()
	}

	// Offline export readiness depends solely on Check 1 + offline Check 2 invariants
	_, offlineBlk2, _ := CheckMathInputsAndBooksPeriod(previewPtr, calcCtx, settings, cachedVTypes, nil, true)
	report.CanExportXML = len(blk1) == 0 && len(offlineBlk2) == 0 && previewPtr != nil

	if matchedCo != nil {
		report.BooksPeriodVerified = true
	}

	var detChk6 []models.TallyAIAuditFinding
	if settings.AIFirewallEnabled {
		detChk6 = runDeterministicShipmentFirewall(previewPtr)
	}
	chk6, blk6, warn6 := buildCheck6Firewall(db, targetKindShipmentVoucher, strings.TrimSpace(req.ShipmentID), kind, settings, previewPtr, detChk6)

	report.Checks = []models.TallySafetyCheck{chk1, chk2, chk3, chk4, chk5, chk6}
	if !settings.LivePushEnabled {
		gateMsg := "Live Tally push is disabled (Phase 1a mode) — Administrator must enable Live Push in Tally Name Mapping"
		report.Checks = append(report.Checks, models.TallySafetyCheck{
			ID:      "live_push_enabled",
			Name:    "Live Push Gate (Phase 1b)",
			Status:  checkStatusBlock,
			Passed:  false,
			Message: gateMsg,
		})
		report.BlockingReasons = append(report.BlockingReasons, gateMsg)
	}

	for _, b := range [][]string{blk1, blk2, blk3, blk4, blk5, blk6} {
		report.BlockingReasons = append(report.BlockingReasons, b...)
	}
	for _, w := range [][]string{warn2, warn3, warn4, warn5, warn6} {
		report.Warnings = append(report.Warnings, w...)
	}
	report.CanPush = settings.LivePushEnabled && len(report.BlockingReasons) == 0 && previewPtr != nil && matchedCo != nil

	return safetyEvalResult{
		report:         report,
		preview:        previewPtr,
		settings:       settings,
		matchedCompany: matchedCo,
		client:         client,
		xmlExportLogID: xmlLogID,
		adoptExisting:  adoptExisting,
	}, nil
}

func (s *Service) loadContextAndMasters(db *sql.DB, shipmentID string) (models.BOECalculationContext, *models.BOEDetail, models.Supplier, models.TallySettings, error) {
	sid := strings.TrimSpace(shipmentID)
	if sid == "" {
		return models.BOECalculationContext{}, nil, models.Supplier{}, models.TallySettings{}, errors.New("shipmentId is required")
	}

	var calcCtx models.BOECalculationContext
	var err error
	if s.sec != nil {
		calcCtx, err = boe_entry.NewService(db, s.sec, s.audit).LoadShipmentContext(sid)
		if err != nil {
			return models.BOECalculationContext{}, nil, models.Supplier{}, models.TallySettings{}, err
		}
	} else {
		sh, shErr := repositories.NewShipmentRepository(db).GetByID(sid)
		if shErr != nil {
			return models.BOECalculationContext{}, nil, models.Supplier{}, models.TallySettings{}, shErr
		}
		calcCtx, _, err = loadSavedShipmentCalcAndBOE(db, sh)
		if err != nil {
			return models.BOECalculationContext{}, nil, models.Supplier{}, models.TallySettings{}, err
		}
	}

	boeID := strings.TrimSpace(calcCtx.Shipment.BOEID)
	if boeID == "" {
		boeID = strings.TrimSpace(calcCtx.Params.BOEID)
	}
	var boe *models.BOEDetail
	if boeID != "" {
		loadedBOE, bErr := loadBOEDetailByID(db, boeID)
		if bErr != nil {
			return models.BOECalculationContext{}, nil, models.Supplier{}, models.TallySettings{}, bErr
		}
		boe = loadedBOE
	}

	var sup models.Supplier
	if strings.TrimSpace(calcCtx.Shipment.SupplierID) != "" {
		loadedSup, sErr := repositories.NewSupplierRepository(db).GetByID(calcCtx.Shipment.SupplierID)
		if sErr == nil {
			sup = loadedSup
		}
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return models.BOECalculationContext{}, nil, models.Supplier{}, models.TallySettings{}, err
	}
	return calcCtx, boe, sup, settings, nil
}

func buildMapperInputForShipment(
	db *sql.DB,
	compID string,
	entryKind string,
	ctx models.BOECalculationContext,
	boe *models.BOEDetail,
	sup models.Supplier,
	settings models.TallySettings,
	req models.TallyPushRequest,
) (MapperInput, error) {
	settings = withDefaultTallySettings(settings)

	var supplierLedger string
	_ = db.QueryRow(`SELECT tally_ledger_name FROM tally_supplier_mappings WHERE supplier_id = ?`, ctx.Shipment.SupplierID).Scan(&supplierLedger)

	purchaseLedger := settings.DefaultPurchaseLedger
	if cat := strings.TrimSpace(ctx.Shipment.GoodsCategory); cat != "" {
		var catLedger string
		if err := db.QueryRow(`SELECT tally_purchase_ledger FROM tally_category_mappings WHERE goods_category = ? COLLATE NOCASE`, cat).Scan(&catLedger); err == nil && strings.TrimSpace(catLedger) != "" {
			purchaseLedger = strings.TrimSpace(catLedger)
		}
	}

	billwiseMap := loadLedgerBillwiseMap(db)

	vtypeName := settings.InvoiceVoucherType
	if strings.EqualFold(strings.TrimSpace(entryKind), EntryKindBOE) {
		vtypeName = settings.BOEVoucherType
	}
	var numberingMethod string
	_ = db.QueryRow(`SELECT numbering_method FROM tally_voucher_type_cache WHERE name = ? COLLATE NOCASE`, strings.TrimSpace(vtypeName)).Scan(&numberingMethod)

	return MapperInput{
		CompanyID:             compID,
		EntryKind:             entryKind,
		Context:               ctx,
		BOE:                   boe,
		Supplier:              sup,
		Settings:              settings,
		SupplierLedgerName:    strings.TrimSpace(supplierLedger),
		SupplierBillwise:      billwiseMap[strings.ToLower(strings.TrimSpace(supplierLedger))],
		PurchaseLedgerName:    strings.TrimSpace(purchaseLedger),
		PurchaseBillwise:      billwiseMap[strings.ToLower(strings.TrimSpace(purchaseLedger))],
		IGSTBillwise:          billwiseMap[strings.ToLower(strings.TrimSpace(settings.IGSTLedger))],
		CustomsDutyBillwise:   billwiseMap[strings.ToLower(strings.TrimSpace(settings.CustomsDutyLedger))],
		AdvanceBillwise:       billwiseMap[strings.ToLower(strings.TrimSpace(settings.CustomsAdvanceLedger))],
		NumberingMethod:       strings.TrimSpace(numberingMethod),
		VoucherDateOverride:   req.VoucherDate,
		VoucherNumberOverride: req.VoucherNumber,
		PrimaryRefNoOverride:  req.PrimaryRefNo,
		BOERefNoOverride:      req.BOERefNo,
		NarrationOverride:     req.Narration,
	}, nil
}

type savedBOECalcRow struct {
	calcID   string
	boeID    string
	status   string
	formJSON string
	itemJSON string
	resJSON  string
}

type shipmentKindKey struct {
	shipmentID string
	entryKind  string
}

const batchQueryChunkSize = 500

func inPlaceholders(items []string) (string, []any) {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(items)), ",")
	args := make([]any, len(items))
	for i, id := range items {
		args[i] = id
	}
	return placeholders, args
}

func newBaseBOECalculationContext(sh models.Shipment) models.BOECalculationContext {
	return models.BOECalculationContext{
		Shipment: sh,
		Params: models.BOECalcParams{
			ShipmentID: sh.ID,
			BOEID:      sh.BOEID,
			Status:     "Awaiting BOE Data",
		},
	}
}

func applySavedCalcRow(ctx *models.BOECalculationContext, sh models.Shipment, calc savedBOECalcRow) {
	var params models.BOECalcParams
	var result models.BOECalculationResult
	if json.Unmarshal([]byte(calc.formJSON), &params) == nil && json.Unmarshal([]byte(calc.resJSON), &result) == nil {
		params.ID = calc.calcID
		if sh.BOEID != "" {
			params.BOEID = sh.BOEID
		} else {
			params.BOEID = calc.boeID
		}
		params.Status = calc.status
		if len(params.LineItems) == 0 {
			_ = json.Unmarshal([]byte(calc.itemJSON), &params.LineItems)
		}
		ctx.Params = params
		ctx.Result = result
		ctx.HasSaved = true
	}
}

func batchLoadLatestBOECalculations(db *sql.DB, shipmentIDs []string) (map[string]savedBOECalcRow, error) {
	out := make(map[string]savedBOECalcRow, len(shipmentIDs))
	for start := 0; start < len(shipmentIDs); start += batchQueryChunkSize {
		end := min(start+batchQueryChunkSize, len(shipmentIDs))
		chunk := shipmentIDs[start:end]
		placeholders, args := inPlaceholders(chunk)
		query := fmt.Sprintf(`
			SELECT shipment_id, id, COALESCE(boe_id,''), status, form_values_json, item_inputs_json, calculation_result_json
			FROM (
				SELECT shipment_id, id, boe_id, status, form_values_json, item_inputs_json, calculation_result_json,
				       ROW_NUMBER() OVER (PARTITION BY shipment_id ORDER BY created_at DESC, rowid DESC) AS rn
				FROM boe_calculations
				WHERE deleted_at IS NULL AND shipment_id IN (%s)
			)
			WHERE rn = 1`, placeholders)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("batch load boe_calculations: %w", err)
		}
		for rows.Next() {
			var sid string
			var calc savedBOECalcRow
			if scanErr := rows.Scan(&sid, &calc.calcID, &calc.boeID, &calc.status, &calc.formJSON, &calc.itemJSON, &calc.resJSON); scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan batch boe_calculations: %w", scanErr)
			}
			out[sid] = calc
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

func batchLoadBOEDetails(db *sql.DB, boeIDs []string) (map[string]*models.BOEDetail, error) {
	out := make(map[string]*models.BOEDetail, len(boeIDs))
	for start := 0; start < len(boeIDs); start += batchQueryChunkSize {
		end := min(start+batchQueryChunkSize, len(boeIDs))
		chunk := boeIDs[start:end]
		placeholders, args := inPlaceholders(chunk)
		query := fmt.Sprintf(`
			SELECT id, be_number, be_date, location, total_assessment_value, duty_amount,
			       COALESCE(payment_date,''), COALESCE(duty_paid,0), COALESCE(challan_number,''),
			       COALESCE(ref_id,''), COALESCE(transaction_id,''),
			       COALESCE(boe_stage,'FIRST_COPY'), COALESCE(first_copy_date,''),
			       COALESCE(final_copy_date,''), COALESCE(ooc_date,'')
			FROM boe_details
			WHERE deleted_at IS NULL AND id IN (%s)`, placeholders)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("batch load boe_details: %w", err)
		}
		for rows.Next() {
			var b models.BOEDetail
			if scanErr := rows.Scan(
				&b.ID, &b.BENumber, &b.BEDate, &b.Location, &b.TotalAssessmentValue, &b.DutyAmount,
				&b.PaymentDate, &b.DutyPaid, &b.ChallanNumber, &b.RefID, &b.TransactionID,
				&b.BOEStage, &b.FirstCopyDate, &b.FinalCopyDate, &b.OOCDate,
			); scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan batch boe_details: %w", scanErr)
			}
			out[b.ID] = &b
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

func batchLoadContainerDeliverySummaries(db *sql.DB, shipmentIDs []string) (map[string]ContainerDeliverySummary, error) {
	out := make(map[string]ContainerDeliverySummary, len(shipmentIDs))
	if len(shipmentIDs) == 0 {
		return out, nil
	}
	for start := 0; start < len(shipmentIDs); start += batchQueryChunkSize {
		end := min(start+batchQueryChunkSize, len(shipmentIDs))
		chunk := shipmentIDs[start:end]
		placeholders, args := inPlaceholders(chunk)
		query := fmt.Sprintf(`
			SELECT shipment_id, UPPER(TRIM(COALESCE(delivery_status,''))), COUNT(*)
			FROM shipment_containers
			WHERE deleted_at IS NULL AND shipment_id IN (%s)
			GROUP BY shipment_id, UPPER(TRIM(COALESCE(delivery_status,'')))`, placeholders)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("batch load shipment_containers: %w", err)
		}
		for rows.Next() {
			var shipmentID, status string
			var count int
			if scanErr := rows.Scan(&shipmentID, &status, &count); scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("batch load shipment_containers: %w", scanErr)
			}
			sum := out[shipmentID]
			sum.Total += count
			switch status {
			case "DELIVERED":
				sum.Delivered += count
			case "IN_WAREHOUSE":
				sum.InWarehouse += count
			}
			out[shipmentID] = sum
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("batch load shipment_containers: %w", err)
		}
		_ = rows.Close()
	}
	return out, nil
}

func loadContainerDeliverySummary(db *sql.DB, shipmentID string) (ContainerDeliverySummary, error) {
	sid := strings.TrimSpace(shipmentID)
	if sid == "" {
		return ContainerDeliverySummary{}, nil
	}
	byID, err := batchLoadContainerDeliverySummaries(db, []string{sid})
	if err != nil {
		return ContainerDeliverySummary{}, err
	}
	return byID[sid], nil
}

func batchLoadRankedTallyLogs(db *sql.DB, shipmentIDs []string, baselineOnly bool) (map[shipmentKindKey]models.TallyVoucherLog, error) {
	out := make(map[shipmentKindKey]models.TallyVoucherLog, len(shipmentIDs)*2)
	const summaryLogColumns = `
		id, shipment_id, boe_id, boe_calc_id, entry_kind, voucher_type, voucher_date,
		total_amount_inr, primary_ref_no, boe_ref_no, ref_type, narration, remote_id,
		status, tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
		source_hash, source_snapshot_json, '' AS request_xml, '' AS response_xml, error_message,
		pushed_by, pushed_at, reset_reason, reset_by, reset_at`

	orderExpr := fmt.Sprintf("CASE WHEN status IN (%s) THEN 0 WHEN status = 'XML_EXPORTED' THEN 1 ELSE 2 END ASC, pushed_at DESC, rowid DESC", activeLockStatusSQL)
	statusFilter := ""
	if baselineOnly {
		orderExpr = "CASE WHEN status IN ('PUSHED', 'MANUAL_DONE') THEN 0 ELSE 1 END ASC, pushed_at DESC, rowid DESC"
		statusFilter = " AND status IN ('PUSHED', 'XML_EXPORTED', 'MANUAL_DONE')"
	}

	for start := 0; start < len(shipmentIDs); start += batchQueryChunkSize {
		end := min(start+batchQueryChunkSize, len(shipmentIDs))
		chunk := shipmentIDs[start:end]
		placeholders, args := inPlaceholders(chunk)
		query := fmt.Sprintf(`
			SELECT %s
			FROM (
				SELECT %s,
				       ROW_NUMBER() OVER (
				           PARTITION BY shipment_id, entry_kind
				           ORDER BY %s
				       ) AS rn
				FROM tally_voucher_logs
				WHERE shipment_id IN (%s)%s
			)
			WHERE rn = 1`, summaryLogColumns, summaryLogColumns, orderExpr, placeholders, statusFilter)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("batch load tally_voucher_logs: %w", err)
		}
		for rows.Next() {
			l, scanErr := scanTallyLog(rows)
			if scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan batch tally_voucher_logs: %w", scanErr)
			}
			out[shipmentKindKey{shipmentID: l.ShipmentID, entryKind: l.EntryKind}] = l
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

func loadSavedShipmentCalcAndBOE(db *sql.DB, sh models.Shipment) (models.BOECalculationContext, *models.BOEDetail, error) {
	ctx := newBaseBOECalculationContext(sh)

	var calc savedBOECalcRow
	err := db.QueryRow(`
		SELECT id, COALESCE(boe_id,''), status, form_values_json, item_inputs_json, calculation_result_json
		FROM boe_calculations
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at DESC, rowid DESC LIMIT 1`, sh.ID,
	).Scan(&calc.calcID, &calc.boeID, &calc.status, &calc.formJSON, &calc.itemJSON, &calc.resJSON)
	if err == nil {
		applySavedCalcRow(&ctx, sh, calc)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return models.BOECalculationContext{}, nil, fmt.Errorf("load boe_calculations for shipment %q: %w", sh.ID, err)
	}

	targetBOEID := strings.TrimSpace(sh.BOEID)
	if targetBOEID == "" {
		targetBOEID = strings.TrimSpace(ctx.Params.BOEID)
	}
	var boe *models.BOEDetail
	if targetBOEID != "" {
		b, bErr := loadBOEDetailByID(db, targetBOEID)
		if bErr != nil {
			return models.BOECalculationContext{}, nil, bErr
		}
		boe = b
	}
	return ctx, boe, nil
}

func loadBOEDetailByID(db *sql.DB, boeID string) (*models.BOEDetail, error) {
	var b models.BOEDetail
	err := db.QueryRow(`
		SELECT id, be_number, be_date, location, total_assessment_value, duty_amount,
		       COALESCE(payment_date,''), COALESCE(duty_paid,0), COALESCE(challan_number,''),
		       COALESCE(ref_id,''), COALESCE(transaction_id,''),
		       COALESCE(boe_stage,'FIRST_COPY'), COALESCE(first_copy_date,''),
		       COALESCE(final_copy_date,''), COALESCE(ooc_date,'')
		FROM boe_details
		WHERE id = ? AND deleted_at IS NULL`, strings.TrimSpace(boeID),
	).Scan(
		&b.ID, &b.BENumber, &b.BEDate, &b.Location, &b.TotalAssessmentValue, &b.DutyAmount,
		&b.PaymentDate, &b.DutyPaid, &b.ChallanNumber, &b.RefID, &b.TransactionID,
		&b.BOEStage, &b.FirstCopyDate, &b.FinalCopyDate, &b.OOCDate,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load boe_details %q: %w", boeID, err)
	}
	return &b, nil
}

func loadTallySettings(db *sql.DB) (models.TallySettings, error) {
	var s models.TallySettings
	var liveInt int
	var requireDeliveryInt int
	var aiStrictInt int
	var liveDupInt int
	var aiFirewallInt int
	err := db.QueryRow(`
		SELECT id, server_url, tally_company_name, tally_company_guid, tally_lock_date,
		       invoice_voucher_type, boe_voucher_type, default_purchase_ledger, igst_ledger,
		       customs_duty_ledger, customs_advance_ledger, boe_ref_prefix,
		       invoice_supplier_ref_type, boe_advance_ref_type, read_timeout_sec, write_timeout_sec,
		       live_push_enabled, require_delivery_for_push, COALESCE(ai_firewall_strict_block, 0),
		       COALESCE(live_duplicate_check_enabled, 1), COALESCE(ai_firewall_enabled, 1),
		       expense_voucher_type, expense_cgst_ledger, expense_sgst_ledger, expense_igst_ledger,
		       expense_tds_ledger, expense_round_off_ledger, expense_default_voucher_date,
		       expense_line_ref_source, expense_narration_template, expense_go_live_date,
		       COALESCE(payment_voucher_type, 'Payment'), COALESCE(forex_gain_ledger, 'Foreign Exchange Gain'),
		       COALESCE(forex_loss_ledger, 'Foreign Exchange Loss'), COALESCE(bank_charges_ledger, 'Bank Charges'),
		       last_synced_at, updated_at, updated_by
		FROM tally_settings
		WHERE id = 1`,
	).Scan(
		&s.ID, &s.ServerURL, &s.TallyCompanyName, &s.TallyCompanyGUID, &s.TallyLockDate,
		&s.InvoiceVoucherType, &s.BOEVoucherType, &s.DefaultPurchaseLedger, &s.IGSTLedger,
		&s.CustomsDutyLedger, &s.CustomsAdvanceLedger, &s.BOERefPrefix,
		&s.InvoiceSupplierRefType, &s.BOEAdvanceRefType, &s.ReadTimeoutSec, &s.WriteTimeoutSec,
		&liveInt, &requireDeliveryInt, &aiStrictInt, &liveDupInt, &aiFirewallInt,
		&s.ExpenseVoucherType, &s.ExpenseCGSTLedger, &s.ExpenseSGSTLedger, &s.ExpenseIGSTLedger,
		&s.ExpenseTDSLedger, &s.ExpenseRoundOffLedger, &s.ExpenseDefaultVoucherDate,
		&s.ExpenseLineRefSource, &s.ExpenseNarrationTemplate, &s.ExpenseGoLiveDate,
		&s.PaymentVoucherType, &s.ForexGainLedger, &s.ForexLossLedger, &s.BankChargesLedger,
		&s.LastSyncedAt, &s.UpdatedAt, &s.UpdatedBy,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return withDefaultTallySettings(models.TallySettings{
			ID:                        1,
			ServerURL:                 "http://localhost:9000",
			ReadTimeoutSec:            defaultReadTimeoutSeconds,
			WriteTimeoutSec:           defaultWriteTimeoutSeconds,
			RequireDeliveryForPush:    true,
			LiveDuplicateCheckEnabled: true,
			AIFirewallEnabled:         true,
		}), nil
	}
	if err != nil {
		return models.TallySettings{}, fmt.Errorf("load tally_settings: %w", err)
	}
	s.LivePushEnabled = liveInt == 1
	s.RequireDeliveryForPush = requireDeliveryInt == 1
	s.AIFirewallStrictBlock = aiStrictInt == 1
	s.LiveDuplicateCheckEnabled = liveDupInt == 1
	s.AIFirewallEnabled = aiFirewallInt == 1
	return withDefaultTallySettings(s), nil
}

type sqlQueryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func loadMappingsBundle(db *sql.DB) (models.TallyMappingsBundle, error) {
	return loadMappingsBundleWithQueryer(db)
}

func loadMappingsBundleTx(tx *sql.Tx) (models.TallyMappingsBundle, error) {
	return loadMappingsBundleWithQueryer(tx)
}

func loadMappingsBundleWithQueryer(q sqlQueryer) (models.TallyMappingsBundle, error) {
	supRows, err := q.Query(`
		SELECT m.id, m.supplier_id, COALESCE(sup.supplier_name, ''), COALESCE(sup.short_name, ''),
		       m.tally_ledger_name, lc.is_billwise_on, m.updated_at, m.updated_by
		FROM tally_supplier_mappings m
		LEFT JOIN suppliers sup ON sup.id = m.supplier_id
		LEFT JOIN tally_ledger_cache lc ON lc.name = m.tally_ledger_name COLLATE NOCASE
		ORDER BY COALESCE(sup.supplier_name, m.supplier_id) COLLATE NOCASE ASC`)
	if err != nil {
		return models.TallyMappingsBundle{}, fmt.Errorf("query supplier mappings: %w", err)
	}
	defer supRows.Close()

	var supMappings []models.TallySupplierMapping
	for supRows.Next() {
		var m models.TallySupplierMapping
		var bw sql.NullInt64
		if scanErr := supRows.Scan(
			&m.ID, &m.SupplierID, &m.SupplierName, &m.SupplierShortName,
			&m.TallyLedgerName, &bw, &m.UpdatedAt, &m.UpdatedBy,
		); scanErr != nil {
			return models.TallyMappingsBundle{}, scanErr
		}
		if bw.Valid {
			v := bw.Int64 == 1
			m.IsBillwiseOn = &v
		}
		supMappings = append(supMappings, m)
	}
	if err := supRows.Err(); err != nil {
		return models.TallyMappingsBundle{}, err
	}

	catRows, err := q.Query(`
		SELECT id, goods_category, tally_purchase_ledger, updated_at, updated_by
		FROM tally_category_mappings
		ORDER BY goods_category COLLATE NOCASE ASC`)
	if err != nil {
		return models.TallyMappingsBundle{}, fmt.Errorf("query category mappings: %w", err)
	}
	defer catRows.Close()

	var catMappings []models.TallyCategoryMapping
	for catRows.Next() {
		var m models.TallyCategoryMapping
		if scanErr := catRows.Scan(&m.ID, &m.GoodsCategory, &m.TallyPurchaseLedger, &m.UpdatedAt, &m.UpdatedBy); scanErr != nil {
			return models.TallyMappingsBundle{}, scanErr
		}
		catMappings = append(catMappings, m)
	}
	if err := catRows.Err(); err != nil {
		return models.TallyMappingsBundle{}, err
	}

	return models.TallyMappingsBundle{
		SupplierMappings: supMappings,
		CategoryMappings: catMappings,
	}, nil
}

func loadCachedLedgers(db *sql.DB) ([]models.TallyLedger, error) {
	rows, err := db.Query(`
		SELECT name, parent_group, is_billwise_on, synced_at
		FROM tally_ledger_cache
		ORDER BY name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, fmt.Errorf("query tally_ledger_cache: %w", err)
	}
	defer rows.Close()

	var out []models.TallyLedger
	for rows.Next() {
		var l models.TallyLedger
		var bw int
		if scanErr := rows.Scan(&l.Name, &l.ParentGroup, &bw, &l.SyncedAt); scanErr != nil {
			return nil, scanErr
		}
		l.IsBillwiseOn = bw == 1
		out = append(out, l)
	}
	return out, rows.Err()
}

func loadCachedVoucherTypes(db *sql.DB) ([]models.TallyVoucherType, error) {
	rows, err := db.Query(`
		SELECT name, parent_type, numbering_method, synced_at
		FROM tally_voucher_type_cache
		ORDER BY name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, fmt.Errorf("query tally_voucher_type_cache: %w", err)
	}
	defer rows.Close()

	var out []models.TallyVoucherType
	for rows.Next() {
		var vt models.TallyVoucherType
		if scanErr := rows.Scan(&vt.Name, &vt.ParentType, &vt.NumberingMethod, &vt.SyncedAt); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, vt)
	}
	return out, rows.Err()
}

func loadLedgerBillwiseMap(db *sql.DB) map[string]bool {
	out := make(map[string]bool)
	rows, err := db.Query(`SELECT name, is_billwise_on FROM tally_ledger_cache`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var bw int
		if rows.Scan(&name, &bw) == nil {
			out[strings.ToLower(strings.TrimSpace(name))] = bw == 1
		}
	}
	return out
}

const tallyLogColumns = `
	id, shipment_id, boe_id, boe_calc_id, entry_kind, voucher_type, voucher_date,
	total_amount_inr, primary_ref_no, boe_ref_no, ref_type, narration, remote_id,
	status, tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
	source_hash, source_snapshot_json, request_xml, response_xml, error_message,
	pushed_by, pushed_at, reset_reason, reset_by, reset_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTallyLog(s rowScanner) (models.TallyVoucherLog, error) {
	var l models.TallyVoucherLog
	err := s.Scan(
		&l.ID, &l.ShipmentID, &l.BOEID, &l.BOECalcID, &l.EntryKind, &l.VoucherType, &l.VoucherDate,
		&l.TotalAmountINR, &l.PrimaryRefNo, &l.BOERefNo, &l.RefType, &l.Narration, &l.RemoteID,
		&l.Status, &l.TallyMasterID, &l.TallyVoucherNumber, &l.TallyCompanyGUID, &l.AlteredCount,
		&l.SourceHash, &l.SourceSnapshotJSON, &l.RequestXML, &l.ResponseXML, &l.ErrorMessage,
		&l.PushedBy, &l.PushedAt, &l.ResetReason, &l.ResetBy, &l.ResetAt,
	)
	return l, err
}

func loadTallyLogByID(db *sql.DB, logID string) (models.TallyVoucherLog, error) {
	row := db.QueryRow(`SELECT `+tallyLogColumns+` FROM tally_voucher_logs WHERE id = ?`, strings.TrimSpace(logID))
	l, err := scanTallyLog(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.TallyVoucherLog{}, fmt.Errorf("tally log %q not found", logID)
	}
	return l, err
}

func loadTallyLogByIDTx(tx *sql.Tx, logID string) (models.TallyVoucherLog, error) {
	row := tx.QueryRow(`SELECT `+tallyLogColumns+` FROM tally_voucher_logs WHERE id = ?`, strings.TrimSpace(logID))
	l, err := scanTallyLog(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.TallyVoucherLog{}, fmt.Errorf("tally log %q not found", logID)
	}
	return l, err
}

func insertTallyLogTx(tx *sql.Tx, l models.TallyVoucherLog) error {
	_, err := tx.Exec(`
		INSERT INTO tally_voucher_logs (
			id, shipment_id, boe_id, boe_calc_id, entry_kind, voucher_type, voucher_date,
			total_amount_inr, primary_ref_no, boe_ref_no, ref_type, narration, remote_id,
			status, tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
			source_hash, source_snapshot_json, request_xml, response_xml, error_message,
			pushed_by, pushed_at, reset_reason, reset_by, reset_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.ShipmentID, l.BOEID, l.BOECalcID, l.EntryKind, l.VoucherType, l.VoucherDate,
		l.TotalAmountINR, l.PrimaryRefNo, l.BOERefNo, l.RefType, l.Narration, l.RemoteID,
		l.Status, l.TallyMasterID, l.TallyVoucherNumber, l.TallyCompanyGUID, l.AlteredCount,
		l.SourceHash, l.SourceSnapshotJSON, l.RequestXML, l.ResponseXML, l.ErrorMessage,
		l.PushedBy, l.PushedAt, l.ResetReason, l.ResetBy, l.ResetAt,
	)
	if err != nil {
		return fmt.Errorf("insert tally_voucher_logs: %w", err)
	}
	return nil
}

func updateLogOutcomeTx(
	db *sql.DB,
	aud *audit.Service,
	userID string,
	beforeRow models.TallyVoucherLog,
	newStatus, masterID, vchNumber string,
	alteredCount int,
	responseXML, errMsg string,
) error {
	return transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`
			UPDATE tally_voucher_logs
			SET status = ?,
			    tally_master_id = ?,
			    tally_voucher_number = ?,
			    altered_count = ?,
			    response_xml = ?,
			    error_message = ?
			WHERE id = ?`,
			newStatus, masterID, vchNumber, alteredCount, responseXML, errMsg, beforeRow.ID,
		); err != nil {
			return fmt.Errorf("update tally_voucher_logs %q to %s: %w", beforeRow.ID, newStatus, err)
		}
		afterRow, aErr := loadTallyLogByIDTx(tx, beforeRow.ID)
		if aErr != nil {
			return aErr
		}
		if aud != nil {
			if audErr := aud.RecordTableAuditTx(tx, "tally_voucher_logs", beforeRow.ID, "UPDATE", userID, beforeRow, afterRow, map[string]any{"status": newStatus}); audErr != nil {
				return audErr
			}
		}
		return nil
	})
}

type sqlRowQueryer interface {
	QueryRow(query string, args ...any) *sql.Row
}

func checkConflictingActivePushLock(q sqlRowQueryer, shipmentID, entryKind, excludeLogID string) error {
	var conflictID, conflictStatus string
	query := fmt.Sprintf(`
		SELECT id, status
		FROM tally_voucher_logs
		WHERE shipment_id = ? AND entry_kind = ? AND id != ?
		  AND status IN (%s)
		ORDER BY pushed_at DESC, rowid DESC
		LIMIT 1`, activeLockStatusSQL)
	err := q.QueryRow(query, shipmentID, entryKind, excludeLogID).Scan(&conflictID, &conflictStatus)
	if err == nil {
		return fmt.Errorf(
			"voucher already has an active push lock (log %s, status %s); cannot verify log %s into PUSHED",
			conflictID, conflictStatus, excludeLogID,
		)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check active push lock: %w", err)
	}
	return nil
}

func evaluateKindDriftFromLog(
	entryKind string,
	diffLog *models.TallyVoucherLog,
	ctx models.BOECalculationContext,
	boe *models.BOEDetail,
	currentInputs VoucherSourceInputs,
	currentHash string,
	hasInputs bool,
) (bool, []models.TallyDriftDiff) {
	if diffLog == nil || diffLog.SourceHash == "" {
		return false, nil
	}
	if hasInputs {
		if diffLog.SourceHash == currentHash {
			return false, nil
		}
		return true, computeSourceDriftDiffs(entryKind, *diffLog, currentInputs, currentHash)
	}

	var pushed VoucherSourceInputs
	_ = json.Unmarshal([]byte(diffLog.SourceSnapshotJSON), &pushed)

	var diffs []models.TallyDriftDiff
	if !ctx.HasSaved {
		diffs = append(diffs, models.TallyDriftDiff{
			EntryKind:    entryKind,
			Field:        "boeCalculation",
			PushedValue:  firstNonEmpty(pushed.BOECalcID, diffLog.BOECalcID, "Reconciled"),
			CurrentValue: "Deleted / Missing",
		})
	}
	if boe == nil {
		diffs = append(diffs, models.TallyDriftDiff{
			EntryKind:    entryKind,
			Field:        "boeLink",
			PushedValue:  firstNonEmpty(pushed.BENumber, diffLog.BOEID, "Linked"),
			CurrentValue: "Unlinked / Deleted",
		})
	}
	if len(diffs) == 0 {
		diffs = append(diffs, models.TallyDriftDiff{
			EntryKind:    entryKind,
			Field:        "sourceHash",
			PushedValue:  diffLog.SourceHash,
			CurrentValue: "Unavailable",
		})
	}
	return true, diffs
}

func computeCurrentSourceInputsBestEffort(ctx models.BOECalculationContext, boe *models.BOEDetail) (VoucherSourceInputs, string, bool) {
	if !ctx.HasSaved || boe == nil {
		return VoucherSourceInputs{}, "", false
	}
	invNorm, err := validation.NormalizeDate(ctx.Shipment.InvoiceDate)
	if err != nil {
		invNorm = strings.TrimSpace(ctx.Shipment.InvoiceDate)
	}
	beNorm, err := validation.NormalizeDate(boe.BEDate)
	if err != nil {
		beNorm = strings.TrimSpace(boe.BEDate)
	}

	var invAmt int64
	if ctx.Shipment.InvoiceValue > 0 && ctx.Params.ExchangeRate > 0 {
		if v, cErr := computeInvoiceAmountINR(ctx.Shipment.InvoiceValue, ctx.Shipment.InvoiceCurrency, ctx.Params.ExchangeRate); cErr == nil {
			invAmt = v
		}
	}
	grandTotalINR, _ := toRupeesChecked("CustomsDutyTotal", ctx.Result.CustomsDutyTotal)
	igstINR, _ := toRupeesChecked("IGSTTotal", ctx.Result.IGSTTotal)
	dutyPaidINR := grandTotalINR - igstINR

	inputs := VoucherSourceInputs{
		InvoiceAmountINR:      invAmt,
		IGSTINR:               igstINR,
		CustomsDutyPaidINR:    dutyPaidINR,
		GrandTotalINR:         grandTotalINR,
		InvoiceNumber:         strings.TrimSpace(ctx.Shipment.InvoiceNumber),
		NormalizedInvoiceDate: invNorm,
		BENumber:              strings.TrimSpace(boe.BENumber),
		NormalizedBEDate:      beNorm,
		BOECalcID:             strings.TrimSpace(ctx.Params.ID),
	}
	return inputs, ComputeSourceHash(inputs), true
}

func computeSourceDriftDiffs(entryKind string, logRow models.TallyVoucherLog, current VoucherSourceInputs, currentHash string) []models.TallyDriftDiff {
	var pushed VoucherSourceInputs
	if err := json.Unmarshal([]byte(logRow.SourceSnapshotJSON), &pushed); err != nil {
		return []models.TallyDriftDiff{{
			EntryKind:    entryKind,
			Field:        "sourceHash",
			PushedValue:  logRow.SourceHash,
			CurrentValue: currentHash,
		}}
	}

	var diffs []models.TallyDriftDiff
	addInt := func(field string, prev, cur int64) {
		if prev != cur {
			diffs = append(diffs, models.TallyDriftDiff{
				EntryKind:    entryKind,
				Field:        field,
				PushedValue:  strconv.FormatInt(prev, 10),
				CurrentValue: strconv.FormatInt(cur, 10),
			})
		}
	}
	addStr := func(field, prev, cur string) {
		if strings.TrimSpace(prev) != strings.TrimSpace(cur) {
			diffs = append(diffs, models.TallyDriftDiff{
				EntryKind:    entryKind,
				Field:        field,
				PushedValue:  prev,
				CurrentValue: cur,
			})
		}
	}

	addInt("invoiceAmountInr", pushed.InvoiceAmountINR, current.InvoiceAmountINR)
	addInt("igstInr", pushed.IGSTINR, current.IGSTINR)
	addInt("customsDutyPaidInr", pushed.CustomsDutyPaidINR, current.CustomsDutyPaidINR)
	addInt("grandTotalInr", pushed.GrandTotalINR, current.GrandTotalINR)
	addStr("invoiceNumber", pushed.InvoiceNumber, current.InvoiceNumber)
	addStr("normalizedInvoiceDate", pushed.NormalizedInvoiceDate, current.NormalizedInvoiceDate)
	addStr("beNumber", pushed.BENumber, current.BENumber)
	addStr("normalizedBeDate", pushed.NormalizedBEDate, current.NormalizedBEDate)
	addStr("boeCalcId", pushed.BOECalcID, current.BOECalcID)

	if len(diffs) == 0 {
		diffs = append(diffs, models.TallyDriftDiff{
			EntryKind:    entryKind,
			Field:        "sourceHash",
			PushedValue:  logRow.SourceHash,
			CurrentValue: currentHash,
		})
	}
	return diffs
}

func normalizeRefType(raw, fallback string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	switch {
	case strings.EqualFold(trimmed, "New Ref"):
		return "New Ref"
	case strings.EqualFold(trimmed, "Agst Ref"):
		return "Agst Ref"
	default:
		return ""
	}
}

func clampTimeout(v, fallback int) int {
	if v <= 0 {
		return fallback
	}
	if v > maxTimeoutSeconds {
		return maxTimeoutSeconds
	}
	return v
}

func defaultIfEmpty(raw, fallback string) string {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		return trimmed
	}
	return fallback
}

func sanitizeFileSegment(s string) string {
	escaped := url.PathEscape(strings.TrimSpace(s))
	if escaped == "" {
		return "voucher"
	}
	return escaped
}
