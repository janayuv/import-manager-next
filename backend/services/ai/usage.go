package ai

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	copilotUsageSettingsKey      = "ai_copilot_usage"
	DefaultCopilotDailyTurnLimit = 50
	MaxCopilotDailyTurnLimit     = 1000
	maxLedgerErrorSummaryLen     = 400
)

func (s *Service) recordUsageLedger(
	userID string,
	featureTag string,
	provider string,
	model string,
	usage completionUsage,
	latencyMs int64,
	status string,
	errSummary string,
) {
	db, err := s.getDB()
	if err != nil {
		return
	}
	cleanTag := strings.TrimSpace(featureTag)
	if cleanTag == "" {
		cleanTag = "general"
	}
	cleanStatus := strings.ToUpper(strings.TrimSpace(status))
	switch cleanStatus {
	case "SUCCESS", "ERROR", "CANCELLED":
	default:
		cleanStatus = "ERROR"
	}
	cleanErr := strings.TrimSpace(errSummary)
	if len(cleanErr) > maxLedgerErrorSummaryLen {
		cleanErr = cleanErr[:maxLedgerErrorSummaryLen]
	}
	if latencyMs < 0 {
		latencyMs = 0
	}
	id := "aiu_" + uuid.NewString()
	_, _ = db.Exec(
		`INSERT INTO ai_usage_ledger (
			id, user_id, feature_tag, provider, model,
			prompt_tokens, completion_tokens, latency_ms,
			status, error_summary, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id,
		strings.TrimSpace(userID),
		cleanTag,
		normalizeProvider(provider),
		strings.TrimSpace(model),
		usage.PromptTokens,
		usage.CompletionTokens,
		latencyMs,
		cleanStatus,
		cleanErr,
		s.nowFn().UTC().Format("2006-01-02T15:04:05Z"),
	)
}

// GetUsageSummary aggregates AI call volume, token usage, and average latency from ai_usage_ledger.
func (s *Service) GetUsageSummary(days int) (models.AIUsageSummary, error) {
	if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
		return models.AIUsageSummary{}, err
	}
	if days <= 0 {
		days = 30
	} else if days > 90 {
		days = 90
	}

	db, err := s.getDB()
	if err != nil {
		return models.AIUsageSummary{}, err
	}

	cutoff := s.nowFn().UTC().AddDate(0, 0, -days).Format("2006-01-02T15:04:05Z")

	var summary models.AIUsageSummary
	summary.Days = days
	summary.ByFeature = make([]models.AIUsageFeatureStat, 0)

	var avgLat float64
	err = db.QueryRow(
		`SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'SUCCESS' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status != 'SUCCESS' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(prompt_tokens), 0),
			COALESCE(SUM(completion_tokens), 0),
			COALESCE(AVG(latency_ms), 0)
		FROM ai_usage_ledger
		WHERE created_at >= ?`,
		cutoff,
	).Scan(
		&summary.TotalCalls,
		&summary.SuccessCalls,
		&summary.ErrorCalls,
		&summary.PromptTokens,
		&summary.CompletionTokens,
		&avgLat,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return summary, nil
		}
		return models.AIUsageSummary{}, fmt.Errorf("aggregate ai_usage_ledger: %w", err)
	}
	summary.AvgLatencyMs = int64(avgLat + 0.5)

	rows, err := db.Query(
		`SELECT
			feature_tag,
			COUNT(*),
			COALESCE(SUM(CASE WHEN status != 'SUCCESS' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(prompt_tokens), 0),
			COALESCE(SUM(completion_tokens), 0),
			COALESCE(AVG(latency_ms), 0)
		FROM ai_usage_ledger
		WHERE created_at >= ?
		GROUP BY feature_tag
		ORDER BY COUNT(*) DESC, feature_tag ASC`,
		cutoff,
	)
	if err != nil {
		return models.AIUsageSummary{}, fmt.Errorf("group ai_usage_ledger by feature: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var stat models.AIUsageFeatureStat
		var fAvg float64
		if scanErr := rows.Scan(
			&stat.FeatureTag,
			&stat.Calls,
			&stat.Errors,
			&stat.PromptTokens,
			&stat.CompletionTokens,
			&fAvg,
		); scanErr != nil {
			return models.AIUsageSummary{}, fmt.Errorf("scan ai_usage_ledger stat: %w", scanErr)
		}
		stat.AvgLatencyMs = int64(fAvg + 0.5)
		summary.ByFeature = append(summary.ByFeature, stat)
	}
	if err := rows.Err(); err != nil {
		return models.AIUsageSummary{}, fmt.Errorf("iterate ai_usage_ledger stats: %w", err)
	}

	return summary, nil
}

func (s *Service) loadCopilotUsage() (dailyUsageState, error) {
	today := s.nowFn().Format("2006-01-02")
	state := dailyUsageState{DateUTC: today, Count: 0}
	raw, found, err := s.readAppSetting(copilotUsageSettingsKey)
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

// CheckAndConsumeCopilotTurn increments the isolated Copilot daily turn counter (independent of DailyCallLimit).
func (s *Service) CheckAndConsumeCopilotTurn(limit int) error {
	if limit <= 0 {
		limit = DefaultCopilotDailyTurnLimit
	} else if limit > MaxCopilotDailyTurnLimit {
		limit = MaxCopilotDailyTurnLimit
	}

	s.rateMu.Lock()
	defer s.rateMu.Unlock()

	state, err := s.loadCopilotUsage()
	if err != nil {
		return fmt.Errorf("read Copilot usage quota: %w", err)
	}
	if state.Count >= limit {
		return fmt.Errorf("daily Copilot turn limit reached (%d/%d UTC); resets at 00:00 UTC or adjust limit in Settings", state.Count, limit)
	}
	state.Count++
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal Copilot usage quota: %w", err)
	}
	return s.writeAppSetting(copilotUsageSettingsKey, string(raw))
}
