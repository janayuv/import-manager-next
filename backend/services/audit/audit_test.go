package audit_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/services/audit"
	_ "github.com/mutecomm/go-sqlcipher/v4"
)

func setupAuditTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	_, err = db.Exec(`
		CREATE TABLE audit_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			table_name TEXT,
			"tableName" TEXT,
			row_id TEXT,
			action TEXT,
			user_id TEXT,
			before_json TEXT,
			after_json TEXT,
			metadata TEXT,
			created_at TEXT DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE user_activity_audit_logs (
			id TEXT PRIMARY KEY,
			user_id TEXT,
			action_name TEXT,
			entity_type TEXT,
			entity_id TEXT,
			details_json TEXT,
			status TEXT,
			timestamp TEXT,
			severity TEXT
		);
	`)
	if err != nil {
		t.Fatalf("create audit schema: %v", err)
	}
	return db
}

func TestAuditMaskingWriteAndRead(t *testing.T) {
	db := setupAuditTestDB(t)
	svc := audit.NewService(db)

	err := svc.RecordTableAudit(
		"app_settings",
		"auth.admin_password_hash",
		"CELL_UPDATE",
		"admin",
		map[string]any{"column": "value", "value": "$argon2id$v=19$m=65536,t=3,p=4$oldhash"},
		map[string]any{
			"column": "value",
			"value":  "$argon2id$v=19$m=65536,t=3,p=4$newhash",
			"nestedList": []any{
				map[string]any{
					"totpSecret":    "JBSWY3DPEHPK3PXP",
					"recoveryCodes": []string{"REC-1111", "REC-2222"},
					"apiKey":        "sk-or-v1-abc1234567890",
					"access_token":  "ya29.a0AfB_secret_token",
					"refreshToken":  "1//0gRefreshTokenValue12345",
				},
			},
		},
		map[string]any{"otpUri": "otpauth://totp/ImportManager:admin?secret=JBSWY3DPEHPK3PXP"},
	)
	if err != nil {
		t.Fatalf("RecordTableAudit failed: %v", err)
	}

	err = svc.RecordUserActivity(
		"admin",
		"OAUTH_SYNC",
		"credential",
		"ImportManager_GmailOAuthTokens_v1_comp",
		"SUCCESS",
		"SECURITY",
		`{"clientSecret":"sec_live_123","geminiKey":"AIzaSyDummyKeyValue1234567890","note":"Bearer mysecrettokenvalue"}`,
	)
	if err != nil {
		t.Fatalf("RecordUserActivity failed: %v", err)
	}

	// Verify stored DB values in audit_logs are already masked at write time
	var storedBefore, storedAfter, storedMeta string
	if err := db.QueryRow(`SELECT before_json, after_json, metadata FROM audit_logs LIMIT 1`).Scan(&storedBefore, &storedAfter, &storedMeta); err != nil {
		t.Fatalf("query stored audit_logs: %v", err)
	}
	for _, secret := range []string{
		"$argon2id$",
		"oldhash",
		"newhash",
		"JBSWY3DPEHPK3PXP",
		"REC-1111",
		"sk-or-v1-abc1234567890",
		"ya29.a0AfB_secret_token",
		"1//0gRefreshTokenValue12345",
		"otpauth://totp/",
	} {
		if strings.Contains(storedBefore, secret) || strings.Contains(storedAfter, secret) || strings.Contains(storedMeta, secret) {
			t.Fatalf("audit_logs leaked unmasked secret %q: before=%s after=%s meta=%s", secret, storedBefore, storedAfter, storedMeta)
		}
	}

	// Verify stored DB value in user_activity_audit_logs is masked at write time
	var storedDetails string
	if err := db.QueryRow(`SELECT details_json FROM user_activity_audit_logs LIMIT 1`).Scan(&storedDetails); err != nil {
		t.Fatalf("query stored user_activity_audit_logs: %v", err)
	}
	for _, secret := range []string{"sec_live_123", "AIzaSyDummyKeyValue1234567890", "mysecrettokenvalue"} {
		if strings.Contains(storedDetails, secret) {
			t.Fatalf("user_activity_audit_logs leaked unmasked secret %q: %s", secret, storedDetails)
		}
	}

	// Also insert a legacy unmasked row directly and verify QueryAuditLogs/QueryUserActivityLogs mask on read
	_, err = db.Exec(`
		INSERT INTO audit_logs (table_name, "tableName", row_id, action, user_id, before_json, after_json, metadata)
		VALUES ('users', 'users', 'u1', 'UPDATE', 'admin', '{}', '{"passwordHash":"$2a$10$legacybcrypthash","totp_secret":"LEGACY32"}', '')
	`)
	if err != nil {
		t.Fatalf("insert legacy audit_logs row: %v", err)
	}

	rows, err := svc.QueryAuditLogs("users", "", 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("QueryAuditLogs failed: len=%d err=%v", len(rows), err)
	}
	if strings.Contains(rows[0].AfterJSON, "legacybcrypthash") || strings.Contains(rows[0].AfterJSON, "LEGACY32") {
		t.Fatalf("QueryAuditLogs failed to mask legacy secret: %s", rows[0].AfterJSON)
	}
}
