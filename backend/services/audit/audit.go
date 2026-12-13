package audit

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/logging"
)

// AuditEntry mirrors a row in audit_logs.
type AuditEntry struct {
	ID         int64  `json:"id"`
	TableName  string `json:"tableName"`
	RowID      string `json:"rowId"`
	Action     string `json:"action"`
	UserID     string `json:"userId"`
	BeforeJSON string `json:"beforeJson"`
	AfterJSON  string `json:"afterJson"`
	Metadata   string `json:"metadata"`
	CreatedAt  string `json:"createdAt"`
}

// UserActivityEntry mirrors a row in user_activity_audit_logs.
type UserActivityEntry struct {
	ID          string `json:"id"`
	UserID      string `json:"userId"`
	ActionName  string `json:"actionName"`
	EntityType  string `json:"entityType"`
	EntityID    string `json:"entityId"`
	DetailsJSON string `json:"detailsJson"`
	Status      string `json:"status"`
	Timestamp   string `json:"timestamp"`
	Severity    string `json:"severity"`
}

// Service records structured database mutation audits and user activity events.
type Service struct {
	db       *sql.DB
	permGate func(perm string) error
	logger   *logging.Logger
}

// NewService constructs an audit logging service bound to db.
func NewService(db *sql.DB) *Service {
	return &Service{db: db}
}

// QueryService exposes only read-only audit query methods for Wails frontend bindings,
// preventing frontend callers from forging audit entries via RecordUserActivity or RecordTableAudit.
type QueryService struct {
	svc *Service
}

// NewQueryService returns a Wails-safe read-only audit query facade backed by svc.
func NewQueryService(svc *Service) *QueryService {
	return &QueryService{svc: svc}
}

// QueryAuditLogs lists recent table audit rows filtered optionally by tableName and action.
func (q *QueryService) QueryAuditLogs(tableName, action string, limit int) ([]AuditEntry, error) {
	return q.svc.QueryAuditLogs(tableName, action, limit)
}

// QueryUserActivityLogs returns recent user activity entries filtered by optional severity.
func (q *QueryService) QueryUserActivityLogs(severity string, limit int) ([]UserActivityEntry, error) {
	return q.svc.QueryUserActivityLogs(severity, limit)
}

// SetDB rebinds the service to an active database handle.
func (s *Service) SetDB(db *sql.DB) {
	s.db = db
}

// SetPermissionGate injects an authorization check invoked by UI-facing query methods.
func (s *Service) SetPermissionGate(gate func(perm string) error) {
	s.permGate = gate
}

// SetLogger attaches a structured logger so audit write failures are never silently dropped.
func (s *Service) SetLogger(logger *logging.Logger) {
	s.logger = logger
}

func (s *Service) logAuditFailure(op string, err error, attrs ...any) {
	args := append([]any{"operation", op, "error", err}, attrs...)
	if s.logger != nil {
		s.logger.Warn("audit write failed", args...)
		return
	}
	slog.Warn("audit write failed", args...)
}

// RecordTableAudit appends an immutable before/after record into audit_logs, redacting secret keys.
func (s *Service) RecordTableAudit(tableName, rowID, action, userID string, beforeObj, afterObj, metadata any) error {
	return s.recordTableAuditWithExec(s.db.Exec, tableName, rowID, action, userID, beforeObj, afterObj, metadata)
}

// RecordTableAuditTx appends an immutable before/after record into audit_logs inside an active SQL transaction.
func (s *Service) RecordTableAuditTx(tx *sql.Tx, tableName, rowID, action, userID string, beforeObj, afterObj, metadata any) error {
	return s.recordTableAuditWithExec(tx.Exec, tableName, rowID, action, userID, beforeObj, afterObj, metadata)
}

func (s *Service) recordTableAuditWithExec(
	execFn func(query string, args ...any) (sql.Result, error),
	tableName, rowID, action, userID string,
	beforeObj, afterObj, metadata any,
) error {
	rowIsSensitive := (strings.EqualFold(strings.TrimSpace(tableName), "app_settings") && IsSensitiveKey(rowID)) ||
		strings.EqualFold(strings.TrimSpace(tableName), "users")
	beforeStr := marshalRedactedWithContext(beforeObj, rowIsSensitive)
	afterStr := marshalRedactedWithContext(afterObj, rowIsSensitive)
	metaStr := marshalRedactedWithContext(metadata, false)

	_, err := execFn(`
		INSERT INTO audit_logs (table_name, "tableName", row_id, action, user_id, before_json, after_json, metadata)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		tableName, tableName, rowID, strings.ToUpper(action), userID, beforeStr, afterStr, metaStr,
	)
	if err != nil {
		s.logAuditFailure("audit_logs", err, "table", tableName, "rowId", rowID, "action", action, "userId", userID)
		return fmt.Errorf("insert audit_logs: %w", err)
	}
	return nil
}

// RecordUserActivity appends an entry into user_activity_audit_logs with normalized severity.
func (s *Service) RecordUserActivity(userID, actionName, entityType, entityID, status, severity string, details any) error {
	sev := strings.ToUpper(strings.TrimSpace(severity))
	switch sev {
	case "INFO", "WARNING", "SECURITY", "CRITICAL":
	default:
		sev = "INFO"
	}
	det := marshalRedacted(details)
	if det == "" {
		det = "{}"
	}
	_, err := s.db.Exec(`
		INSERT INTO user_activity_audit_logs (id, user_id, action_name, entity_type, entity_id, details_json, status, timestamp, severity)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), userID, actionName, entityType, entityID, det, status, time.Now().UTC().Format(time.RFC3339), sev,
	)
	if err != nil {
		s.logAuditFailure("user_activity_audit_logs", err, "action", actionName, "entityType", entityType, "entityId", entityID, "userId", userID)
		return fmt.Errorf("insert user_activity_audit_logs: %w", err)
	}
	return nil
}

// QueryAuditLogs lists recent table audit rows filtered optionally by tableName and action.
func (s *Service) QueryAuditLogs(tableName, action string, limit int) ([]AuditEntry, error) {
	if s.permGate != nil {
		if err := s.permGate("admin.activity_log"); err != nil {
			return nil, err
		}
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, COALESCE(table_name, "tableName", ''), COALESCE(row_id, ''), action,
		       COALESCE(user_id, ''), COALESCE(before_json, ''), COALESCE(after_json, ''),
		       COALESCE(metadata, ''), COALESCE(created_at, '')
		FROM audit_logs
		WHERE (? = '' OR table_name = ? OR "tableName" = ?)
		  AND (? = '' OR UPPER(action) = UPPER(?))
		ORDER BY id DESC
		LIMIT ?`,
		tableName, tableName, tableName, action, action, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query audit_logs: %w", err)
	}
	defer rows.Close()

	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if scanErr := rows.Scan(&e.ID, &e.TableName, &e.RowID, &e.Action, &e.UserID, &e.BeforeJSON, &e.AfterJSON, &e.Metadata, &e.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		rowIsSensitive := (strings.EqualFold(strings.TrimSpace(e.TableName), "app_settings") && IsSensitiveKey(e.RowID)) ||
			strings.EqualFold(strings.TrimSpace(e.TableName), "users")
		e.BeforeJSON = RedactJSONStringWithContext(e.BeforeJSON, rowIsSensitive)
		e.AfterJSON = RedactJSONStringWithContext(e.AfterJSON, rowIsSensitive)
		e.Metadata = RedactJSONStringWithContext(e.Metadata, false)
		out = append(out, e)
	}
	return out, rows.Err()
}

// QueryUserActivityLogs returns recent user activity entries filtered by optional severity.
func (s *Service) QueryUserActivityLogs(severity string, limit int) ([]UserActivityEntry, error) {
	if s.permGate != nil {
		if err := s.permGate("admin.user_activity"); err != nil {
			return nil, err
		}
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, COALESCE(user_id, ''), action_name, COALESCE(entity_type, ''), COALESCE(entity_id, ''),
		       COALESCE(details_json, '{}'), status, timestamp, severity
		FROM user_activity_audit_logs
		WHERE (? = '' OR UPPER(severity) = UPPER(?))
		ORDER BY timestamp DESC
		LIMIT ?`,
		severity, severity, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query user_activity_audit_logs: %w", err)
	}
	defer rows.Close()

	var out []UserActivityEntry
	for rows.Next() {
		var e UserActivityEntry
		if scanErr := rows.Scan(&e.ID, &e.UserID, &e.ActionName, &e.EntityType, &e.EntityID, &e.DetailsJSON, &e.Status, &e.Timestamp, &e.Severity); scanErr != nil {
			return nil, scanErr
		}
		e.DetailsJSON = RedactJSONStringWithContext(e.DetailsJSON, IsSensitiveKey(e.EntityID))
		out = append(out, e)
	}
	return out, rows.Err()
}

const redactedPlaceholder = "[REDACTED]"

var (
	secretHashRegex    = regexp.MustCompile(`\$(?:argon2(?:id|i|d)|2[aby])\$\S+`)
	secretURIOrKeyExpr = regexp.MustCompile(`(?i)\b(?:otpauth://[^\s"']+|Bearer\s+[A-Za-z0-9._~+/=-]{8,}|sk-or-[A-Za-z0-9_-]{8,}|sk-ant-[A-Za-z0-9_-]{8,}|sk-proj-[A-Za-z0-9_-]{8,}|AIza[0-9A-Za-z_-]{20,}|ya29\.[0-9A-Za-z._-]{12,}|1//[0-9A-Za-z_-]{16,})`)
)

// IsSensitiveKey reports whether a field name or settings key likely holds credentials, hashes, OTP secrets, or tokens.
func IsSensitiveKey(name string) bool {
	norm := strings.ToLower(strings.TrimSpace(name))
	norm = strings.ReplaceAll(norm, "_", "")
	norm = strings.ReplaceAll(norm, "-", "")
	norm = strings.ReplaceAll(norm, ".", "")
	if norm == "" {
		return false
	}
	for _, needle := range []string{
		"password",
		"secret",
		"token",
		"apikey",
		"totp",
		"otpauth",
		"recoverycode",
		"passphrase",
		"privatekey",
		"accesskey",
		"encryptionkey",
		"dbkey",
		"pinhash",
		"harddeletepin",
		"oauth",
		"credential",
		"authorization",
	} {
		if strings.Contains(norm, needle) {
			return true
		}
	}
	return false
}

// RedactJSONString masks sensitive keys, nested arrays/objects, and embedded credential/hash patterns inside a JSON or raw string.
func RedactJSONString(raw string) string {
	return RedactJSONStringWithContext(raw, false)
}

// RedactJSONStringWithContext behaves like RedactJSONString and also redacts "value" fields when rowIsSensitive is true.
func RedactJSONStringWithContext(raw string, rowIsSensitive bool) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var decoded any
		if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
			cleaned := redactValue(decoded, rowIsSensitive)
			if out, mErr := json.Marshal(cleaned); mErr == nil {
				return string(out)
			}
		}
	}
	return redactSecretString(raw, rowIsSensitive)
}

func marshalRedacted(v any) string {
	return marshalRedactedWithContext(v, false)
}

func marshalRedactedWithContext(v any, rowIsSensitive bool) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return RedactJSONStringWithContext(s, rowIsSensitive)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	var decoded any
	if err := json.Unmarshal(b, &decoded); err == nil {
		cleaned := redactValue(decoded, rowIsSensitive)
		if cleanBytes, mErr := json.Marshal(cleaned); mErr == nil {
			return string(cleanBytes)
		}
	}
	return redactSecretString(string(b), rowIsSensitive)
}

func redactValue(v any, rowIsSensitive bool) any {
	switch tv := v.(type) {
	case map[string]any:
		redactMapWithContext(tv, rowIsSensitive)
		return tv
	case []any:
		for i := range tv {
			tv[i] = redactValue(tv[i], false)
		}
		return tv
	case string:
		trimmed := strings.TrimSpace(tv)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			var nested any
			if err := json.Unmarshal([]byte(trimmed), &nested); err == nil {
				cleaned := redactValue(nested, rowIsSensitive)
				if out, mErr := json.Marshal(cleaned); mErr == nil {
					return string(out)
				}
			}
		}
		return redactSecretString(tv, rowIsSensitive)
	default:
		return v
	}
}

func redactMapWithContext(m map[string]any, rowIsSensitive bool) {
	hasSensitivePairKey := rowIsSensitive
	for _, keyField := range []string{"key", "settingKey", "setting_key", "name", "column"} {
		if rawKey, ok := m[keyField].(string); ok && IsSensitiveKey(rawKey) {
			hasSensitivePairKey = true
			break
		}
	}
	for k, v := range m {
		if IsSensitiveKey(k) || (hasSensitivePairKey && strings.EqualFold(k, "value")) {
			if v != nil {
				m[k] = redactedPlaceholder
			}
			continue
		}
		m[k] = redactValue(v, false)
	}
}

func redactSecretString(s string, forceRedact bool) string {
	if forceRedact && strings.TrimSpace(s) != "" {
		return redactedPlaceholder
	}
	masked := secretHashRegex.ReplaceAllString(s, redactedPlaceholder)
	masked = secretURIOrKeyExpr.ReplaceAllString(masked, redactedPlaceholder)
	return masked
}
