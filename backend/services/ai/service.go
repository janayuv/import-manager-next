package ai

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	configSettingsKey      = "ai_openrouter_config"
	usageSettingsKey       = "ai_openrouter_usage"
	cacheSettingsKeyPrefix = "ai_openrouter_cache_"
	maxCachedEntries       = 50

	TaskTallyAudit     = "tally_audit"
	TaskClassification = "classification"
	TaskExtraction     = "extraction"
	TaskCopilot        = "copilot"
)

var allowedTaskRouteKeys = map[string]bool{
	TaskTallyAudit:     true,
	TaskClassification: true,
	TaskExtraction:     true,
	TaskCopilot:        true,
}

type persistedAIConfig struct {
	Enabled               bool                          `json:"enabled"`
	Provider              string                        `json:"provider"`
	PrimaryModel          string                        `json:"primaryModel"`
	FallbackModels        []string                      `json:"fallbackModels"`
	DailyCallLimit        int                           `json:"dailyCallLimit"`
	RedactSensitiveData   bool                          `json:"redactSensitiveData"`
	LocalBaseURL          string                        `json:"localBaseUrl,omitempty"`
	TaskRoutes            map[string]models.AITaskRoute `json:"taskRoutes,omitempty"`
	CopilotDailyTurnLimit int                           `json:"copilotDailyTurnLimit,omitempty"`
}

type dailyUsageState struct {
	DateUTC string `json:"dateUtc"`
	Count   int    `json:"count"`
}

// Service provides opt-in multi-provider AI assistance (OpenRouter, OpenAI, Google Gemini, DeepSeek, Anthropic Claude)
// backed by Windows Credential Manager and app_settings.
type Service struct {
	db               *sql.DB
	security         *security.Service
	audit            *audit.Service
	secrets          crypto.SecretStore
	restoreCtrl      *connection.RestoreControl
	BaseURL          string
	ProviderBaseURLs map[string]string
	httpClient       *http.Client
	nowFn            func() time.Time

	dbMu          sync.RWMutex
	rateMu        sync.Mutex
	rpmTimestamps []time.Time
}

// NewService creates a multi-provider AI service defaulting to OpenRouter.
func NewService(db *sql.DB, sec *security.Service, aud *audit.Service, secrets crypto.SecretStore) *Service {
	return &Service{
		db:               db,
		security:         sec,
		audit:            aud,
		secrets:          secrets,
		BaseURL:          DefaultBaseURL,
		ProviderBaseURLs: map[string]string{},
		httpClient:       &http.Client{Timeout: DefaultHTTPTimeout},
		nowFn:            func() time.Time { return time.Now().UTC() },
	}
}

// SetDB rebinds the service to an active database handle on company switch.
func (s *Service) SetDB(db *sql.DB) {
	s.dbMu.Lock()
	defer s.dbMu.Unlock()
	s.db = db
}

// SetRestoreControl attaches the shared restore guard so AI write operations fail during maintenance/restore.
func (s *Service) SetRestoreControl(rc *connection.RestoreControl) {
	s.dbMu.Lock()
	defer s.dbMu.Unlock()
	s.restoreCtrl = rc
}

func defaultPersistedConfig() persistedAIConfig {
	fallbacks := make([]string, len(DefaultFallbackModels))
	copy(fallbacks, DefaultFallbackModels)
	return persistedAIConfig{
		Enabled:               false,
		Provider:              DefaultProvider,
		PrimaryModel:          DefaultPrimaryModel,
		FallbackModels:        fallbacks,
		DailyCallLimit:        DefaultDailyCallLimit,
		RedactSensitiveData:   true,
		LocalBaseURL:          LocalDefaultBaseURL,
		CopilotDailyTurnLimit: DefaultCopilotDailyTurnLimit,
	}
}

func normalizeTaskRoutes(in map[string]models.AITaskRoute) map[string]models.AITaskRoute {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]models.AITaskRoute)
	for rawKey, route := range in {
		key := strings.ToLower(strings.TrimSpace(rawKey))
		if !allowedTaskRouteKeys[key] {
			continue
		}
		prov, hasProv := NormalizeSupportedProvider(route.Provider)
		mod := strings.TrimSpace(route.Model)
		if !hasProv && mod == "" {
			continue
		}
		clean := models.AITaskRoute{Model: mod}
		if hasProv {
			clean.Provider = prov
		}
		out[key] = clean
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeConfig(cfg persistedAIConfig) persistedAIConfig {
	cfg.Provider = normalizeProvider(cfg.Provider)
	cfg.PrimaryModel = strings.TrimSpace(cfg.PrimaryModel)
	if cfg.PrimaryModel == "" {
		cfg.PrimaryModel = providerDefaultModel(cfg.Provider)
	}

	seen := map[string]bool{cfg.PrimaryModel: true}
	cleanFallbacks := make([]string, 0, len(cfg.FallbackModels))
	for _, m := range cfg.FallbackModels {
		trimmed := strings.TrimSpace(m)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			cleanFallbacks = append(cleanFallbacks, trimmed)
		}
	}
	if len(cleanFallbacks) == 0 && cfg.Provider == ProviderOpenRouter {
		for _, m := range DefaultFallbackModels {
			if !seen[m] {
				seen[m] = true
				cleanFallbacks = append(cleanFallbacks, m)
			}
		}
	}
	cfg.FallbackModels = cleanFallbacks

	if cfg.DailyCallLimit <= 0 {
		cfg.DailyCallLimit = DefaultDailyCallLimit
	} else if cfg.DailyCallLimit > MaxDailyCallLimit {
		cfg.DailyCallLimit = MaxDailyCallLimit
	}

	if cleanedURL, err := validateLocalBaseURL(cfg.LocalBaseURL); err == nil {
		cfg.LocalBaseURL = cleanedURL
	} else {
		cfg.LocalBaseURL = LocalDefaultBaseURL
	}

	cfg.TaskRoutes = normalizeTaskRoutes(cfg.TaskRoutes)

	if cfg.CopilotDailyTurnLimit <= 0 {
		cfg.CopilotDailyTurnLimit = DefaultCopilotDailyTurnLimit
	} else if cfg.CopilotDailyTurnLimit > MaxCopilotDailyTurnLimit {
		cfg.CopilotDailyTurnLimit = MaxCopilotDailyTurnLimit
	}
	return cfg
}

func (s *Service) resolveBaseURL(provider string) string {
	return s.resolveBaseURLWithConfig(provider, "")
}

func (s *Service) resolveBaseURLWithConfig(provider string, localBaseURL string) string {
	norm := normalizeProvider(provider)
	if s.ProviderBaseURLs != nil {
		if u := strings.TrimSpace(s.ProviderBaseURLs[norm]); u != "" {
			return u
		}
	}
	if norm == ProviderLocal {
		if u, err := validateLocalBaseURL(localBaseURL); err == nil {
			return u
		}
		return LocalDefaultBaseURL
	}
	if strings.TrimSpace(s.BaseURL) != "" && strings.TrimSpace(s.BaseURL) != DefaultBaseURL {
		return strings.TrimSpace(s.BaseURL)
	}
	return providerDefaultBaseURL(norm)
}

func (s *Service) getDB() (*sql.DB, error) {
	s.dbMu.RLock()
	db := s.db
	s.dbMu.RUnlock()
	if db == nil {
		return nil, errors.New("ai service database is not initialized")
	}
	return db, nil
}

func (s *Service) readAppSetting(key string) (string, bool, error) {
	db, err := s.getDB()
	if err != nil {
		return "", false, err
	}
	var val string
	err = db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *Service) writeAppSetting(key, val string) error {
	db, err := s.getDB()
	if err != nil {
		return err
	}
	_, err = db.Exec(
		`INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, datetime('now'))
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, val,
	)
	return err
}

func (s *Service) loadConfig() (persistedAIConfig, error) {
	cfg := defaultPersistedConfig()
	raw, found, err := s.readAppSetting(configSettingsKey)
	if err != nil {
		return cfg, err
	}
	if found && strings.TrimSpace(raw) != "" {
		if unmarshalErr := json.Unmarshal([]byte(raw), &cfg); unmarshalErr != nil {
			return defaultPersistedConfig(), nil
		}
	}
	return normalizeConfig(cfg), nil
}

func (s *Service) loadUsage() (dailyUsageState, error) {
	today := s.nowFn().Format("2006-01-02")
	state := dailyUsageState{DateUTC: today, Count: 0}
	raw, found, err := s.readAppSetting(usageSettingsKey)
	if err != nil {
		return state, err
	}
	if !found || strings.TrimSpace(raw) == "" {
		return state, nil
	}
	var loaded dailyUsageState
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return state, nil
	}
	if loaded.DateUTC != today {
		return state, nil
	}
	return loaded, nil
}

func (s *Service) incrementUsage() error {
	state, err := s.loadUsage()
	if err != nil {
		return err
	}
	state.Count++
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.writeAppSetting(usageSettingsKey, string(raw))
}

func (s *Service) checkAndReserveRateSlot(provider string, dailyLimit int) error {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()

	usage, err := s.loadUsage()
	if err != nil {
		return fmt.Errorf("read AI usage quota: %w", err)
	}
	if usage.Count >= dailyLimit {
		return fmt.Errorf("daily AI call limit reached (%d/%d UTC); resets at 00:00 UTC or adjust limit in Settings", usage.Count, dailyLimit)
	}

	maxRPM := providerMaxRPM(provider)
	now := s.nowFn()
	cutoff := now.Add(-1 * time.Minute)
	kept := s.rpmTimestamps[:0]
	for _, ts := range s.rpmTimestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxRPM {
		return fmt.Errorf("per-minute AI rate limit reached (%d requests/min for %s); wait a few seconds and retry", maxRPM, providerDisplayName(provider))
	}
	s.rpmTimestamps = append(kept, now)
	return nil
}

func (s *Service) resolveAPIKeyForProvider(provider string) (string, error) {
	if s.secrets == nil {
		return "", errors.New("credential store unavailable")
	}
	norm := normalizeProvider(provider)
	key, err := s.secrets.GetSecret(providerKeyAccount(norm))
	if err != nil {
		if errors.Is(err, crypto.ErrSecretNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("read %s API key: %w", providerDisplayName(norm), err)
	}
	return strings.TrimSpace(key), nil
}

func (s *Service) configuredProviderHints() map[string]string {
	hints := make(map[string]string, len(SupportedProviders))
	if s.secrets == nil {
		return hints
	}
	for _, p := range SupportedProviders {
		if k, err := s.resolveAPIKeyForProvider(p); err == nil && k != "" {
			hints[p] = MaskAPIKeyHint(k)
		}
	}
	return hints
}

// GetSettings returns the current AI settings, active provider key status, per-provider key hints, and today's call usage.
func (s *Service) GetSettings() (models.AISettings, error) {
	if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
		return models.AISettings{}, err
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return models.AISettings{}, err
	}
	usage, err := s.loadUsage()
	if err != nil {
		return models.AISettings{}, err
	}
	copilotUsage, _ := s.loadCopilotUsage()
	key, err := s.resolveAPIKeyForProvider(cfg.Provider)
	if err != nil {
		return models.AISettings{}, err
	}
	hasAPIKey := key != ""
	if cfg.Provider == ProviderLocal {
		hasAPIKey = strings.TrimSpace(cfg.LocalBaseURL) != ""
	}
	return models.AISettings{
		Enabled:               cfg.Enabled,
		Provider:              cfg.Provider,
		PrimaryModel:          cfg.PrimaryModel,
		FallbackModels:        cfg.FallbackModels,
		DailyCallLimit:        cfg.DailyCallLimit,
		RedactSensitiveData:   cfg.RedactSensitiveData,
		LocalBaseURL:          cfg.LocalBaseURL,
		TaskRoutes:            cfg.TaskRoutes,
		CopilotDailyTurnLimit: cfg.CopilotDailyTurnLimit,
		CopilotTurnsUsedToday: copilotUsage.Count,
		HasAPIKey:             hasAPIKey,
		APIKeyHint:            MaskAPIKeyHint(key),
		ConfiguredProviders:   s.configuredProviderHints(),
		CallsUsedToday:        usage.Count,
		QuotaDateUTC:          usage.DateUTC,
	}, nil
}

// SaveSettings persists multi-provider AI preferences in app_settings.
func (s *Service) SaveSettings(in models.SaveAISettingsInput) (models.AISettings, error) {
	sess, err := s.security.RequireAnyPermission(
		security.PermAdminSystemTools,
		security.PermAutomationSystemAgent,
		security.PermBackupSettings,
	)
	if err != nil {
		return models.AISettings{}, err
	}
	existing, _ := s.loadConfig()
	localURL := existing.LocalBaseURL
	if strings.TrimSpace(in.LocalBaseURL) != "" {
		validated, vErr := validateLocalBaseURL(in.LocalBaseURL)
		if vErr != nil {
			return models.AISettings{}, vErr
		}
		localURL = validated
	}
	copilotLimit := in.CopilotDailyTurnLimit
	if copilotLimit <= 0 {
		copilotLimit = existing.CopilotDailyTurnLimit
	}
	taskRoutes := in.TaskRoutes
	if taskRoutes == nil && existing.TaskRoutes != nil {
		taskRoutes = existing.TaskRoutes
	}
	cfg := normalizeConfig(persistedAIConfig{
		Enabled:               in.Enabled,
		Provider:              in.Provider,
		PrimaryModel:          in.PrimaryModel,
		FallbackModels:        in.FallbackModels,
		DailyCallLimit:        in.DailyCallLimit,
		RedactSensitiveData:   in.RedactSensitiveData,
		LocalBaseURL:          localURL,
		TaskRoutes:            taskRoutes,
		CopilotDailyTurnLimit: copilotLimit,
	})
	raw, err := json.Marshal(cfg)
	if err != nil {
		return models.AISettings{}, fmt.Errorf("marshal AI settings: %w", err)
	}
	if err := s.writeAppSetting(configSettingsKey, string(raw)); err != nil {
		return models.AISettings{}, fmt.Errorf("persist AI settings: %w", err)
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_SETTINGS_SAVED", "ai_config", configSettingsKey, "SUCCESS", "INFO", cfg)
	}
	return s.GetSettings()
}

// SaveAPIKey stores the API key for the active AI provider securely in Windows Credential Manager.
func (s *Service) SaveAPIKey(apiKey string) (models.AISettings, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		cfg = defaultPersistedConfig()
	}
	return s.SaveProviderAPIKey(cfg.Provider, apiKey)
}

// SaveProviderAPIKey stores an API key for the specified AI provider securely in Windows Credential Manager.
func (s *Service) SaveProviderAPIKey(provider string, apiKey string) (models.AISettings, error) {
	sess, err := s.security.RequireAnyPermission(
		security.PermAdminSystemTools,
		security.PermAutomationSystemAgent,
		security.PermBackupSettings,
	)
	if err != nil {
		return models.AISettings{}, err
	}
	trimmed := strings.TrimSpace(apiKey)
	if trimmed == "" {
		return models.AISettings{}, errors.New("API key cannot be empty")
	}
	if len(trimmed) < 12 {
		return models.AISettings{}, errors.New("API key appears too short")
	}
	if s.secrets == nil {
		return models.AISettings{}, errors.New("credential store unavailable")
	}
	norm := normalizeProvider(provider)
	account := providerKeyAccount(norm)
	if err := s.secrets.SetSecret(account, trimmed); err != nil {
		return models.AISettings{}, fmt.Errorf("store %s API key: %w", providerDisplayName(norm), err)
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_API_KEY_SAVED", "credential", account, "SUCCESS", "SECURITY", map[string]any{
			"provider": norm,
			"hint":     MaskAPIKeyHint(trimmed),
		})
	}
	return s.GetSettings()
}

// DeleteAPIKey removes the stored API key for the active AI provider from Windows Credential Manager.
func (s *Service) DeleteAPIKey() (models.AISettings, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		cfg = defaultPersistedConfig()
	}
	return s.DeleteProviderAPIKey(cfg.Provider)
}

// DeleteProviderAPIKey removes the stored API key for the specified AI provider from Windows Credential Manager.
func (s *Service) DeleteProviderAPIKey(provider string) (models.AISettings, error) {
	sess, err := s.security.RequireAnyPermission(
		security.PermAdminSystemTools,
		security.PermAutomationSystemAgent,
		security.PermBackupSettings,
	)
	if err != nil {
		return models.AISettings{}, err
	}
	if s.secrets == nil {
		return models.AISettings{}, errors.New("credential store unavailable")
	}
	norm := normalizeProvider(provider)
	account := providerKeyAccount(norm)
	if err := s.secrets.DeleteSecret(account); err != nil {
		return models.AISettings{}, fmt.Errorf("delete %s API key: %w", providerDisplayName(norm), err)
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_API_KEY_DELETED", "credential", account, "SUCCESS", "SECURITY", map[string]any{
			"provider": norm,
		})
	}
	return s.GetSettings()
}

// ListFreeModels fetches live zero-cost text chat models from OpenRouter's /models catalog.
func (s *Service) ListFreeModels() ([]models.AIFreeModelOption, error) {
	return s.ListProviderModels(ProviderOpenRouter)
}

// ListProviderModels fetches live chat models for the specified AI provider.
func (s *Service) ListProviderModels(provider string) ([]models.AIFreeModelOption, error) {
	if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	norm := normalizeProvider(provider)
	var apiKey string
	localBaseURL := ""
	if norm == ProviderLocal {
		if cfg, cfgErr := s.loadConfig(); cfgErr == nil {
			localBaseURL = cfg.LocalBaseURL
		}
		if k, kErr := s.resolveAPIKeyForProvider(norm); kErr == nil {
			apiKey = k
		}
	} else if norm != ProviderOpenRouter {
		var err error
		apiKey, err = s.resolveAPIKeyForProvider(norm)
		if err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()
	return fetchProviderModels(ctx, s.httpClient, norm, s.resolveBaseURLWithConfig(norm, localBaseURL), apiKey)
}

func (s *Service) executeCompletion(
	ctx context.Context,
	cfg persistedAIConfig,
	apiKey string,
	systemPrompt string,
	userPrompt string,
	maxTokens int,
) (string, string, error) {
	return s.executeMultimodalCompletionTracked(ctx, "", "general", cfg, apiKey, systemPrompt, userPrompt, nil, maxTokens)
}

func (s *Service) executeCompletionTracked(
	ctx context.Context,
	actorUserID string,
	featureTag string,
	cfg persistedAIConfig,
	apiKey string,
	systemPrompt string,
	userPrompt string,
	maxTokens int,
) (string, string, error) {
	return s.executeMultimodalCompletionTracked(ctx, actorUserID, featureTag, cfg, apiKey, systemPrompt, userPrompt, nil, maxTokens)
}

func (s *Service) executeMultimodalCompletion(
	ctx context.Context,
	cfg persistedAIConfig,
	apiKey string,
	systemPrompt string,
	userPrompt string,
	imageDataURLs []string,
	maxTokens int,
) (string, string, error) {
	return s.executeMultimodalCompletionTracked(ctx, "", "general", cfg, apiKey, systemPrompt, userPrompt, imageDataURLs, maxTokens)
}

func (s *Service) executeMultimodalCompletionTracked(
	ctx context.Context,
	actorUserID string,
	featureTag string,
	cfg persistedAIConfig,
	apiKey string,
	systemPrompt string,
	userPrompt string,
	imageDataURLs []string,
	maxTokens int,
) (string, string, error) {
	if err := s.checkAndReserveRateSlot(cfg.Provider, cfg.DailyCallLimit); err != nil {
		return "", "", err
	}

	candidates := make([]string, 0, 1+len(cfg.FallbackModels))
	candidates = append(candidates, cfg.PrimaryModel)
	candidates = append(candidates, cfg.FallbackModels...)

	modelsToTry := make([]string, 0, len(candidates))
	for _, m := range candidates {
		if strings.Contains(strings.ToLower(m), "embed") {
			continue
		}
		modelsToTry = append(modelsToTry, m)
	}
	if len(modelsToTry) == 0 {
		return "", "", errors.New("selected model is an embedding model and does not support chat completions; choose a text chat model")
	}

	baseURL := s.resolveBaseURLWithConfig(cfg.Provider, cfg.LocalBaseURL)
	var lastErr error
	for _, modelID := range modelsToTry {
		_ = s.incrementUsage()
		start := time.Now()
		text, resolvedModel, usage, err := callProviderChat(ctx, s.httpClient, cfg.Provider, baseURL, apiKey, modelID, systemPrompt, userPrompt, imageDataURLs, maxTokens)
		latencyMs := time.Since(start).Milliseconds()
		if err == nil {
			s.recordUsageLedger(actorUserID, featureTag, cfg.Provider, resolvedModel, usage, latencyMs, "SUCCESS", "")
			return text, resolvedModel, nil
		}
		status := "ERROR"
		if errors.Is(err, context.Canceled) {
			status = "CANCELLED"
		}
		s.recordUsageLedger(actorUserID, featureTag, cfg.Provider, modelID, usage, latencyMs, status, err.Error())
		lastErr = err
		var apiErr *providerAPIError
		if errors.As(err, &apiErr) && apiErr.isRetryableFallback() {
			continue
		}
		return "", "", err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no %s model succeeded", providerDisplayName(cfg.Provider))
	}
	return "", "", lastErr
}

// CompleteTextForTask executes a routed text completion with quota, telemetry ledger logging, and PII/untrusted guardrails.
func (s *Service) CompleteTextForTask(
	ctx context.Context,
	actorUserID string,
	featureTag string,
	taskTag string,
	systemPrompt string,
	userPrompt string,
	maxTokens int,
) (string, string, error) {
	cfg, apiKey, err := s.ResolveConfigForTask(taskTag, false, "", "")
	if err != nil {
		return "", "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, DefaultHTTPTimeout)
	defer cancel()
	return s.executeCompletionTracked(callCtx, actorUserID, featureTag, cfg, apiKey, systemPrompt, userPrompt, maxTokens)
}

// GetActiveModelSignature returns the effective (provider, model) pair for a task tag
// without requiring an API key or enabled flag (used for cache-key versioning in downstream services).
func (s *Service) GetActiveModelSignature(taskTag string) (string, string) {
	cfg, err := s.loadConfig()
	if err != nil {
		cfg = defaultPersistedConfig()
	}
	if normTask := strings.ToLower(strings.TrimSpace(taskTag)); normTask != "" && len(cfg.TaskRoutes) > 0 {
		if route, ok := cfg.TaskRoutes[normTask]; ok {
			if normRouteProv, pOk := NormalizeSupportedProvider(route.Provider); pOk && normRouteProv != cfg.Provider {
				cfg.Provider = normRouteProv
				cfg.PrimaryModel = providerDefaultModel(normRouteProv)
			}
			if trimmedRouteModel := strings.TrimSpace(route.Model); trimmedRouteModel != "" {
				cfg.PrimaryModel = trimmedRouteModel
			}
		}
	}
	return cfg.Provider, cfg.PrimaryModel
}

func (s *Service) requireReady(allowWhenDisabled bool) (persistedAIConfig, string, error) {
	return s.ResolveConfigForTask("", allowWhenDisabled, "", "")
}

func (s *Service) requireReadyWithOverride(allowWhenDisabled bool, providerOverride, modelOverride string) (persistedAIConfig, string, error) {
	return s.ResolveConfigForTask("", allowWhenDisabled, providerOverride, modelOverride)
}

// ResolveConfigForTask resolves provider, model, and API key using precedence:
// explicit override > task route override > global default.
func (s *Service) ResolveConfigForTask(taskTag string, allowWhenDisabled bool, providerOverride, modelOverride string) (persistedAIConfig, string, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return cfg, "", err
	}
	if !allowWhenDisabled && !cfg.Enabled {
		return cfg, "", fmt.Errorf("%s AI assistant is disabled; enable it in Application Settings first", providerDisplayName(cfg.Provider))
	}

	if normTask := strings.ToLower(strings.TrimSpace(taskTag)); normTask != "" && len(cfg.TaskRoutes) > 0 {
		if route, ok := cfg.TaskRoutes[normTask]; ok {
			if normRouteProv, pOk := NormalizeSupportedProvider(route.Provider); pOk && normRouteProv != cfg.Provider {
				cfg.Provider = normRouteProv
				cfg.PrimaryModel = providerDefaultModel(normRouteProv)
				cfg.FallbackModels = nil
			}
			if trimmedRouteModel := strings.TrimSpace(route.Model); trimmedRouteModel != "" {
				cfg.PrimaryModel = trimmedRouteModel
				cfg.FallbackModels = nil
			}
		}
	}

	if normOverride, ok := NormalizeSupportedProvider(providerOverride); ok {
		if normOverride != cfg.Provider {
			cfg.Provider = normOverride
			cfg.PrimaryModel = providerDefaultModel(normOverride)
			cfg.FallbackModels = nil
		}
	}
	if trimmedModel := strings.TrimSpace(modelOverride); trimmedModel != "" {
		cfg.PrimaryModel = trimmedModel
		cfg.FallbackModels = nil
	}

	apiKey, err := s.resolveAPIKeyForProvider(cfg.Provider)
	if err != nil {
		return cfg, "", err
	}
	if apiKey == "" && cfg.Provider != ProviderLocal {
		return cfg, "", fmt.Errorf("%s API key is not configured; save your API key in Application Settings", providerDisplayName(cfg.Provider))
	}
	return cfg, apiKey, nil
}

// TestConnection verifies the saved active AI provider key and primary/fallback model configuration.
func (s *Service) TestConnection() (models.AIConnectionTestResult, error) {
	sess, err := s.security.RequireAnyPermission(
		security.PermAdminSystemTools,
		security.PermAutomationSystemAgent,
		security.PermBackupSettings,
	)
	if err != nil {
		return models.AIConnectionTestResult{}, err
	}
	cfg, apiKey, err := s.requireReady(true)
	if err != nil {
		return models.AIConnectionTestResult{Success: false, Message: err.Error()}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	start := time.Now()
	reply, modelUsed, callErr := s.executeCompletionTracked(
		ctx,
		sess.UserID,
		"connection_test",
		cfg,
		apiKey,
		"Respond with only the word OK.",
		"Connection health check.",
		512,
	)
	latency := time.Since(start).Milliseconds()
	if callErr != nil {
		if s.audit != nil {
			_ = s.audit.RecordUserActivity(sess.UserID, "AI_CONNECTION_TEST", "ai_provider", cfg.Provider, "FAILED", "WARNING", map[string]any{
				"provider": cfg.Provider,
				"error":    callErr.Error(),
			})
		}
		return models.AIConnectionTestResult{
			Success:   false,
			Message:   callErr.Error(),
			LatencyMs: latency,
		}, nil
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_CONNECTION_TEST", "ai_provider", cfg.Provider, "SUCCESS", "INFO", map[string]any{
			"provider":  cfg.Provider,
			"model":     modelUsed,
			"latencyMs": latency,
		})
	}
	return models.AIConnectionTestResult{
		Success:   true,
		ModelUsed: modelUsed,
		Message:   fmt.Sprintf("Connected (%s)", strings.TrimSpace(reply)),
		LatencyMs: latency,
	}, nil
}

func computeCacheKey(namespace string, parts ...string) string {
	h := sha256.New()
	h.Write([]byte(namespace))
	for _, p := range parts {
		h.Write([]byte{0})
		h.Write([]byte(p))
	}
	return cacheSettingsKeyPrefix + hex.EncodeToString(h.Sum(nil))[:24]
}

func (s *Service) getCachedValue(cacheKey string) (string, bool) {
	val, found, err := s.readAppSetting(cacheKey)
	if err != nil || !found || strings.TrimSpace(val) == "" {
		return "", false
	}
	return val, true
}

func (s *Service) putCachedValue(cacheKey, val string) {
	db, err := s.getDB()
	if err != nil {
		return
	}
	_ = s.writeAppSetting(cacheKey, val)
	// Keep cache bounded so app_settings stays lean.
	_, _ = db.Exec(
		`DELETE FROM app_settings
		 WHERE key LIKE ? AND key NOT IN (
		   SELECT key FROM app_settings WHERE key LIKE ? ORDER BY datetime(updated_at) DESC LIMIT ?
		 )`,
		cacheSettingsKeyPrefix+"%",
		cacheSettingsKeyPrefix+"%",
		maxCachedEntries,
	)
}

// ExplainError generates and persists a plain-English root-cause summary into error_memory.ai_summary.
func (s *Service) ExplainError(errorID string) (models.AIErrorExplanationResult, error) {
	sess, err := s.security.RequireAnyPermission(
		security.PermAdminSystemHealth,
		security.PermAutomationOpsCenter,
		security.PermDataWrite,
	)
	if err != nil {
		return models.AIErrorExplanationResult{}, err
	}
	trimmedID := strings.TrimSpace(errorID)
	if trimmedID == "" {
		return models.AIErrorExplanationResult{}, errors.New("errorId is required")
	}

	db, err := s.getDB()
	if err != nil {
		return models.AIErrorExplanationResult{}, err
	}

	var fingerprint, modName, cmdName, errCode, errMsg, stackTrace, existingSummary string
	err = db.QueryRow(
		`SELECT COALESCE(fingerprint, ''), COALESCE(module_name, ''), COALESCE(command_name, ''),
		        COALESCE(error_code, ''), error_message, COALESCE(stack_trace, ''), COALESCE(ai_summary, '')
		 FROM error_memory WHERE id = ?`,
		trimmedID,
	).Scan(&fingerprint, &modName, &cmdName, &errCode, &errMsg, &stackTrace, &existingSummary)
	if errors.Is(err, sql.ErrNoRows) {
		return models.AIErrorExplanationResult{}, errors.New("error record not found")
	}
	if err != nil {
		return models.AIErrorExplanationResult{}, fmt.Errorf("load error record: %w", err)
	}

	if strings.TrimSpace(existingSummary) != "" {
		return models.AIErrorExplanationResult{
			ErrorID: trimmedID,
			Summary: existingSummary,
			Cached:  true,
		}, nil
	}

	cfg, apiKey, err := s.requireReady(false)
	if err != nil {
		return models.AIErrorExplanationResult{}, err
	}

	stackSnippet := strings.TrimSpace(stackTrace)
	if len(stackSnippet) > 600 {
		stackSnippet = stackSnippet[:600]
	}

	payload := fmt.Sprintf(
		"Module: %s\nCommand: %s\nError Code: %s\nMessage: %s\nStack snippet: %s",
		modName, cmdName, errCode, errMsg, stackSnippet,
	)
	if cfg.RedactSensitiveData {
		payload = RedactSensitiveText(payload)
	}

	cacheKey := computeCacheKey("explain_error", fingerprint, payload)
	if cachedSummary, hit := s.getCachedValue(cacheKey); hit {
		_, _ = db.Exec(`UPDATE error_memory SET ai_summary = ? WHERE id = ?`, cachedSummary, trimmedID)
		return models.AIErrorExplanationResult{
			ErrorID: trimmedID,
			Summary: cachedSummary,
			Cached:  true,
		}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You are a senior diagnostics assistant for Import Manager (Go + Wails + SQLCipher desktop ERP). " +
		"Explain the likely root cause and 2-3 safe operator troubleshooting steps in concise plain text (max 90 words). Do not invent file paths."
	summary, modelUsed, err := s.executeCompletionTracked(ctx, sess.UserID, "explain_error", cfg, apiKey, systemPrompt, payload, 1024)
	if err != nil {
		return models.AIErrorExplanationResult{}, err
	}

	if _, updErr := db.Exec(`UPDATE error_memory SET ai_summary = ? WHERE id = ?`, summary, trimmedID); updErr != nil {
		return models.AIErrorExplanationResult{}, fmt.Errorf("save ai_summary: %w", updErr)
	}
	s.putCachedValue(cacheKey, summary)

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_EXPLAIN_ERROR", "error_memory", trimmedID, "SUCCESS", "INFO", map[string]any{
			"model": modelUsed,
		})
	}

	return models.AIErrorExplanationResult{
		ErrorID:   trimmedID,
		Summary:   summary,
		ModelUsed: modelUsed,
		Cached:    false,
	}, nil
}

type rawExpenseParseResponse struct {
	Lines []models.AIParsedExpenseLine `json:"lines"`
	Notes string                       `json:"notes"`
}

// ParseExpenseLines converts unstructured CHA/forwarder invoice text into structured expense lines
// aligned with active expense_types in the database, ready for human review in ExpensePasteLinesDialog.
func (s *Service) ParseExpenseLines(rawText string) (models.AIParseExpenseLinesResult, error) {
	return s.ParseExpenseDocument(rawText, nil)
}

// ParseExpenseDocument extracts expense lines from unstructured text and/or bill images (PNG/JPEG/WEBP data URLs).
func (s *Service) ParseExpenseDocument(rawText string, imageDataURLs []string) (models.AIParseExpenseLinesResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AIParseExpenseLinesResult{}, err
	}
	cleanImages, err := validateImageDataURLs(imageDataURLs)
	if err != nil {
		return models.AIParseExpenseLinesResult{}, err
	}
	trimmed := strings.TrimSpace(rawText)
	if trimmed == "" && len(cleanImages) == 0 {
		return models.AIParseExpenseLinesResult{}, errors.New("paste text or upload a bill image/PDF")
	}
	if len(trimmed) > MaxPromptCharacters {
		trimmed = trimmed[:MaxPromptCharacters]
	}

	cfg, apiKey, err := s.ResolveConfigForTask(TaskExtraction, false, "", "")
	if err != nil {
		return models.AIParseExpenseLinesResult{}, err
	}

	db, err := s.getDB()
	if err != nil {
		return models.AIParseExpenseLinesResult{}, err
	}

	rows, err := db.Query(`SELECT name FROM expense_types WHERE COALESCE(is_active, 1) = 1 ORDER BY name ASC`)
	if err != nil {
		return models.AIParseExpenseLinesResult{}, fmt.Errorf("load expense types: %w", err)
	}
	defer rows.Close()

	var typeNames []string
	for rows.Next() {
		var name string
		if scanErr := rows.Scan(&name); scanErr == nil && strings.TrimSpace(name) != "" {
			typeNames = append(typeNames, strings.TrimSpace(name))
		}
	}

	sanitizedText := trimmed
	if cfg.RedactSensitiveData && sanitizedText != "" {
		sanitizedText = RedactSensitiveText(trimmed)
	}

	typesCatalog := strings.Join(typeNames, ", ")
	cacheParts := []string{typesCatalog, sanitizedText}
	for _, img := range cleanImages {
		sum := sha256.Sum256([]byte(img))
		cacheParts = append(cacheParts, hex.EncodeToString(sum[:]))
	}
	cacheKey := computeCacheKey("parse_expenses", cacheParts...)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.AIParseExpenseLinesResult
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil && len(cachedRes.Lines) > 0 {
			cachedRes.Cached = true
			return cachedRes, nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You extract import logistics/CHA expense line items into strict JSON. " +
		"Return ONLY valid JSON with schema: {\"lines\":[{\"expenseType\":string,\"basicAmount\":number,\"cgstPct\":number,\"sgstPct\":number,\"igstPct\":number,\"tdsPct\":number,\"remarks\":string}],\"notes\":string}. " +
		"Match expenseType to the closest name from the allowed catalog when possible. Use 0 for unknown tax percentages. Never invent amounts not present in the input." +
		UntrustedDataGuardrailInstruction()

	userPrompt := fmt.Sprintf("Allowed expense types: [%s]\n\nUnstructured text:\n%s", typesCatalog, WrapUntrustedData("UNTRUSTED_EXPENSE_DOC", sanitizedText, 0))
	if sanitizedText == "" {
		userPrompt = fmt.Sprintf("Allowed expense types: [%s]\n\nExtract all logistics/CHA charge line items from the attached bill image(s).", typesCatalog)
	}

	completion, modelUsed, err := s.executeMultimodalCompletionTracked(ctx, sess.UserID, "parse_expense", cfg, apiKey, systemPrompt, userPrompt, cleanImages, 2048)
	if err != nil {
		return models.AIParseExpenseLinesResult{}, err
	}

	jsonBody := extractJSONPayload(completion)
	var parsed rawExpenseParseResponse
	if err := json.Unmarshal([]byte(jsonBody), &parsed); err != nil {
		return models.AIParseExpenseLinesResult{}, fmt.Errorf("AI returned invalid JSON structure: %w", err)
	}
	if len(parsed.Lines) == 0 {
		return models.AIParseExpenseLinesResult{}, errors.New("no expense lines could be identified from the pasted text")
	}

	formattedLines := make([]string, 0, len(parsed.Lines))
	cleanLines := make([]models.AIParsedExpenseLine, 0, len(parsed.Lines))
	for _, line := range parsed.Lines {
		et := strings.TrimSpace(line.ExpenseType)
		if et == "" || line.BasicAmount <= 0 {
			continue
		}
		line.ExpenseType = et
		line.Remarks = strings.ReplaceAll(strings.TrimSpace(line.Remarks), "\t", " ")
		cleanLines = append(cleanLines, line)
		formattedLines = append(formattedLines, fmt.Sprintf(
			"%s\t%.2f\t%.2f\t%.2f\t%.2f\t%.2f\t%s",
			line.ExpenseType,
			line.BasicAmount,
			line.CgstPct,
			line.SgstPct,
			line.IgstPct,
			line.TdsPct,
			line.Remarks,
		))
	}
	if len(cleanLines) == 0 {
		return models.AIParseExpenseLinesResult{}, errors.New("parsed lines had zero or invalid amounts")
	}

	res := models.AIParseExpenseLinesResult{
		Lines:              cleanLines,
		FormattedPasteText: strings.Join(formattedLines, "\n"),
		ModelUsed:          modelUsed,
		Cached:             false,
		Notes:              strings.TrimSpace(parsed.Notes),
	}
	if rawCache, mErr := json.Marshal(res); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_PARSE_EXPENSE_LINES", "expense_draft", "", "SUCCESS", "INFO", map[string]any{
			"model":     modelUsed,
			"lineCount": len(cleanLines),
		})
	}

	return res, nil
}

type rawDraftResponse struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// DraftCommunication generates an editable follow-up draft for suppliers or clearing agents.
func (s *Service) DraftCommunication(in models.AIDraftCommunicationInput) (models.AIDraftCommunicationResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AIDraftCommunicationResult{}, err
	}
	ctxText := strings.TrimSpace(in.ContextSummary)
	if ctxText == "" {
		return models.AIDraftCommunicationResult{}, errors.New("contextSummary is required")
	}
	if len(ctxText) > 4000 {
		ctxText = ctxText[:4000]
	}

	cfg, apiKey, err := s.requireReady(false)
	if err != nil {
		return models.AIDraftCommunicationResult{}, err
	}

	if cfg.RedactSensitiveData {
		ctxText = RedactSensitiveText(ctxText)
	}

	channel := strings.ToLower(strings.TrimSpace(in.Channel))
	if channel != "whatsapp" {
		channel = "email"
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You draft concise, polite business messages for an import logistics team. " +
		"Return ONLY valid JSON: {\"subject\":string,\"body\":string}. Keep subject empty for whatsapp."
	userPrompt := fmt.Sprintf(
		"Channel: %s\nPurpose: %s\nRecipient: %s\nReference: %s\nDetails: %s",
		channel, strings.TrimSpace(in.Purpose), strings.TrimSpace(in.RecipientName), strings.TrimSpace(in.ReferenceNo), ctxText,
	)

	completion, modelUsed, err := s.executeCompletionTracked(ctx, sess.UserID, "draft_comm", cfg, apiKey, systemPrompt, userPrompt, 1024)
	if err != nil {
		return models.AIDraftCommunicationResult{}, err
	}

	var parsed rawDraftResponse
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.AIDraftCommunicationResult{
			Subject:   strings.TrimSpace(in.ReferenceNo),
			Body:      strings.TrimSpace(completion),
			ModelUsed: modelUsed,
		}, nil
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_DRAFT_COMMUNICATION", "communication", strings.TrimSpace(in.ReferenceNo), "SUCCESS", "INFO", map[string]any{
			"model":   modelUsed,
			"channel": channel,
		})
	}

	return models.AIDraftCommunicationResult{
		Subject:   strings.TrimSpace(parsed.Subject),
		Body:      strings.TrimSpace(parsed.Body),
		ModelUsed: modelUsed,
	}, nil
}

type rawCsvMapResponse struct {
	TargetToSource map[string]string `json:"targetToSource"`
	Notes          string            `json:"notes"`
}

// MapCsvHeaders aligns uploaded CSV column headers (using only header + 2 sample rows) to expected template headers.
func (s *Service) MapCsvHeaders(templateHeaders []string, sampleCsv string) (models.AICsvHeaderMapResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AICsvHeaderMapResult{}, err
	}
	cleanTargets := make([]string, 0, len(templateHeaders))
	for _, h := range templateHeaders {
		if trimmed := strings.TrimSpace(h); trimmed != "" {
			cleanTargets = append(cleanTargets, trimmed)
		}
	}
	if len(cleanTargets) == 0 {
		return models.AICsvHeaderMapResult{}, errors.New("templateHeaders are required")
	}
	trimmedSample := strings.TrimSpace(sampleCsv)
	if trimmedSample == "" {
		return models.AICsvHeaderMapResult{}, errors.New("sampleCsv is required")
	}
	// Limit payload strictly to the first 3 lines (header + max 2 sample rows).
	lines := strings.Split(strings.ReplaceAll(trimmedSample, "\r\n", "\n"), "\n")
	if len(lines) > 3 {
		lines = lines[:3]
	}
	limitedSample := strings.Join(lines, "\n")
	if len(limitedSample) > 4000 {
		limitedSample = limitedSample[:4000]
	}

	cfg, apiKey, err := s.ResolveConfigForTask(TaskClassification, false, "", "")
	if err != nil {
		return models.AICsvHeaderMapResult{}, err
	}
	if cfg.RedactSensitiveData {
		limitedSample = RedactSensitiveText(limitedSample)
	}

	targetsJoined := strings.Join(cleanTargets, ", ")
	cacheKey := computeCacheKey("map_csv_headers", targetsJoined, limitedSample)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.AICsvHeaderMapResult
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil && len(cachedRes.TargetToSource) > 0 {
			cachedRes.Cached = true
			return cachedRes, nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You map uploaded CSV columns to an ERP template schema. " +
		"Return ONLY valid JSON: {\"targetToSource\":{templateHeader: exactUploadedHeaderOrEmpty},\"notes\":string}. " +
		"Every key in targetToSource must be an exact template header; values must be exact column names from the uploaded CSV header row or empty string \"\" if absent." +
		UntrustedDataGuardrailInstruction()
	userPrompt := fmt.Sprintf("Target template headers: [%s]\n\nUploaded CSV sample:\n%s", targetsJoined, WrapUntrustedData("UNTRUSTED_CSV_SAMPLE", limitedSample, 0))

	completion, modelUsed, err := s.executeCompletionTracked(ctx, sess.UserID, "map_csv", cfg, apiKey, systemPrompt, userPrompt, 1024)
	if err != nil {
		return models.AICsvHeaderMapResult{}, err
	}

	var parsed rawCsvMapResponse
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.AICsvHeaderMapResult{}, fmt.Errorf("AI returned invalid CSV mapping JSON: %w", err)
	}

	allowedTargets := make(map[string]bool, len(cleanTargets))
	for _, t := range cleanTargets {
		allowedTargets[t] = true
	}
	cleanMap := make(map[string]string, len(cleanTargets))
	for k, v := range parsed.TargetToSource {
		tk := strings.TrimSpace(k)
		tv := strings.TrimSpace(v)
		if allowedTargets[tk] && tv != "" {
			cleanMap[tk] = tv
		}
	}
	if len(cleanMap) == 0 {
		return models.AICsvHeaderMapResult{}, errors.New("no matching CSV columns could be mapped")
	}

	res := models.AICsvHeaderMapResult{
		TargetToSource: cleanMap,
		ModelUsed:      modelUsed,
		Cached:         false,
		Notes:          strings.TrimSpace(parsed.Notes),
	}
	if rawCache, mErr := json.Marshal(res); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_MAP_CSV_HEADERS", "csv_import", "", "SUCCESS", "INFO", map[string]any{
			"model":       modelUsed,
			"mappedCount": len(cleanMap),
		})
	}
	return res, nil
}

type rawInvoiceExtractResponse struct {
	SupplierName  string                          `json:"supplierName"`
	InvoiceNumber string                          `json:"invoiceNumber"`
	InvoiceDate   string                          `json:"invoiceDate"`
	Currency      string                          `json:"currency"`
	Incoterm      string                          `json:"incoterm"`
	TotalValue    float64                         `json:"totalValue"`
	BlAwbNumber   string                          `json:"blAwbNumber"`
	Lines         []models.AIExtractedInvoiceLine `json:"lines"`
	Notes         string                          `json:"notes"`
}

// ExtractCommercialInvoice extracts invoice header fields and SKU line items from invoice text and/or images.
func (s *Service) ExtractCommercialInvoice(rawText string, imageDataURLs []string) (models.AIExtractedInvoiceResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AIExtractedInvoiceResult{}, err
	}
	cleanImages, err := validateImageDataURLs(imageDataURLs)
	if err != nil {
		return models.AIExtractedInvoiceResult{}, err
	}
	trimmed := strings.TrimSpace(rawText)
	if trimmed == "" && len(cleanImages) == 0 {
		return models.AIExtractedInvoiceResult{}, errors.New("paste invoice text or upload an invoice PDF/image")
	}
	if len(trimmed) > MaxPromptCharacters {
		trimmed = trimmed[:MaxPromptCharacters]
	}

	cfg, apiKey, err := s.ResolveConfigForTask(TaskExtraction, false, "", "")
	if err != nil {
		return models.AIExtractedInvoiceResult{}, err
	}

	sanitizedText := trimmed
	if cfg.RedactSensitiveData && sanitizedText != "" {
		sanitizedText = RedactSensitiveText(trimmed)
	}

	det := parseDeterministicSpreadsheets([]string{trimmed})

	cacheParts := []string{sanitizedText}
	for _, img := range cleanImages {
		sum := sha256.Sum256([]byte(img))
		cacheParts = append(cacheParts, hex.EncodeToString(sum[:]))
	}
	cacheKey := computeCacheKey("extract_commercial_invoice_v2", cacheParts...)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.AIExtractedInvoiceResult
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil {
			cachedRes.Cached = true
			return cachedRes, nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You extract import commercial invoice header and line items into strict JSON. " +
		"Return ONLY valid JSON: {\"supplierName\":string,\"invoiceNumber\":string,\"invoiceDate\":\"YYYY-MM-DD\",\"currency\":string,\"incoterm\":string,\"totalValue\":number,\"blAwbNumber\":string,\"lines\":[{\"partNumber\":string,\"description\":string,\"hsnCode\":string,\"unit\":string,\"quantity\":number,\"unitPrice\":number}],\"notes\":string}. " +
		"Use 3-letter ISO currency code (e.g. USD, EUR, INR) from the price/amount column headers or currency field, never from shipper country. When a Markdown table or [Workbook Summary] is provided, extract EVERY line item with exact partNumber, unit, quantity, unitPrice, and totalValue. Never invent values not present in the source." +
		UntrustedDataGuardrailInstruction()
	userPrompt := "Extract commercial invoice header and line items from the provided document."
	if sanitizedText != "" {
		userPrompt = fmt.Sprintf("Commercial invoice text:\n%s", WrapUntrustedData("UNTRUSTED_INVOICE_DOC", sanitizedText, 0))
	}

	completion, modelUsed, err := s.executeMultimodalCompletionTracked(ctx, sess.UserID, "extract_invoice", cfg, apiKey, systemPrompt, userPrompt, cleanImages, 4096)
	if err != nil {
		return models.AIExtractedInvoiceResult{}, err
	}

	var parsed rawInvoiceExtractResponse
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.AIExtractedInvoiceResult{}, fmt.Errorf("AI returned invalid invoice JSON: %w", err)
	}

	cleanLines := make([]models.AIExtractedInvoiceLine, 0, len(parsed.Lines))
	pasteLines := make([]string, 0, len(parsed.Lines))
	for _, ln := range parsed.Lines {
		ln.PartNumber = strings.ReplaceAll(strings.TrimSpace(ln.PartNumber), "\t", " ")
		ln.Description = strings.ReplaceAll(strings.TrimSpace(ln.Description), "\t", " ")
		ln.HsnCode = strings.TrimSpace(ln.HsnCode)
		ln.Unit = strings.TrimSpace(ln.Unit)
		if ln.Unit == "" {
			ln.Unit = "NOS"
		}
		if ln.PartNumber == "" && ln.Description == "" {
			continue
		}
		cleanLines = append(cleanLines, ln)
		if ln.PartNumber != "" && ln.Quantity > 0 {
			pasteLines = append(pasteLines, fmt.Sprintf(
				"%s\t%s\t%s\t%.4g\t%.4f",
				ln.PartNumber,
				ln.Description,
				ln.Unit,
				ln.Quantity,
				ln.UnitPrice,
			))
		}
	}

	res := models.AIExtractedInvoiceResult{
		SupplierName:       strings.TrimSpace(parsed.SupplierName),
		InvoiceNumber:      strings.TrimSpace(parsed.InvoiceNumber),
		InvoiceDate:        strings.TrimSpace(parsed.InvoiceDate),
		Currency:           strings.ToUpper(strings.TrimSpace(parsed.Currency)),
		Incoterm:           strings.ToUpper(strings.TrimSpace(parsed.Incoterm)),
		TotalValue:         parsed.TotalValue,
		BlAwbNumber:        strings.TrimSpace(parsed.BlAwbNumber),
		Lines:              cleanLines,
		FormattedPasteText: strings.Join(pasteLines, "\n"),
		ModelUsed:          modelUsed,
		Cached:             false,
		Notes:              strings.TrimSpace(parsed.Notes),
	}
	reconcileCommercialInvoiceWithSpreadsheet(&res, det)

	if rawCache, mErr := json.Marshal(res); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_EXTRACT_INVOICE", "commercial_invoice", res.InvoiceNumber, "SUCCESS", "INFO", map[string]any{
			"model":     modelUsed,
			"lineCount": len(cleanLines),
			"images":    len(cleanImages),
		})
	}
	return res, nil
}

type rawSuggestHSNResponse struct {
	Candidates        []models.AIHSNCandidate `json:"candidates"`
	SuggestedCategory string                  `json:"suggestedCategory"`
	SuggestedEndUse   string                  `json:"suggestedEndUse"`
	Notes             string                  `json:"notes"`
}

// SuggestHSN recommends candidate 8-digit Indian Customs Tariff (HSN/CTH) codes and category/end-use hints
// from an item description for manual verification against the CBIC tariff.
func (s *Service) SuggestHSN(
	itemDescription string,
	technicalWriteUp string,
	countryOfOrigin string,
	existingCategories []string,
) (models.AISuggestHSNResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AISuggestHSNResult{}, err
	}
	desc := strings.TrimSpace(itemDescription)
	tech := strings.TrimSpace(technicalWriteUp)
	if desc == "" && tech == "" {
		return models.AISuggestHSNResult{}, errors.New("itemDescription or technicalWriteUp is required")
	}

	cfg, apiKey, err := s.ResolveConfigForTask(TaskClassification, false, "", "")
	if err != nil {
		return models.AISuggestHSNResult{}, err
	}

	if cfg.RedactSensitiveData {
		desc = RedactSensitiveText(desc)
		tech = RedactSensitiveText(tech)
	}
	if len(tech) > 2000 {
		tech = tech[:2000]
	}

	cleanCats := make([]string, 0, len(existingCategories))
	for _, c := range existingCategories {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			cleanCats = append(cleanCats, trimmed)
		}
	}
	catsCatalog := strings.Join(cleanCats, ", ")
	country := strings.TrimSpace(countryOfOrigin)

	cacheKey := computeCacheKey("suggest_hsn", desc, tech, country, catsCatalog)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.AISuggestHSNResult
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil && len(cachedRes.Candidates) > 0 {
			cachedRes.Cached = true
			return cachedRes, nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You are an Indian Customs Tariff (HSN/CTH) classification assistant. " +
		"Return ONLY valid JSON: {\"candidates\":[{\"hsnCode\":string,\"description\":string,\"rationale\":string}],\"suggestedCategory\":string,\"suggestedEndUse\":string,\"notes\":string}. " +
		"Provide 2-3 likely 8-digit (or 4-8 digit) Indian HSN codes ordered best-first. Pick suggestedCategory from allowed categories when possible. Keep descriptions and rationale concise."
	userPrompt := fmt.Sprintf(
		"Item description: %s\nTechnical write-up: %s\nCountry of origin: %s\nAllowed categories: [%s]",
		desc, tech, country, catsCatalog,
	)

	completion, modelUsed, err := s.executeCompletionTracked(ctx, sess.UserID, "suggest_hsn", cfg, apiKey, systemPrompt, userPrompt, 1024)
	if err != nil {
		return models.AISuggestHSNResult{}, err
	}

	var parsed rawSuggestHSNResponse
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.AISuggestHSNResult{}, fmt.Errorf("AI returned invalid HSN suggestion JSON: %w", err)
	}

	cleanCandidates := make([]models.AIHSNCandidate, 0, len(parsed.Candidates))
	for _, c := range parsed.Candidates {
		c.HsnCode = strings.TrimSpace(c.HsnCode)
		c.Description = strings.TrimSpace(c.Description)
		c.Rationale = strings.TrimSpace(c.Rationale)
		if c.HsnCode == "" {
			continue
		}
		cleanCandidates = append(cleanCandidates, c)
	}
	if len(cleanCandidates) == 0 {
		return models.AISuggestHSNResult{}, errors.New("AI did not return any HSN code candidates")
	}

	notes := strings.TrimSpace(parsed.Notes)
	if notes == "" {
		notes = "Verify the selected HSN code against the official CBIC Customs Tariff before BOE filing."
	}

	res := models.AISuggestHSNResult{
		Candidates:        cleanCandidates,
		SuggestedCategory: strings.TrimSpace(parsed.SuggestedCategory),
		SuggestedEndUse:   strings.TrimSpace(parsed.SuggestedEndUse),
		ModelUsed:         modelUsed,
		Cached:            false,
		Notes:             notes,
	}
	if rawCache, mErr := json.Marshal(res); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_SUGGEST_HSN", "item_master", "", "SUCCESS", "INFO", map[string]any{
			"model":          modelUsed,
			"candidateCount": len(cleanCandidates),
		})
	}
	return res, nil
}

type rawInsightBriefResponse struct {
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
	Bullets     []string `json:"bullets"`
	FocusAction string   `json:"focusAction"`
}

func (s *Service) generateInsightBrief(
	auditAction string,
	entityType string,
	cacheNamespace string,
	systemPrompt string,
	payload string,
	includeDateInCache bool,
) (models.AIInsightBriefResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataRead, security.PermDataWrite)
	if err != nil {
		return models.AIInsightBriefResult{}, err
	}
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return models.AIInsightBriefResult{}, errors.New("metrics payload is required")
	}
	if len(trimmed) > MaxPromptCharacters {
		trimmed = trimmed[:MaxPromptCharacters]
	}

	cfg, apiKey, err := s.requireReady(false)
	if err != nil {
		return models.AIInsightBriefResult{}, err
	}
	if cfg.RedactSensitiveData {
		trimmed = RedactSensitiveText(trimmed)
	}

	cacheParts := []string{trimmed}
	if includeDateInCache {
		cacheParts = append(cacheParts, s.nowFn().Format("2006-01-02"))
	}
	cacheKey := computeCacheKey(cacheNamespace, cacheParts...)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.AIInsightBriefResult
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil && strings.TrimSpace(cachedRes.Summary) != "" {
			cachedRes.Cached = true
			return cachedRes, nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	completion, modelUsed, err := s.executeCompletionTracked(ctx, sess.UserID, "insight_brief", cfg, apiKey, systemPrompt, trimmed, 2048)
	if err != nil {
		return models.AIInsightBriefResult{}, err
	}

	var parsed rawInsightBriefResponse
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.AIInsightBriefResult{}, fmt.Errorf("AI returned invalid insight JSON: %w", err)
	}

	cleanBullets := make([]string, 0, len(parsed.Bullets))
	for _, b := range parsed.Bullets {
		if bt := strings.TrimSpace(b); bt != "" {
			cleanBullets = append(cleanBullets, bt)
		}
	}
	summary := strings.TrimSpace(parsed.Summary)
	if summary == "" && len(cleanBullets) == 0 {
		return models.AIInsightBriefResult{}, errors.New("AI returned an empty briefing")
	}

	res := models.AIInsightBriefResult{
		Title:       strings.TrimSpace(parsed.Title),
		Summary:     summary,
		Bullets:     cleanBullets,
		FocusAction: strings.TrimSpace(parsed.FocusAction),
		ModelUsed:   modelUsed,
		Cached:      false,
	}
	if rawCache, mErr := json.Marshal(res); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, auditAction, entityType, "", "SUCCESS", "INFO", map[string]any{
			"model": modelUsed,
		})
	}
	return res, nil
}

// GenerateExecutiveBriefing summarizes pre-computed dashboard KPIs and alerts into an executive digest.
func (s *Service) GenerateExecutiveBriefing(metricsJSON string) (models.AIInsightBriefResult, error) {
	systemPrompt := "You are an operations analyst for Import Manager ERP. " +
		"Summarize the provided pre-computed import KPIs and alerts into strict JSON: " +
		"{\"title\":string,\"summary\":string,\"bullets\":[string],\"focusAction\":string}. " +
		"Include 3-5 concise bullets citing exact figures from the input only. Never invent numbers. " +
		"Return a single valid RFC 8259 JSON object only, with no markdown code fences and no raw newlines inside string values."
	return s.generateInsightBrief(
		"AI_DASHBOARD_BRIEFING",
		"dashboard",
		"dashboard_briefing",
		systemPrompt,
		metricsJSON,
		true,
	)
}

// ExplainPartCostVariance explains landed-cost drivers and period variance from pre-computed part analysis metrics.
func (s *Service) ExplainPartCostVariance(partSummaryJSON string) (models.AIInsightBriefResult, error) {
	systemPrompt := "You are a landed-cost & customs duty analyst for Import Manager ERP. " +
		"Analyze the provided pre-computed part import history and landed-cost breakdown into strict JSON: " +
		"{\"title\":string,\"summary\":string,\"bullets\":[string],\"focusAction\":string}. " +
		"Explain the main cost drivers (material value, BCD/SWS/IGST/interest, logistics expenses, unit cost range across shipments) using only provided numbers."
	return s.generateInsightBrief(
		"AI_PART_VARIANCE_EXPLAIN",
		"part_period_analysis",
		"part_variance_brief",
		systemPrompt,
		partSummaryJSON,
		false,
	)
}

// AnalyzeCepaOpportunities summarizes CEPA/FTA compliance issues and missed preferential savings for review.
func (s *Service) AnalyzeCepaOpportunities(cepaSummaryJSON string) (models.AIInsightBriefResult, error) {
	systemPrompt := "You are an Indian Customs FTA/CEPA savings advisor for Import Manager ERP. " +
		"Analyze the provided CEPA KPIs, COO compliance alerts, and missed opportunities into strict JSON: " +
		"{\"title\":string,\"summary\":string,\"bullets\":[string],\"focusAction\":string}. " +
		"Highlight missing Certificate of Origin (COO) risks and highest-value missed preferential-origin opportunities using only provided data."
	return s.generateInsightBrief(
		"AI_CEPA_REVIEW",
		"cepa_savings",
		"cepa_review_brief",
		systemPrompt,
		cepaSummaryJSON,
		false,
	)
}

type rawBOEExtractResponse struct {
	BeNumber             string  `json:"beNumber"`
	BeDate               string  `json:"beDate"`
	Location             string  `json:"location"`
	OocDate              string  `json:"oocDate"`
	TotalAssessableValue float64 `json:"totalAssessableValue"`
	TotalDuty            float64 `json:"totalDuty"`
	DutyPaid             float64 `json:"dutyPaid"`
	PaymentDate          string  `json:"paymentDate"`
	ChallanNumber        string  `json:"challanNumber"`
	RefId                string  `json:"refId"`
	TransactionId        string  `json:"transactionId"`
	Notes                string  `json:"notes"`
}

// ExtractBOE extracts Bill of Entry (First/Final Copy) and ICEGATE challan fields from text/images/PDFs.
func (s *Service) ExtractBOE(rawText string, imageDataURLs []string) (models.AIExtractedBOEResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AIExtractedBOEResult{}, err
	}
	cleanImages, err := validateImageDataURLs(imageDataURLs)
	if err != nil {
		return models.AIExtractedBOEResult{}, err
	}
	trimmed := strings.TrimSpace(rawText)
	if trimmed == "" && len(cleanImages) == 0 {
		return models.AIExtractedBOEResult{}, errors.New("paste BOE text or upload a BOE PDF/image")
	}
	if len(trimmed) > MaxPromptCharacters {
		trimmed = trimmed[:MaxPromptCharacters]
	}

	cfg, apiKey, err := s.ResolveConfigForTask(TaskExtraction, false, "", "")
	if err != nil {
		return models.AIExtractedBOEResult{}, err
	}

	sanitizedText := trimmed
	if cfg.RedactSensitiveData && sanitizedText != "" {
		sanitizedText = RedactSensitiveText(trimmed)
	}

	cacheParts := []string{sanitizedText}
	for _, img := range cleanImages {
		sum := sha256.Sum256([]byte(img))
		cacheParts = append(cacheParts, hex.EncodeToString(sum[:]))
	}
	cacheKey := computeCacheKey("extract_boe", cacheParts...)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.AIExtractedBOEResult
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil && (cachedRes.BeNumber != "" || cachedRes.ChallanNumber != "") {
			cachedRes.Cached = true
			return cachedRes, nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You extract Indian Customs Bill of Entry (BOE) and ICEGATE duty challan metadata into strict JSON. " +
		"Return ONLY valid JSON: {\"beNumber\":string,\"beDate\":\"YYYY-MM-DD\",\"location\":string,\"oocDate\":\"YYYY-MM-DD\",\"totalAssessableValue\":number,\"totalDuty\":number,\"dutyPaid\":number,\"paymentDate\":\"YYYY-MM-DD\",\"challanNumber\":string,\"refId\":string,\"transactionId\":string,\"notes\":string}. " +
		"Use Indian port codes for location when present (e.g. INMAA4, INNSA1). Use empty string or 0 for fields not present. Never invent values." +
		UntrustedDataGuardrailInstruction()
	userPrompt := "Extract Bill of Entry and/or duty challan fields from the attached BOE document."
	if sanitizedText != "" {
		userPrompt = fmt.Sprintf("Bill of Entry / Challan text:\n%s", WrapUntrustedData("UNTRUSTED_BOE_DOC", sanitizedText, 0))
	}

	completion, modelUsed, err := s.executeMultimodalCompletionTracked(ctx, sess.UserID, "extract_boe", cfg, apiKey, systemPrompt, userPrompt, cleanImages, 1024)
	if err != nil {
		return models.AIExtractedBOEResult{}, err
	}

	var parsed rawBOEExtractResponse
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.AIExtractedBOEResult{}, fmt.Errorf("AI returned invalid BOE JSON: %w", err)
	}

	res := models.AIExtractedBOEResult{
		BeNumber:             strings.TrimSpace(parsed.BeNumber),
		BeDate:               strings.TrimSpace(parsed.BeDate),
		Location:             strings.ToUpper(strings.TrimSpace(parsed.Location)),
		OocDate:              strings.TrimSpace(parsed.OocDate),
		TotalAssessableValue: parsed.TotalAssessableValue,
		TotalDuty:            parsed.TotalDuty,
		DutyPaid:             parsed.DutyPaid,
		PaymentDate:          strings.TrimSpace(parsed.PaymentDate),
		ChallanNumber:        strings.TrimSpace(parsed.ChallanNumber),
		RefId:                strings.TrimSpace(parsed.RefId),
		TransactionId:        strings.TrimSpace(parsed.TransactionId),
		ModelUsed:            modelUsed,
		Cached:               false,
		Notes:                strings.TrimSpace(parsed.Notes),
	}
	if rawCache, mErr := json.Marshal(res); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_EXTRACT_BOE", "boe_details", res.BeNumber, "SUCCESS", "INFO", map[string]any{
			"model":  modelUsed,
			"images": len(cleanImages),
		})
	}
	return res, nil
}

// ExtractBOECalculation extracts full Bill of Entry valuation, multi-invoice sections, and Part III item duty rates
// from scanned BOE PDFs or images as an AI fallback for the BOE Duty Calculation Engine.
func (s *Service) ExtractBOECalculation(rawText string, imageDataURLs []string) (models.ParsedBOEDocument, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.ParsedBOEDocument{}, err
	}
	cleanImages, err := validateImageDataURLs(imageDataURLs)
	if err != nil {
		return models.ParsedBOEDocument{}, err
	}
	trimmed := strings.TrimSpace(rawText)
	if trimmed == "" && len(cleanImages) == 0 {
		return models.ParsedBOEDocument{}, errors.New("paste BOE text or upload a BOE PDF/image")
	}
	if len(trimmed) > MaxPromptCharacters {
		trimmed = trimmed[:MaxPromptCharacters]
	}

	cfg, apiKey, err := s.ResolveConfigForTask(TaskExtraction, false, "", "")
	if err != nil {
		return models.ParsedBOEDocument{}, err
	}

	sanitizedText := trimmed
	if cfg.RedactSensitiveData && sanitizedText != "" {
		sanitizedText = RedactSensitiveText(trimmed)
	}

	cacheParts := []string{sanitizedText}
	for _, img := range cleanImages {
		sum := sha256.Sum256([]byte(img))
		cacheParts = append(cacheParts, hex.EncodeToString(sum[:]))
	}
	cacheKey := computeCacheKey("extract_boe_calc", cacheParts...)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.ParsedBOEDocument
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil && (cachedRes.BeNumber != "" || len(cachedRes.Invoices) > 0) {
			return cachedRes, nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You extract Indian Customs ICEGATE Bill of Entry (BOE) valuation & item duties into strict JSON. " +
		"Return ONLY valid JSON matching: {\"beNumber\":string,\"beDate\":\"YYYY-MM-DD\",\"location\":string,\"beType\":string,\"beStatus\":string,\"shipmentMode\":string,\"oocDate\":\"YYYY-MM-DD\"," +
		"\"totalAssessableValue\":number,\"totalDuty\":number,\"interestInr\":number,\"penaltyInr\":number,\"fineInr\":number,\"totalAmountInr\":number,\"challanNumber\":string,\"paymentDate\":\"YYYY-MM-DD\",\"dutyPaid\":number," +
		"\"exchangeRates\":{\"USD\":number},\"invoices\":[{\"invoiceSrNo\":number,\"invoiceNumber\":string,\"invoiceDate\":\"YYYY-MM-DD\",\"currency\":string,\"incoterm\":string," +
		"\"invoiceValue\":number,\"exchangeRate\":number,\"freightCostInr\":number,\"miscChargesInr\":number,\"insuranceRate\":number,\"actualInsuranceInr\":number,\"assessableValueInr\":number," +
		"\"tradeAgreement\":string,\"certificateOfOriginNo\":string,\"certificateOfOriginDate\":\"YYYY-MM-DD\"," +
		"\"items\":[{\"invoiceSrNo\":number,\"itemSrNo\":number,\"cth\":string,\"description\":string,\"partNumber\":string,\"quantity\":number,\"unit\":string,\"unitPrice\":number," +
		"\"assessableValueInr\":number,\"bcdRate\":number,\"swsRate\":number,\"igstRate\":number,\"bcdAmountInr\":number,\"swsAmountInr\":number,\"igstAmountInr\":number,\"totalDutyInr\":number," +
		"\"notificationNo\":string,\"notificationSrNo\":string,\"calculationMethod\":\"Standard\"|\"CEPA\"|\"Rodtep\"}]}]," +
		"\"rodtepDebits\":[{\"invoiceSrNo\":number,\"itemSrNo\":number,\"licSrNo\":number,\"licNo\":string,\"licDate\":\"YYYY-MM-DD\",\"schemeCode\":string,\"portCode\":string," +
		"\"debitValueInr\":number,\"quantity\":number,\"unit\":string,\"debitDutyInr\":number}]}. " +
		"Always normalize exchangeRate to INR per 1 unit (e.g., '100 KRW=7.25INR' => 0.0725). Use \"CEPA\" when preferential FTA notification (e.g. 152/2009, 069/2011) or Duty Fg > 0 is shown. When challan payment is present and 19.TOT. AMOUNT includes interest, set dutyPaid to 19.TOT. AMOUNT. " +
		"Copy every row of the F. LICENCE DETAILS table (columns 1.INVSNO 2.ITMSNO 3.LIC SLNO 4.LIC NO 5.LIC DATE 6.CODE 7.PORT 8.DEBIT VALUE 9.QTY 10.UQC 11.DEBIT DUTY) into rodtepDebits exactly, keeping 2-decimal DEBIT DUTY values and the full LIC NO; " +
		"one scrip (LIC NO) may appear on several items and one item may have several scrips. Set calculationMethod \"Rodtep\" for items with CODE RD debits unless the item is CEPA." +
		UntrustedDataGuardrailInstruction()

	userPrompt := "Extract complete BOE header, challan, per-invoice valuation (freight, misc charges, insurance, exchange rate), Part III item duties, and F. LICENCE DETAILS RoDTEP scrip debits from this Bill of Entry."
	if sanitizedText != "" {
		userPrompt = fmt.Sprintf("Bill of Entry text:\n%s", WrapUntrustedData("UNTRUSTED_BOE_DOC", sanitizedText, 0))
	}

	// 8192 tokens: F. LICENCE DETAILS can add dozens of scrip-debit rows to the JSON.
	completion, modelUsed, err := s.executeMultimodalCompletionTracked(ctx, sess.UserID, "extract_boe_calc", cfg, apiKey, systemPrompt, userPrompt, cleanImages, 8192)
	if err != nil {
		return models.ParsedBOEDocument{}, err
	}

	var parsed models.ParsedBOEDocument
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.ParsedBOEDocument{}, fmt.Errorf("AI returned invalid BOE calculation JSON: %w", err)
	}
	parsed.BeNumber = strings.TrimSpace(parsed.BeNumber)
	parsed.Location = strings.ToUpper(strings.TrimSpace(parsed.Location))
	parsed.ChallanNumber = strings.TrimSpace(parsed.ChallanNumber)
	if parsed.DutyPaid > 0 && parsed.TotalAmountINR > parsed.DutyPaid {
		parsed.DutyPaid = parsed.TotalAmountINR
	}
	parsed.Source = "ai_fallback"
	parsed.ModelUsed = modelUsed
	if parsed.ExchangeRates == nil {
		parsed.ExchangeRates = make(map[string]float64)
	}
	for i := range parsed.Invoices {
		parsed.Invoices[i].Currency = strings.ToUpper(strings.TrimSpace(parsed.Invoices[i].Currency))
		parsed.Invoices[i].Incoterm = strings.ToUpper(strings.TrimSpace(parsed.Invoices[i].Incoterm))
		if parsed.Invoices[i].InvoiceSrNo <= 0 {
			parsed.Invoices[i].InvoiceSrNo = i + 1
		}
		for j := range parsed.Invoices[i].Items {
			if parsed.Invoices[i].Items[j].CalculationMethod == "" {
				parsed.Invoices[i].Items[j].CalculationMethod = "Standard"
			}
		}
	}
	cleanDebits := parsed.RoDTEPDebits[:0]
	redactedDebits := 0
	for _, d := range parsed.RoDTEPDebits {
		d.LicNo = strings.ToUpper(strings.TrimSpace(d.LicNo))
		d.SchemeCode = strings.ToUpper(strings.TrimSpace(d.SchemeCode))
		d.PortCode = strings.ToUpper(strings.TrimSpace(d.PortCode))
		if strings.Contains(d.LicNo, "REDACTED") {
			redactedDebits++
			continue
		}
		if d.LicNo == "" || d.DebitDutyINR < 0 {
			continue
		}
		cleanDebits = append(cleanDebits, d)
	}
	parsed.RoDTEPDebits = cleanDebits
	if redactedDebits > 0 {
		parsed.Warnings = append(parsed.Warnings, fmt.Sprintf(
			"%d RoDTEP licence row(s) were dropped because scrip numbers were masked by the AI privacy redaction setting; enter those scrip debits manually.", redactedDebits))
	}

	if rawCache, mErr := json.Marshal(parsed); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_EXTRACT_BOE_CALC", "boe_calculations", parsed.BeNumber, "SUCCESS", "INFO", map[string]any{
			"model":    modelUsed,
			"images":   len(cleanImages),
			"invoices": len(parsed.Invoices),
		})
	}
	return parsed, nil
}

type rawCBICParseResponse struct {
	NotificationNumber string                    `json:"notificationNumber"`
	EffectiveFrom      string                    `json:"effectiveFrom"`
	Rates              []models.AIParsedCBICRate `json:"rates"`
	Notes              string                    `json:"notes"`
}

// ParseCBICNotification serves as an AI fallback parser when CBIC exchange-rate gazette tables
// do not match deterministic regex extraction.
func (s *Service) ParseCBICNotification(rawText string, imageDataURLs []string) (models.AIParsedCBICResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AIParsedCBICResult{}, err
	}
	cleanImages, err := validateImageDataURLs(imageDataURLs)
	if err != nil {
		return models.AIParsedCBICResult{}, err
	}
	trimmed := strings.TrimSpace(rawText)
	if trimmed == "" && len(cleanImages) == 0 {
		return models.AIParsedCBICResult{}, errors.New("CBIC notification text or document image is required")
	}
	if len(trimmed) > MaxPromptCharacters {
		trimmed = trimmed[:MaxPromptCharacters]
	}

	cfg, apiKey, err := s.ResolveConfigForTask(TaskExtraction, false, "", "")
	if err != nil {
		return models.AIParsedCBICResult{}, err
	}

	cacheParts := []string{trimmed}
	for _, img := range cleanImages {
		sum := sha256.Sum256([]byte(img))
		cacheParts = append(cacheParts, hex.EncodeToString(sum[:]))
	}
	cacheKey := computeCacheKey("parse_cbic_notification", cacheParts...)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.AIParsedCBICResult
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil && len(cachedRes.Rates) > 0 {
			cachedRes.Cached = true
			return cachedRes, nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You extract Indian CBIC Section 14 exchange rate notifications into strict JSON. " +
		"Return ONLY valid JSON: {\"notificationNumber\":string,\"effectiveFrom\":\"YYYY-MM-DD\",\"rates\":[{\"currencyCode\":string,\"currencyName\":string,\"currencyUnit\":number,\"rateImport\":number,\"rateExport\":number}],\"notes\":string}. " +
		"Use 3-letter ISO currencyCode (USD, EUR, JPY, KRW, etc.). Note that JPY/KRW often have currencyUnit 100. Never invent rates." +
		UntrustedDataGuardrailInstruction()
	userPrompt := "Extract notification number, effective date, and currency import/export rates from the CBIC notification."
	if trimmed != "" {
		userPrompt = fmt.Sprintf("CBIC Notification text:\n%s", WrapUntrustedData("UNTRUSTED_CBIC_DOC", trimmed, 0))
	}

	completion, modelUsed, err := s.executeMultimodalCompletionTracked(ctx, sess.UserID, "parse_cbic", cfg, apiKey, systemPrompt, userPrompt, cleanImages, 2048)
	if err != nil {
		return models.AIParsedCBICResult{}, err
	}

	var parsed rawCBICParseResponse
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.AIParsedCBICResult{}, fmt.Errorf("AI returned invalid CBIC JSON: %w", err)
	}

	cleanRates := make([]models.AIParsedCBICRate, 0, len(parsed.Rates))
	for _, r := range parsed.Rates {
		r.CurrencyCode = strings.ToUpper(strings.TrimSpace(r.CurrencyCode))
		r.CurrencyName = strings.TrimSpace(r.CurrencyName)
		if r.CurrencyUnit <= 0 {
			r.CurrencyUnit = 1
		}
		if r.CurrencyCode == "" || r.RateImport <= 0 {
			continue
		}
		cleanRates = append(cleanRates, r)
	}
	if len(cleanRates) == 0 {
		return models.AIParsedCBICResult{}, errors.New("AI could not extract any valid CBIC currency rates")
	}

	res := models.AIParsedCBICResult{
		NotificationNumber: strings.TrimSpace(parsed.NotificationNumber),
		EffectiveFrom:      strings.TrimSpace(parsed.EffectiveFrom),
		Rates:              cleanRates,
		ModelUsed:          modelUsed,
		Cached:             false,
		Notes:              strings.TrimSpace(parsed.Notes),
	}
	if rawCache, mErr := json.Marshal(res); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_PARSE_CBIC", "cbic_rates", res.NotificationNumber, "SUCCESS", "INFO", map[string]any{
			"model":     modelUsed,
			"rateCount": len(cleanRates),
		})
	}
	return res, nil
}

// GenerateTechnicalWriteUp generates a concise, customs-ready Item Master technical write-up for review.
func (s *Service) GenerateTechnicalWriteUp(in models.AITechnicalWriteUpInput) (models.AITechnicalWriteUpResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AITechnicalWriteUpResult{}, err
	}
	desc := strings.TrimSpace(in.ItemDescription)
	existing := strings.TrimSpace(in.ExistingNotes)
	if desc == "" && existing == "" {
		return models.AITechnicalWriteUpResult{}, errors.New("itemDescription or existingNotes is required")
	}

	cfg, apiKey, err := s.requireReady(false)
	if err != nil {
		return models.AITechnicalWriteUpResult{}, err
	}

	partNo := strings.TrimSpace(in.PartNumber)
	hsn := strings.TrimSpace(in.HsnCode)
	cat := strings.TrimSpace(in.Category)
	endUse := strings.TrimSpace(in.EndUse)
	origin := strings.TrimSpace(in.CountryOfOrigin)

	if cfg.RedactSensitiveData {
		desc = RedactSensitiveText(desc)
		existing = RedactSensitiveText(existing)
	}
	if len(existing) > 2000 {
		existing = existing[:2000]
	}

	cacheKey := computeCacheKey("tech_writeup", partNo, desc, hsn, cat, endUse, origin, existing)
	if cachedWriteUp, hit := s.getCachedValue(cacheKey); hit {
		return models.AITechnicalWriteUpResult{
			WriteUp: cachedWriteUp,
			Cached:  true,
		}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You write concise, clear technical write-ups for Indian Customs Bill of Entry (BOE) clearance and Item Master records. " +
		"Produce plain text (no markdown headings or asterisks, max 120 words) covering: " +
		"(1) Product Overview & Function, (2) Typical Construction/Material & Working Principle, (3) End-Use Application, and (4) HSN Alignment note if an HSN code is provided. " +
		"Base technical details on the provided description without fabricating specific proprietary test numbers or unstated certifications."

	userPrompt := fmt.Sprintf(
		"Part Number: %s\nDescription: %s\nHSN Code: %s\nCategory: %s\nEnd Use: %s\nCountry of Origin: %s\nAdditional Notes: %s",
		partNo, desc, hsn, cat, endUse, origin, existing,
	)

	writeUp, modelUsed, err := s.executeCompletionTracked(ctx, sess.UserID, "tech_writeup", cfg, apiKey, systemPrompt, userPrompt, 1024)
	if err != nil {
		return models.AITechnicalWriteUpResult{}, err
	}
	writeUp = strings.TrimSpace(writeUp)
	s.putCachedValue(cacheKey, writeUp)

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "AI_GENERATE_TECH_WRITEUP", "item_master", partNo, "SUCCESS", "INFO", map[string]any{
			"model": modelUsed,
		})
	}
	return models.AITechnicalWriteUpResult{
		WriteUp:   writeUp,
		ModelUsed: modelUsed,
		Cached:    false,
	}, nil
}

const (
	maxLogisticsPromptCharacters = 48000
	maxLogisticsBodyWithAtts     = 3500
)

type flexFloat float64

func (f *flexFloat) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = 0
		return nil
	}
	if strings.HasPrefix(trimmed, "\"") {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" || s == "-" {
			*f = 0
			return nil
		}
		var b strings.Builder
		for _, r := range s {
			if (r >= '0' && r <= '9') || r == '.' || r == '-' {
				b.WriteRune(r)
			}
		}
		cleaned := b.String()
		if cleaned == "" || cleaned == "-" || cleaned == "." {
			*f = 0
			return nil
		}
		v, err := strconv.ParseFloat(cleaned, 64)
		if err != nil {
			return err
		}
		*f = flexFloat(v)
		return nil
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

type rawLogisticsExtractLine struct {
	PartNumber  string    `json:"partNumber"`
	Description string    `json:"description"`
	Unit        string    `json:"unit"`
	Quantity    flexFloat `json:"quantity"`
	UnitPrice   flexFloat `json:"unitPrice"`
}

type rawLogisticsExtractResponse struct {
	DocCategory   string                        `json:"docCategory"`
	SupplierName  string                        `json:"supplierName"`
	GoodsCategory string                        `json:"goodsCategory"`
	Incoterm      string                        `json:"incoterm"`
	ShipmentMode  string                        `json:"shipmentMode"`
	ShipmentType  string                        `json:"shipmentType"`
	Status        string                        `json:"status"`
	InvoiceNumber string                        `json:"invoiceNumber"`
	InvoiceDate   string                        `json:"invoiceDate"`
	Currency      string                        `json:"currency"`
	TotalValue    flexFloat                     `json:"totalValue"`
	BLAWBNumber   string                        `json:"blAwbNumber"`
	BLAWBDate     string                        `json:"blAwbDate"`
	VesselName    string                        `json:"vesselName"`
	ForwarderName string                        `json:"forwarderName"`
	CHAName       string                        `json:"chaName"`
	DONumber      string                        `json:"doNumber"`
	DOReleaseDate string                        `json:"doReleaseDate"`
	DOStatus      string                        `json:"doStatus"`
	ETD           string                        `json:"etd"`
	ETA           string                        `json:"eta"`
	RevisedETA    string                        `json:"revisedEta"`
	ActualETD     string                        `json:"actualEtd"`
	ActualETA     string                        `json:"actualEta"`
	GrossWeightKg flexFloat                     `json:"grossWeightKg"`
	Containers    []models.AIExtractedContainer `json:"containers"`
	Lines         []rawLogisticsExtractLine     `json:"lines"`
	Notes         string                        `json:"notes"`
	Confidence    string                        `json:"confidence"`
}

func attachmentPriorityScore(filename string) int {
	lower := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.Contains(lower, "invoice") || strings.Contains(lower, "inv") || strings.Contains(lower, "commercial") || strings.Contains(lower, "proforma") || strings.Contains(lower, "_ci") || strings.HasPrefix(lower, "ci_") || strings.HasPrefix(lower, "ci-") || strings.Contains(lower, " ci"):
		return 0
	case strings.Contains(lower, "bl") || strings.Contains(lower, "hbl") || strings.Contains(lower, "mbl") || strings.Contains(lower, "awb") || strings.Contains(lower, "lading") || strings.Contains(lower, "waybill"):
		return 1
	default:
		return 2
	}
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	// Prefer cutting cleanly at a line boundary so table rows aren't split mid-number
	if nl := strings.LastIndexByte(s[:cut], '\n'); nl > cut/2 {
		cut = nl
	}
	return s[:cut]
}

func normalizeLogisticsDocCategory(raw string, hasLogisticsData bool) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "PRE_ALERT", "UPCOMING_SHIPMENT", "COMMERCIAL_INVOICE", "BL_DETAILS", "MIXED", "UNRELATED":
		return strings.ToUpper(strings.TrimSpace(raw))
	default:
		if hasLogisticsData {
			return "MIXED"
		}
		return "UNRELATED"
	}
}

// SystemLogisticsExtractor adapts *Service for internal background scheduler execution
// without exposing an unauthenticated Wails IPC method on ai.Service.
type SystemLogisticsExtractor struct {
	svc *Service
}

// NewSystemLogisticsExtractor creates a scheduler-facing logistics extraction adapter.
func NewSystemLogisticsExtractor(svc *Service) *SystemLogisticsExtractor {
	return &SystemLogisticsExtractor{svc: svc}
}

// ExtractLogisticsEmail runs logistics email extraction on behalf of the background scheduler.
func (e *SystemLogisticsExtractor) ExtractLogisticsEmail(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
	if e == nil || e.svc == nil {
		return models.AIExtractedLogisticsResult{}, errors.New("ai service is not initialized")
	}
	return e.svc.extractLogisticsEmailInternal(ctx, "scheduler", in)
}

// ExtractLogisticsEmail classifies an import logistics email and extracts shipment, BL/AWB, container,
// and invoice header/line fields from email metadata, body text, prepared attachments, and rendered images.
// Shipping-safe PII redaction is applied when configured, and supplier HSN codes are deliberately excluded.
func (s *Service) ExtractLogisticsEmail(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermDataWrite, security.PermDataRead)
	if err != nil {
		return models.AIExtractedLogisticsResult{}, err
	}
	return s.extractLogisticsEmailInternal(ctx, sess.UserID, in)
}

func (s *Service) extractLogisticsEmailInternal(ctx context.Context, actorUserID string, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
	cleanImages, err := validateImageDataURLs(in.ImageDataURLs)
	if err != nil {
		return models.AIExtractedLogisticsResult{}, err
	}

	subject := strings.TrimSpace(in.Subject)
	fromHeader := strings.TrimSpace(in.FromHeader)
	forwardedFrom := strings.TrimSpace(in.ForwardedFrom)
	receivedAt := strings.TrimSpace(in.ReceivedAt)
	bodyText := strings.TrimSpace(in.BodyText)

	hasAttachmentText := false
	for _, att := range in.Attachments {
		if strings.TrimSpace(att.ExtractedText) != "" {
			hasAttachmentText = true
			break
		}
	}
	if subject == "" && bodyText == "" && !hasAttachmentText && len(cleanImages) == 0 {
		return models.AIExtractedLogisticsResult{}, errors.New("email subject, body text, attachment text, or document image is required")
	}

	cfg, apiKey, err := s.requireReadyWithOverride(false, in.ProviderOverride, in.ModelOverride)
	if err != nil {
		return models.AIExtractedLogisticsResult{}, err
	}

	redact := func(v string) string {
		if cfg.RedactSensitiveData && v != "" {
			return RedactLogisticsPII(v)
		}
		return v
	}

	sanitizedSubject := redact(subject)
	sanitizedFrom := redact(fromHeader)
	sanitizedForwardedFrom := redact(forwardedFrom)
	sanitizedBody := redact(bodyText)
	if hasAttachmentText && len(sanitizedBody) > maxLogisticsBodyWithAtts {
		sanitizedBody = truncateUTF8(sanitizedBody, maxLogisticsBodyWithAtts)
	}

	var promptBuilder strings.Builder
	promptBuilder.WriteString("Email Metadata:\n")
	if sanitizedSubject != "" {
		promptBuilder.WriteString("Subject: " + sanitizedSubject + "\n")
	}
	if sanitizedFrom != "" {
		promptBuilder.WriteString("Outer From Header: " + sanitizedFrom + "\n")
	}
	if sanitizedForwardedFrom != "" {
		promptBuilder.WriteString("Forwarded Original Sender: " + sanitizedForwardedFrom + "\n")
	}
	if receivedAt != "" {
		promptBuilder.WriteString("Received At: " + receivedAt + "\n")
	}
	if sanitizedBody != "" {
		promptBuilder.WriteString("\nEmail Body:\n")
		promptBuilder.WriteString(WrapUntrustedData("UNTRUSTED_EMAIL_BODY", sanitizedBody, 0))
		promptBuilder.WriteString("\n")
	}

	sortedAtts := make([]models.AIExtractedLogisticsAttachment, 0, len(in.Attachments))
	for _, att := range in.Attachments {
		if strings.TrimSpace(att.ExtractedText) != "" {
			sortedAtts = append(sortedAtts, att)
		}
	}
	sort.SliceStable(sortedAtts, func(i, j int) bool {
		return attachmentPriorityScore(sortedAtts[i].Filename) < attachmentPriorityScore(sortedAtts[j].Filename)
	})

	rawAttTexts := make([]string, 0, len(sortedAtts))
	for _, att := range sortedAtts {
		rawAttTexts = append(rawAttTexts, att.ExtractedText)
	}
	det := parseDeterministicSpreadsheets(rawAttTexts)

	for i, att := range sortedAtts {
		attText := redact(strings.TrimSpace(att.ExtractedText))
		if attText == "" {
			continue
		}
		remainingBudget := maxLogisticsPromptCharacters - promptBuilder.Len()
		if remainingBudget <= 250 {
			break
		}
		remainingAtts := len(sortedAtts) - i
		perAttBudget := remainingBudget / remainingAtts
		if perAttBudget < 4500 && remainingBudget >= 4500 {
			perAttBudget = 4500
		}
		if perAttBudget > remainingBudget-120 {
			perAttBudget = remainingBudget - 120
		}
		if perAttBudget > 100 && len(attText) > perAttBudget-80 {
			attText = truncateUTF8(attText, perAttBudget-80)
		}
		filename := strings.TrimSpace(att.Filename)
		if filename == "" {
			filename = fmt.Sprintf("attachment-%d", i+1)
		}
		promptBuilder.WriteString(fmt.Sprintf("\nAttachment %d (%s):\n%s\n", i+1, filename, WrapUntrustedData("UNTRUSTED_ATTACHMENT", attText, 0)))
	}

	customInstr := redact(strings.TrimSpace(in.CustomInstructions))
	if len(customInstr) > 1500 {
		customInstr = truncateUTF8(customInstr, 1500)
	}
	if customInstr != "" {
		promptBuilder.WriteString("\nOperator Custom Instructions (FOLLOW STRICTLY):\n")
		promptBuilder.WriteString(customInstr)
		promptBuilder.WriteString("\n")
	}

	userPrompt := strings.TrimSpace(promptBuilder.String())
	if userPrompt == "" {
		userPrompt = "Extract logistics shipment, BL/AWB, container, and commercial invoice fields from the attached document image(s)."
	} else {
		userPrompt = truncateUTF8(userPrompt, maxLogisticsPromptCharacters)
	}

	cacheParts := []string{cfg.Provider, cfg.PrimaryModel, userPrompt}
	for _, img := range cleanImages {
		sum := sha256.Sum256([]byte(img))
		cacheParts = append(cacheParts, hex.EncodeToString(sum[:]))
	}
	cacheKey := computeCacheKey("extract_logistics_email_v4", cacheParts...)
	if cachedRaw, hit := s.getCachedValue(cacheKey); hit {
		var cachedRes models.AIExtractedLogisticsResult
		if json.Unmarshal([]byte(cachedRaw), &cachedRes) == nil && cachedRes.DocCategory != "" {
			cachedRes.Cached = true
			return cachedRes, nil
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, DefaultHTTPTimeout)
	defer cancel()

	systemPrompt := "You classify and extract import logistics emails (pre-alerts, upcoming shipments, commercial invoices, BL/AWB details, delivery orders) into strict JSON. " +
		"Return ONLY valid JSON with schema: " +
		`{"docCategory":"PRE_ALERT|UPCOMING_SHIPMENT|COMMERCIAL_INVOICE|BL_DETAILS|MIXED|UNRELATED","supplierName":string,"goodsCategory":string,"incoterm":string,"shipmentMode":"SEA|AIR|","shipmentType":"FCL|LCL|AIR|","status":string,"invoiceNumber":string,"invoiceDate":"YYYY-MM-DD","currency":string,"totalValue":number,"blAwbNumber":string,"blAwbDate":"YYYY-MM-DD","vesselName":string,"forwarderName":string,"chaName":string,"doNumber":string,"doReleaseDate":"YYYY-MM-DD","doStatus":string,"etd":"YYYY-MM-DD","eta":"YYYY-MM-DD","revisedEta":"YYYY-MM-DD","actualEtd":"YYYY-MM-DD","actualEta":"YYYY-MM-DD","grossWeightKg":number,"containers":[{"containerNumber":string,"containerSizeType":string}],"lines":[{"partNumber":string,"description":string,"unit":string,"quantity":number,"unitPrice":number}],"notes":string,"confidence":"HIGH|MEDIUM|LOW"}. ` +
		"Important rules: " +
		"(1) If the email is forwarded (Fwd:, Forwarded message, or Original Message), identify the original supplier/shipper and forwarder/CHA from the forwarded content and headers, NOT the user's own outer forwarding address. " +
		"(2) When an email contains multiple attachments (e.g., BL/HBL + Packing List + Commercial Invoice), merge shipping/BL/vessel/ETD/ETA/weight from the BL/pre-alert WITH invoiceNumber, invoiceDate, currency, totalValue, and line items from the Commercial Invoice, and set docCategory to \"MIXED\". " +
		"(3) For lines[].partNumber, ALWAYS extract the explicit \"Part No.\" / \"Part Number\" / \"Item No.\" / \"Material Code\" column from the Commercial Invoice (e.g., \"56275361\"), NOT OEM/model reference codes embedded inside \"Description of goods\" (e.g., \"WTCA(Kappa 1.0 JD,2pin;25630-04650)\"). Always extract EVERY line item when a Markdown table or [Workbook Summary] is provided, along with Commercial Invoice totalValue (grand total/amount), unit, quantity, and unitPrice as plain JSON numbers without commas (never leave totalValue, quantity, or unitPrice as 0 when shown on the Commercial Invoice). " +
		"(4) Do NOT extract or return HSN / HS / tariff codes from commercial invoices or attachments; omit HSN codes completely from line items. " +
		"(5) Use 3-letter ISO currency codes (USD, EUR, INR, etc.) determined from price/amount column headers (e.g. \"Unit Price (USD)\") or explicit Currency field, NOT from shipper country (e.g. Korea != KRW if invoice is in USD). Use YYYY-MM-DD dates and empty string \"\" or 0 for absent fields. Never invent values." +
		UntrustedDataGuardrailInstruction()

	completion, modelUsed, err := s.executeMultimodalCompletionTracked(callCtx, actorUserID, "gmail_logistics", cfg, apiKey, systemPrompt, userPrompt, cleanImages, 4096)
	if err != nil {
		return models.AIExtractedLogisticsResult{}, err
	}

	var parsed rawLogisticsExtractResponse
	if err := json.Unmarshal([]byte(extractJSONPayload(completion)), &parsed); err != nil {
		return models.AIExtractedLogisticsResult{}, fmt.Errorf("AI returned invalid logistics JSON: %w", err)
	}

	cleanContainers := make([]models.AIExtractedContainer, 0, len(parsed.Containers))
	for _, c := range parsed.Containers {
		num := strings.ToUpper(strings.TrimSpace(c.ContainerNumber))
		if num == "" {
			continue
		}
		cleanContainers = append(cleanContainers, models.AIExtractedContainer{
			ContainerNumber:   num,
			ContainerSizeType: strings.ToUpper(strings.TrimSpace(c.ContainerSizeType)),
		})
	}

	cleanLines := make([]models.AIExtractedLogisticsLine, 0, len(parsed.Lines))
	computedTotal := 0.0
	for _, rawLn := range parsed.Lines {
		ln := models.AIExtractedLogisticsLine{
			PartNumber:  strings.ReplaceAll(strings.TrimSpace(rawLn.PartNumber), "\t", " "),
			Description: strings.ReplaceAll(strings.TrimSpace(rawLn.Description), "\t", " "),
			Unit:        strings.TrimSpace(rawLn.Unit),
			Quantity:    float64(rawLn.Quantity),
			UnitPrice:   float64(rawLn.UnitPrice),
		}
		if ln.Unit == "" {
			ln.Unit = "NOS"
		}
		if ln.PartNumber == "" && ln.Description == "" {
			continue
		}
		if ln.Quantity > 0 && ln.UnitPrice > 0 {
			computedTotal += ln.Quantity * ln.UnitPrice
		}
		cleanLines = append(cleanLines, ln)
	}

	totalValue := float64(parsed.TotalValue)
	if totalValue <= 0 && computedTotal > 0 {
		totalValue = math.Round(computedTotal*100) / 100
	}

	hasLogisticsData := strings.TrimSpace(parsed.InvoiceNumber) != "" ||
		strings.TrimSpace(parsed.BLAWBNumber) != "" ||
		len(cleanContainers) > 0 ||
		len(cleanLines) > 0

	res := models.AIExtractedLogisticsResult{
		DocCategory:   normalizeLogisticsDocCategory(parsed.DocCategory, hasLogisticsData),
		SupplierName:  strings.TrimSpace(parsed.SupplierName),
		GoodsCategory: strings.TrimSpace(parsed.GoodsCategory),
		Incoterm:      strings.ToUpper(strings.TrimSpace(parsed.Incoterm)),
		ShipmentMode:  strings.ToUpper(strings.TrimSpace(parsed.ShipmentMode)),
		ShipmentType:  strings.ToUpper(strings.TrimSpace(parsed.ShipmentType)),
		Status:        strings.TrimSpace(parsed.Status),
		InvoiceNumber: strings.TrimSpace(parsed.InvoiceNumber),
		InvoiceDate:   strings.TrimSpace(parsed.InvoiceDate),
		Currency:      strings.ToUpper(strings.TrimSpace(parsed.Currency)),
		TotalValue:    totalValue,
		BLAWBNumber:   strings.TrimSpace(parsed.BLAWBNumber),
		BLAWBDate:     strings.TrimSpace(parsed.BLAWBDate),
		VesselName:    strings.TrimSpace(parsed.VesselName),
		ForwarderName: strings.TrimSpace(parsed.ForwarderName),
		CHAName:       strings.TrimSpace(parsed.CHAName),
		DONumber:      strings.TrimSpace(parsed.DONumber),
		DOReleaseDate: strings.TrimSpace(parsed.DOReleaseDate),
		DOStatus:      strings.TrimSpace(parsed.DOStatus),
		ETD:           strings.TrimSpace(parsed.ETD),
		ETA:           strings.TrimSpace(parsed.ETA),
		RevisedETA:    strings.TrimSpace(parsed.RevisedETA),
		ActualETD:     strings.TrimSpace(parsed.ActualETD),
		ActualETA:     strings.TrimSpace(parsed.ActualETA),
		GrossWeightKg: float64(parsed.GrossWeightKg),
		Containers:    cleanContainers,
		Lines:         cleanLines,
		Notes:         strings.TrimSpace(parsed.Notes),
		Confidence:    strings.ToUpper(strings.TrimSpace(parsed.Confidence)),
		ModelUsed:     modelUsed,
		Cached:        false,
	}
	reconcileLogisticsWithSpreadsheet(&res, det, customInstr != "")
	if res.TotalValue <= 0 {
		recomputed := 0.0
		for _, ln := range res.Lines {
			if ln.Quantity > 0 && ln.UnitPrice > 0 {
				recomputed += ln.Quantity * ln.UnitPrice
			}
		}
		if recomputed > 0 {
			res.TotalValue = math.Round(recomputed*100) / 100
		}
	}
	hasDataReconciled := strings.TrimSpace(res.InvoiceNumber) != "" ||
		strings.TrimSpace(res.BLAWBNumber) != "" ||
		len(res.Containers) > 0 ||
		len(res.Lines) > 0
	res.DocCategory = normalizeLogisticsDocCategory(res.DocCategory, hasDataReconciled)

	if rawCache, mErr := json.Marshal(res); mErr == nil {
		s.putCachedValue(cacheKey, string(rawCache))
	}
	if s.audit != nil {
		entityID := res.InvoiceNumber
		if entityID == "" {
			entityID = res.BLAWBNumber
		}
		_ = s.audit.RecordUserActivity(actorUserID, "AI_EXTRACT_LOGISTICS_EMAIL", "gmail_email", entityID, "SUCCESS", "INFO", map[string]any{
			"provider":       cfg.Provider,
			"model":          modelUsed,
			"docCategory":    res.DocCategory,
			"containerCount": len(cleanContainers),
			"lineCount":      len(cleanLines),
			"images":         len(cleanImages),
		})
	}
	return res, nil
}
