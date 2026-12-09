package security_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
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

func TestSessionIdleTimeoutPeekRequireAndBackdatedTouch(t *testing.T) {
	svc, mgr, _ := setupSecurityDB(t, false)
	defer mgr.Close()

	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	curNow := t0
	svc.SetClock(func() time.Time { return curNow })

	pass := "Init!Pass#2026"
	sess, err := svc.CompleteAdminSetup("Jana", pass)
	if err != nil {
		t.Fatalf("CompleteAdminSetup: %v", err)
	}
	if sess.LastActive != t0.Format(time.RFC3339) {
		t.Fatalf("expected initial LastActive=%s, got %s", t0.Format(time.RFC3339), sess.LastActive)
	}

	status, err := svc.GetSessionStatus()
	if err != nil {
		t.Fatalf("GetSessionStatus initial: %v", err)
	}
	if status.IdleTimeoutMinutes != 30 || status.RemainingSeconds != 1800 {
		t.Fatalf("unexpected initial SessionStatus: %+v", status)
	}

	// Advance 10m: GetSessionStatus and RequirePermission must NOT extend lastActive.
	curNow = t0.Add(10 * time.Minute)
	status, err = svc.GetSessionStatus()
	if err != nil {
		t.Fatalf("GetSessionStatus +10m: %v", err)
	}
	if status.Session.LastActive != t0.Format(time.RFC3339) || status.RemainingSeconds != 1200 {
		t.Fatalf("GetSessionStatus mutated lastActive or wrong remaining: %+v", status)
	}
	reqSess, err := svc.RequirePermission(security.PermDataRead)
	if err != nil {
		t.Fatalf("RequirePermission +10m: %v", err)
	}
	if reqSess.LastActive != t0.Format(time.RFC3339) {
		t.Fatalf("RequirePermission mutated lastActive: %s", reqSess.LastActive)
	}

	// Negative idleMs clamps to 0 (sets lastActive = now); idleMs > timeout clamps to timeout (monotonic non-reversal).
	negStatus, err := svc.TouchSession(-5000)
	if err != nil {
		t.Fatalf("TouchSession(-5000): %v", err)
	}
	if negStatus.Session.LastActive != curNow.Format(time.RFC3339) || negStatus.RemainingSeconds != 1800 {
		t.Fatalf("expected negative idleMs to clamp to 0 (lastActive=%s rem=1800), got %+v", curNow.Format(time.RFC3339), negStatus)
	}

	// Reset to a fresh session at t1 to test backdated flush at +29m for activity at +7m (idleMs = 22m).
	_ = svc.Logout()
	t1 := curNow
	if _, err := svc.Authenticate("Jana", pass, false); err != nil {
		t.Fatalf("Authenticate: %v", err)
	}

	curNow = t1.Add(29 * time.Minute)
	// Attempting to backdate beyond timeout (999m) clamps to 30m -> t1 - 1m < t1 -> does not reverse lastActive.
	clampedStatus, err := svc.TouchSession(999 * 60 * 1000)
	if err != nil {
		t.Fatalf("TouchSession(999m): %v", err)
	}
	if clampedStatus.Session.LastActive != t1.Format(time.RFC3339) {
		t.Fatalf("expected oversized idleMs not to reverse lastActive, got %s", clampedStatus.Session.LastActive)
	}

	// Flush 22m-old idle activity (active at t1 + 7m) while now is t1 + 29m.
	flushed, err := svc.TouchSession(22 * 60 * 1000)
	if err != nil {
		t.Fatalf("TouchSession(22m): %v", err)
	}
	expectedActive := t1.Add(7 * time.Minute).Format(time.RFC3339)
	if flushed.Session.LastActive != expectedActive || flushed.RemainingSeconds != 480 {
		t.Fatalf("expected backdated LastActive=%s RemainingSeconds=480, got %+v", expectedActive, flushed)
	}

	// An older activity timestamp (28m idle = t1 + 1m) must not reverse t1 + 7m.
	nonRev, err := svc.TouchSession(28 * 60 * 1000)
	if err != nil {
		t.Fatalf("TouchSession(28m): %v", err)
	}
	if nonRev.Session.LastActive != expectedActive || nonRev.RemainingSeconds != 480 {
		t.Fatalf("expected non-reversal of lastActive, got %+v", nonRev)
	}

	// Must expire at t1 + 7m + 30m (not stretched to t1 + 29m + 30m).
	curNow = t1.Add(37*time.Minute + time.Second)
	_, err = svc.GetSessionStatus()
	var authErr *security.AuthError
	if !errors.As(err, &authErr) || authErr.Code != security.AuthErrorCode || authErr.Reason != security.ReasonIdleTimeout {
		t.Fatalf("expected AuthError(UNAUTHENTICATED, IDLE_TIMEOUT), got %v", err)
	}
	if !errors.Is(err, security.ErrUnauthenticated) {
		t.Fatalf("expected errors.Is(err, ErrUnauthenticated) == true, got false")
	}

	// TouchSession(0) on an already idle-expired session must also fail with IDLE_TIMEOUT.
	_ = svc.Logout()
	t2 := curNow
	if _, err := svc.Authenticate("Jana", pass, false); err != nil {
		t.Fatalf("Authenticate t2: %v", err)
	}
	curNow = t2.Add(31 * time.Minute)
	_, err = svc.TouchSession(0)
	var touchAuthErr *security.AuthError
	if !errors.As(err, &touchAuthErr) || touchAuthErr.Reason != security.ReasonIdleTimeout || !errors.Is(err, security.ErrUnauthenticated) {
		t.Fatalf("expected TouchSession after expiry to return IDLE_TIMEOUT wrapping ErrUnauthenticated, got %v", err)
	}
}

func TestConcurrentExpiryAuditsOnceWithAccurateExpiredAt(t *testing.T) {
	svc, mgr, _ := setupSecurityDB(t, false)
	defer mgr.Close()

	t0 := time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC)
	curNow := t0
	svc.SetClock(func() time.Time { return curNow })

	pass := "Init!Pass#2026"
	if _, err := svc.CompleteAdminSetup("Jana", pass); err != nil {
		t.Fatalf("CompleteAdminSetup: %v", err)
	}

	// Jump past 30m idle timeout (lastActive + 30m = t0 + 30m, while now = t0 + 45m).
	curNow = t0.Add(45 * time.Minute)

	const workers = 12
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, errs[idx] = svc.RequirePermission(security.PermDataRead)
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		var authErr *security.AuthError
		if !errors.As(err, &authErr) || authErr.Reason != security.ReasonIdleTimeout || !errors.Is(err, security.ErrUnauthenticated) {
			t.Fatalf("worker %d expected IDLE_TIMEOUT, got %v", i, err)
		}
	}

	// Re-authenticate to inspect audit log via GetRecentAuthEvents.
	if _, err := svc.Authenticate("Jana", pass, false); err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	events, err := svc.GetRecentAuthEvents(50)
	if err != nil {
		t.Fatalf("GetRecentAuthEvents: %v", err)
	}

	var timeoutEvents []map[string]any
	for _, ev := range events {
		if ev.ActionName == "SESSION_IDLE_TIMEOUT" {
			var details map[string]any
			if uErr := json.Unmarshal([]byte(ev.DetailsJSON), &details); uErr != nil {
				t.Fatalf("unmarshal detailsJson: %v", uErr)
			}
			timeoutEvents = append(timeoutEvents, details)
		}
	}
	if len(timeoutEvents) != 1 {
		t.Fatalf("expected exactly 1 SESSION_IDLE_TIMEOUT audit event, got %d (%+v)", len(timeoutEvents), timeoutEvents)
	}
	wantExpiredAt := t0.Add(30 * time.Minute).Format(time.RFC3339)
	if got := timeoutEvents[0]["expiredAt"]; got != wantExpiredAt {
		t.Fatalf("expected expiredAt=%s (lastActive + timeout), got %v", wantExpiredAt, got)
	}
}

func TestTerminateActiveSessionYieldsSessionRevoked(t *testing.T) {
	svc, mgr, _ := setupSecurityDB(t, false)
	defer mgr.Close()

	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return t0 })

	pass := "Init!Pass#2026"
	sess, err := svc.CompleteAdminSetup("Jana", pass)
	if err != nil {
		t.Fatalf("CompleteAdminSetup: %v", err)
	}

	if err := svc.TerminateSessionForAdmin(sess.SessionID); err != nil {
		t.Fatalf("TerminateSessionForAdmin: %v", err)
	}

	_, err = svc.GetSessionStatus()
	var authErr *security.AuthError
	if !errors.As(err, &authErr) || authErr.Reason != security.ReasonSessionRevoked || !errors.Is(err, security.ErrUnauthenticated) {
		t.Fatalf("expected SESSION_REVOKED from GetSessionStatus, got %v", err)
	}

	_, err = svc.RequirePermission(security.PermDataRead)
	authErr = nil
	if !errors.As(err, &authErr) || authErr.Reason != security.ReasonSessionRevoked {
		t.Fatalf("expected SESSION_REVOKED from RequirePermission, got %v", err)
	}

	// LogoutWithReason clears revocation state back to NOT_AUTHENTICATED.
	if err := svc.LogoutWithReason("revoked_ack"); err != nil {
		t.Fatalf("LogoutWithReason: %v", err)
	}
	_, err = svc.GetSessionStatus()
	authErr = nil
	if !errors.As(err, &authErr) || authErr.Reason != security.ReasonNotAuthenticated {
		t.Fatalf("expected NOT_AUTHENTICATED after LogoutWithReason, got %v", err)
	}

	// A new Authenticate also clears any prior revocation state.
	sess2, err := svc.Authenticate("Jana", pass, false)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if err := svc.TerminateSessionForAdmin(sess2.SessionID); err != nil {
		t.Fatalf("TerminateSessionForAdmin 2: %v", err)
	}
	if _, err := svc.Authenticate("Jana", pass, false); err != nil {
		t.Fatalf("Authenticate after terminate: %v", err)
	}
	if _, err := svc.GetSessionStatus(); err != nil {
		t.Fatalf("expected active session after Authenticate, got %v", err)
	}
}

func TestAdminShorteningIdleTimeoutUpdatesActiveAndExpiresIdle(t *testing.T) {
	svc, mgr, _ := setupSecurityDB(t, false)
	defer mgr.Close()

	t0 := time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC)
	curNow := t0
	svc.SetClock(func() time.Time { return curNow })

	pass := "Init!Pass#2026"
	if _, err := svc.CompleteAdminSetup("Jana", pass); err != nil {
		t.Fatalf("CompleteAdminSetup: %v", err)
	}

	// Advance 5 minutes under default 30m policy, then shorten idleTimeoutMinutes to 1.
	curNow = t0.Add(5 * time.Minute)
	updated, err := svc.UpdateSecuritySettings(security.SecuritySettings{
		IdleTimeoutMinutes:     1,
		LockoutThreshold:       5,
		LockoutWindowMinutes:   15,
		LockoutDurationMinutes: 30,
		PasswordHistoryDepth:   5,
	})
	if err != nil || updated.IdleTimeoutMinutes != 1 {
		t.Fatalf("UpdateSecuritySettings failed: %+v err=%v", updated, err)
	}

	// Saving admin session stays active with lastActive updated to curNow.
	st, err := svc.GetSessionStatus()
	if err != nil {
		t.Fatalf("expected saving admin session to remain active, got %v", err)
	}
	if st.IdleTimeoutMinutes != 1 || st.RemainingSeconds != 60 || st.Session.LastActive != curNow.Format(time.RFC3339) {
		t.Fatalf("unexpected SessionStatus after shortening timeout: %+v", st)
	}

	// A session idle for 5 minutes when policy is 1 minute expires immediately on GetSessionStatus.
	curNow = curNow.Add(5 * time.Minute)
	_, err = svc.GetSessionStatus()
	var authErr *security.AuthError
	if !errors.As(err, &authErr) || authErr.Reason != security.ReasonIdleTimeout {
		t.Fatalf("expected immediate IDLE_TIMEOUT for 5m-idle session under 1m policy, got %v", err)
	}
}

func TestGetMySessionNonMutatingLogoutWithReasonTTLExpiryAndListActive(t *testing.T) {
	svc, mgr, _ := setupSecurityDB(t, false)
	defer mgr.Close()

	t0 := time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)
	curNow := t0
	svc.SetClock(func() time.Time { return curNow })

	pass := "Init!Pass#2026"
	if _, err := svc.CompleteAdminSetup("Jana", pass); err != nil {
		t.Fatalf("CompleteAdminSetup: %v", err)
	}

	// GetMySession must not extend lastActive.
	curNow = t0.Add(15 * time.Minute)
	mySess, err := svc.GetMySession()
	if err != nil {
		t.Fatalf("GetMySession: %v", err)
	}
	if mySess.LastActive != t0.Format(time.RFC3339) {
		t.Fatalf("expected GetMySession not to mutate LastActive (%s), got %s", t0.Format(time.RFC3339), mySess.LastActive)
	}

	// LogoutWithReason("idle_timeout") records SESSION_IDLE_TIMEOUT with reason metadata.
	if err := svc.LogoutWithReason("idle_timeout"); err != nil {
		t.Fatalf("LogoutWithReason: %v", err)
	}

	// Logout() delegates to user_logout.
	if _, err := svc.Authenticate("Jana", pass, false); err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if err := svc.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}

	// TTL expiry yields SESSION_EXPIRED even if TouchSession kept lastActive recent.
	t1 := curNow
	if _, err := svc.Authenticate("Jana", pass, false); err != nil {
		t.Fatalf("Authenticate 2: %v", err)
	}
	for i := 0; i < 28; i++ {
		curNow = curNow.Add(25 * time.Minute)
		if _, err := svc.TouchSession(0); err != nil {
			t.Fatalf("TouchSession step %d before TTL: %v", i, err)
		}
	}
	// Now at t1 + 11h40m with lastActive == t1 + 11h40m; +21m crosses 12h TTL while staying within 30m idle timeout.
	curNow = t1.Add(12*time.Hour + time.Second)
	_, err = svc.GetSessionStatus()
	var authErr *security.AuthError
	if !errors.As(err, &authErr) || authErr.Reason != security.ReasonSessionExpired {
		t.Fatalf("expected SESSION_EXPIRED after 12h TTL, got %v", err)
	}

	// Verify audit entries for LogoutWithReason and Logout.
	if _, err := svc.Authenticate("Jana", pass, false); err != nil {
		t.Fatalf("Authenticate 3: %v", err)
	}
	events, err := svc.GetRecentAuthEvents(50)
	if err != nil {
		t.Fatalf("GetRecentAuthEvents: %v", err)
	}
	foundIdleLogout := false
	foundUserLogout := false
	foundTTLExpired := false
	for _, ev := range events {
		if ev.ActionName == "SESSION_IDLE_TIMEOUT" && strings.Contains(ev.DetailsJSON, `"idle_timeout"`) {
			foundIdleLogout = true
		}
		if ev.ActionName == "LOGOUT" && strings.Contains(ev.DetailsJSON, `"user_logout"`) {
			foundUserLogout = true
		}
		if ev.ActionName == "SESSION_EXPIRED" && strings.Contains(ev.DetailsJSON, t1.Add(12*time.Hour).Format(time.RFC3339)) {
			foundTTLExpired = true
		}
	}
	if !foundIdleLogout || !foundUserLogout || !foundTTLExpired {
		t.Fatalf("missing expected audit events: idleLogout=%v userLogout=%v ttlExpired=%v", foundIdleLogout, foundUserLogout, foundTTLExpired)
	}

	// ListActive(0) normalizes <= 0 to DefaultIdleTimeoutMins (30m).
	if _, err := mgr.DB().Exec(`INSERT INTO app_settings (key, value) VALUES ('auth.idle_timeout_minutes', '0') ON CONFLICT(key) DO UPDATE SET value = '0'`); err != nil {
		t.Fatalf("set idle timeout 0: %v", err)
	}
	curNow = curNow.Add(29 * time.Minute)
	active, err := svc.GetActiveSessions()
	if err != nil || len(active) != 1 {
		t.Fatalf("expected 1 active session at 29m with normalized default 30m, got %d err=%v", len(active), err)
	}
	curNow = curNow.Add(2 * time.Minute)
	if _, err := svc.GetActiveSessions(); err == nil {
		t.Fatalf("expected session expired at 31m under normalized 30m default")
	}
}



