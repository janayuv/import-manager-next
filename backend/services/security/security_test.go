package security_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	appcrypto "github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

func setupSecurityDB(t *testing.T, recoveryMode bool) (*security.Service, *connection.Manager, *audit.Service) {
	t.Helper()
	mgr, err := connection.OpenEncrypted(filepath.Join(t.TempDir(), "sec.db"), "sec-test-key-001")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if _, err := migrations.Run(context.Background(), mgr.DB(), "1.0.0", nil); err != nil {
		_ = mgr.Close()
		t.Fatalf("run migrations: %v", err)
	}
	aud := audit.NewService(mgr.DB())
	return security.NewService(mgr.DB(), recoveryMode, aud), mgr, aud
}

func TestRBACMatrix25PermissionsAndAliases(t *testing.T) {
	if len(security.AllPermissions) != 25 {
		t.Fatalf("expected 25 canonical permissions, got %d", len(security.AllPermissions))
	}
	matrix := security.GetRoleMatrix()
	if len(matrix) != 4 {
		t.Fatalf("expected 4 roles, got %d", len(matrix))
	}

	if role, ok := security.ParseRole("admin"); !ok || role != security.RoleAdministrator {
		t.Fatalf("expected admin -> administrator")
	}
	if role, ok := security.ParseRole("db_manager"); !ok || role != security.RoleManager {
		t.Fatalf("expected db_manager -> manager")
	}
	if !security.RoleHasPermission(security.RoleAdministrator, security.PermRoleWrite) {
		t.Fatalf("administrator should have role.write")
	}
	if security.RoleHasPermission(security.RoleManager, security.PermRoleWrite) {
		t.Fatalf("manager must NOT have role.write")
	}
	if !security.RoleHasPermission(security.RoleOperator, security.PermDataWrite) || security.RoleHasPermission(security.RoleOperator, security.PermDataDelete) {
		t.Fatalf("operator permission mismatch")
	}
	if !security.RoleHasPermission(security.RoleViewer, security.PermDataRead) || security.RoleHasPermission(security.RoleViewer, security.PermDataWrite) {
		t.Fatalf("viewer permission mismatch")
	}
}

func TestAuthSetupLockoutPasswordHistoryAndRecovery(t *testing.T) {
	svc, mgr, aud := setupSecurityDB(t, false)
	defer mgr.Close()

	st, err := svc.GetAuthSetupStatus()
	if err != nil || !st.NeedsSetup {
		t.Fatalf("expected NeedsSetup=true initially, got %+v err=%v", st, err)
	}

	pass1 := "Init!Pass#2026"
	sess, err := svc.CompleteAdminSetup("Jana", pass1)
	if err != nil {
		t.Fatalf("CompleteAdminSetup failed: %v", err)
	}
	if sess.Username != "Jana" || sess.Role != "administrator" || len(sess.Permissions) != 25 {
		t.Fatalf("unexpected setup session: %+v", sess)
	}

	if err := svc.Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}

	// Trigger 5 failed attempts -> account lock.
	for i := 0; i < 5; i++ {
		if _, err := svc.Authenticate("Jana", "Wrong!Pass1", false); err == nil {
			t.Fatalf("expected failure on attempt %d", i+1)
		}
	}
	if _, err := svc.Authenticate("Jana", pass1, false); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("expected lockout block even with correct password, got %v", err)
	}

	// Recovery commands must refuse execution when recoveryMode=false.
	if err := svc.RecoveryClearLockout("Jana"); err == nil || !strings.Contains(err.Error(), "not active") {
		t.Fatalf("expected recovery refusal when flag off, got %v", err)
	}

	// Simulate reopening app in --recovery mode against same DB.
	svcRec := security.NewService(mgr.DB(), true, aud)
	if !svcRec.IsRecoveryModeActive() {
		t.Fatalf("expected recovery mode active")
	}
	if err := svcRec.RecoveryClearLockout("Jana"); err != nil {
		t.Fatalf("RecoveryClearLockout failed: %v", err)
	}

	// Password change + history enforcement.
	if _, err := svc.Authenticate("Jana", pass1, true); err != nil {
		t.Fatalf("Authenticate after recovery clear failed: %v", err)
	}
	if err := svc.ChangePassword(pass1, pass1); err == nil || !strings.Contains(err.Error(), "last 5 passwords") {
		t.Fatalf("expected password history rejection, got %v", err)
	}
	pass2 := "Next!Pass#2027"
	if err := svc.ChangePassword(pass1, pass2); err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	if err := svc.ChangePassword(pass2, pass1); err == nil || !strings.Contains(err.Error(), "last 5 passwords") {
		t.Fatalf("expected historical password rejection for pass1, got %v", err)
	}

	// Update security policy settings and confirm audit + version bump.
	updated, err := svc.UpdateSecuritySettings(security.SecuritySettings{
		IdleTimeoutMinutes:     15,
		LockoutThreshold:       3,
		LockoutWindowMinutes:   10,
		LockoutDurationMinutes: 20,
		PasswordHistoryDepth:   8,
	})
	if err != nil || updated.PolicyVersion != 1 || updated.PasswordHistoryDepth != 8 {
		t.Fatalf("UpdateSecuritySettings failed: %+v err=%v", updated, err)
	}

	logs, err := svc.GetRecentAuthEvents(20)
	if err != nil || len(logs) == 0 {
		t.Fatalf("expected auth audit events, got %d err=%v", len(logs), err)
	}
}

func TestLegacyBcryptAutoRehashesToArgon2idOnLogin(t *testing.T) {
	svc, mgr, _ := setupSecurityDB(t, false)
	defer mgr.Close()

	pass := "Legacy!Pass#1"
	bc, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	if _, err := mgr.DB().Exec(`
		INSERT INTO app_settings (key, value) VALUES ('auth.admin_username', 'Jana'), ('auth.admin_password_hash', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(bc),
	); err != nil {
		t.Fatalf("seed legacy bcrypt: %v", err)
	}

	if _, err := svc.Authenticate("Jana", pass, false); err != nil {
		t.Fatalf("login with legacy bcrypt failed: %v", err)
	}

	var storedHash string
	if err := mgr.DB().QueryRow(`SELECT value FROM app_settings WHERE key='auth.admin_password_hash'`).Scan(&storedHash); err != nil {
		t.Fatalf("read upgraded hash: %v", err)
	}
	if !strings.HasPrefix(storedHash, "$argon2id$v=19$") {
		t.Fatalf("expected transparent upgrade to Argon2id, got %s", storedHash)
	}
}

func TestTOTPEnrollmentVerificationFirstResetAndRecoveryGate(t *testing.T) {
	svc, mgr, aud := setupSecurityDB(t, false)
	defer mgr.Close()

	baseNow := time.Date(2026, 12, 8, 15, 0, 10, 0, time.UTC)
	curNow := baseNow
	svc.SetClock(func() time.Time { return curNow })

	pass1 := "Init!Pass#2026"
	sess1, err := svc.CompleteAdminSetup("Jana", pass1)
	if err != nil {
		t.Fatalf("CompleteAdminSetup: %v", err)
	}

	// 1. BeginTOTPSetup requires current password
	if _, err := svc.BeginTOTPSetup("Wrong!Pass#1"); err == nil {
		t.Fatalf("expected BeginTOTPSetup to reject wrong current password")
	}

	beginRes, err := svc.BeginTOTPSetup(pass1)
	if err != nil {
		t.Fatalf("BeginTOTPSetup failed: %v", err)
	}
	if beginRes.Secret == "" || !strings.HasPrefix(beginRes.OTPAuthURL, "otpauth://totp/") {
		t.Fatalf("unexpected BeginTOTPSetup result: %+v", beginRes)
	}

	// 2. Different session cannot confirm pending TOTP setup
	_ = svc.Logout()
	if _, err := svc.Authenticate("Jana", pass1, false); err != nil {
		t.Fatalf("re-auth: %v", err)
	}
	codeAtStart, err := appcrypto.GenerateTOTPCode(beginRes.Secret, curNow)
	if err != nil {
		t.Fatalf("GenerateTOTPCode: %v", err)
	}
	if _, err := svc.ConfirmTOTPSetup(codeAtStart); err == nil {
		t.Fatalf("expected ConfirmTOTPSetup from different session to fail (session1=%s)", sess1.SessionID)
	}

	// 3. Pending setup expires after 10 minutes
	beginRes2, err := svc.BeginTOTPSetup(pass1)
	if err != nil {
		t.Fatalf("BeginTOTPSetup 2: %v", err)
	}
	curNow = curNow.Add(11 * time.Minute)
	expiredCode, _ := appcrypto.GenerateTOTPCode(beginRes2.Secret, curNow)
	if _, err := svc.ConfirmTOTPSetup(expiredCode); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expected expired setup error, got %v", err)
	}

	// 4. Fresh setup succeeds and returns 8 one-time recovery codes
	beginRes3, err := svc.BeginTOTPSetup(pass1)
	if err != nil {
		t.Fatalf("BeginTOTPSetup 3: %v", err)
	}
	enrollCode, _ := appcrypto.GenerateTOTPCode(beginRes3.Secret, curNow)
	recoveryCodes, err := svc.ConfirmTOTPSetup(enrollCode)
	if err != nil {
		t.Fatalf("ConfirmTOTPSetup failed: %v", err)
	}
	if len(recoveryCodes) != 8 {
		t.Fatalf("expected 8 recovery codes, got %d", len(recoveryCodes))
	}

	st, err := svc.GetAuthSetupStatus()
	if err != nil || !st.TOTPEnabled {
		t.Fatalf("expected TOTPEnabled=true, got %+v err=%v", st, err)
	}
	totpSt, err := svc.GetTOTPStatus()
	if err != nil || !totpSt.Enabled || totpSt.RemainingRecoveryCodes != 8 {
		t.Fatalf("unexpected TOTPStatus: %+v err=%v", totpSt, err)
	}

	// Logout so reset is tested unauthenticated from login screen
	_ = svc.Logout()

	// 5. Enrollment code cannot be replayed immediately at the same step
	if err := svc.ResetPasswordWithRecovery(enrollCode, "BrandNew!Pass1"); err == nil {
		t.Fatalf("expected enrollment code replay in same step to be rejected")
	}

	// 6. CRITICAL ORACLE FIX: Wrong code + reused password MUST return identical generic error as wrong code + new password
	curNow = curNow.Add(35 * time.Second)
	errWrongWithReused := svc.ResetPasswordWithRecovery("999999", pass1)
	errWrongWithFresh := svc.ResetPasswordWithRecovery("999999", "CompletelyFresh!Pass9")
	if errWrongWithReused == nil || errWrongWithFresh == nil {
		t.Fatalf("expected errors for wrong code")
	}
	if strings.Contains(strings.ToLower(errWrongWithReused.Error()), "history") ||
		strings.Contains(strings.ToLower(errWrongWithReused.Error()), "reuse") {
		t.Fatalf("wrong code leaked password history oracle: %v", errWrongWithReused)
	}
	if !strings.Contains(errWrongWithReused.Error(), "invalid authenticator or recovery code") ||
		!strings.Contains(errWrongWithFresh.Error(), "invalid authenticator or recovery code") {
		t.Fatalf("expected identical generic error, got reused=%v fresh=%v", errWrongWithReused, errWrongWithFresh)
	}

	// 7. Valid recovery code + weak/reused password must fail WITHOUT consuming the recovery code
	if err := svc.ResetPasswordWithRecovery(recoveryCodes[0], pass1); err == nil || !strings.Contains(err.Error(), "last 5 passwords") {
		t.Fatalf("expected password history rejection for valid code + reused pass, got %v", err)
	}

	// 8. Lock login account first, then reset via that same recovery code -> succeeds & clears login lockout
	for i := 0; i < 5; i++ {
		_, _ = svc.Authenticate("Jana", "Bad!Pass999", false)
	}
	if _, err := svc.Authenticate("Jana", pass1, false); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("expected login lockout before recovery reset, got %v", err)
	}

	pass2 := "Reset!Pass#2027"
	if err := svc.ResetPasswordWithRecovery(recoveryCodes[0], pass2); err != nil {
		t.Fatalf("ResetPasswordWithRecovery with recovery code failed: %v", err)
	}
	if _, err := svc.Authenticate("Jana", pass2, false); err != nil {
		t.Fatalf("expected login after reset to succeed and login lockout cleared, got %v", err)
	}
	totpAfterUsed, _ := svc.GetTOTPStatus()
	if totpAfterUsed.RemainingRecoveryCodes != 7 {
		t.Fatalf("expected 7 remaining recovery codes, got %d", totpAfterUsed.RemainingRecoveryCodes)
	}
	_ = svc.Logout()

	// Consumed recovery code cannot be reused
	if err := svc.ResetPasswordWithRecovery(recoveryCodes[0], "Another!Pass#2028"); err == nil {
		t.Fatalf("expected consumed recovery code to be rejected")
	}

	// 9. --recovery mode MUST also require TOTP/recovery code when TOTP is enabled
	svcRec := security.NewService(mgr.DB(), true, aud)
	svcRec.SetClock(func() time.Time { return curNow })
	if err := svcRec.RecoverySetAdminPassword("Bypass!Pass#1", ""); err == nil {
		t.Fatalf("expected --recovery RecoverySetAdminPassword without code to fail when TOTP is enabled")
	}
	curNow = curNow.Add(35 * time.Second)
	recTOTPCode, _ := appcrypto.GenerateTOTPCode(beginRes3.Secret, curNow)
	pass3 := "Recovery!Pass#2028"
	if err := svcRec.RecoverySetAdminPassword(pass3, recTOTPCode); err != nil {
		t.Fatalf("expected --recovery RecoverySetAdminPassword with valid TOTP code to succeed, got %v", err)
	}

	// 10. Reset lockout throttling (5 misses lock totp_reset:Jana, labeled separately in dashboard & GetAllLockoutStatuses)
	for i := 0; i < 5; i++ {
		_ = svc.ResetPasswordWithRecovery("000000", "Valid!Pass#9999")
	}
	curNow = curNow.Add(35 * time.Second)
	validCodeNow, _ := appcrypto.GenerateTOTPCode(beginRes3.Secret, curNow)
	if err := svc.ResetPasswordWithRecovery(validCodeNow, "Valid!Pass#9999"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("expected totp_reset lockout to block even valid code, got %v", err)
	}

	if _, err := svc.Authenticate("Jana", pass3, false); err != nil {
		t.Fatalf("Authenticate with pass3: %v", err)
	}
	metrics, err := svc.GetSecurityDashboardMetrics()
	if err != nil {
		t.Fatalf("GetSecurityDashboardMetrics: %v", err)
	}
	if metrics.LockedAccounts != 0 || metrics.ResetLockedAccounts != 1 {
		t.Fatalf("expected LockedAccounts=0 and ResetLockedAccounts=1, got %+v", metrics)
	}
	labeled, err := svc.GetAllLockoutStatuses()
	if err != nil || len(labeled) < 2 {
		t.Fatalf("expected labeled login and password_reset lockout statuses, got %+v err=%v", labeled, err)
	}

	// 11. Regenerate & Disable require current password
	if _, err := svc.RegenerateRecoveryCodes("Wrong!Pass"); err == nil {
		t.Fatalf("expected RegenerateRecoveryCodes to require current password")
	}
	regen, err := svc.RegenerateRecoveryCodes(pass3)
	if err != nil || len(regen) != 8 {
		t.Fatalf("RegenerateRecoveryCodes failed: len=%d err=%v", len(regen), err)
	}
	if err := svc.DisableTOTP("Wrong!Pass"); err == nil {
		t.Fatalf("expected DisableTOTP to require current password")
	}
	if err := svc.DisableTOTP(pass3); err != nil {
		t.Fatalf("DisableTOTP failed: %v", err)
	}
	stAfterDisable, _ := svc.GetAuthSetupStatus()
	if stAfterDisable.TOTPEnabled {
		t.Fatalf("expected TOTPEnabled=false after DisableTOTP")
	}
}

