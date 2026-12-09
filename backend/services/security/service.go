package security

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	appcrypto "github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/services/audit"
)

const (
	settingAdminUsername     = "auth.admin_username"
	settingAdminPasswordHash = "auth.admin_password_hash"
	settingIdleTimeoutMins   = "auth.idle_timeout_minutes"
	settingLockoutThreshold  = "auth.lockout_threshold"
	settingLockoutWindowMins = "auth.lockout_window_minutes"
	settingLockoutDurMins    = "auth.lockout_duration_minutes"
	settingPasswordHistDepth = "auth.password_history_depth"
	settingPolicyVersion     = "security.policy_version"

	settingTOTPEnabled       = "auth.totp_enabled"
	settingTOTPSecret        = "auth.totp_secret"
	settingTOTPConfirmedAt   = "auth.totp_confirmed_at"
	settingTOTPLastUsedStep  = "auth.totp_last_used_step"
	settingTOTPRecoveryCodes = "auth.totp_recovery_codes"

	totpPendingTTL         = 10 * time.Minute
	totpResetLockoutPrefix = "totp_reset:"

	MinPasswordHistoryDepth = 1
	MaxPasswordHistoryDepth = 24
)

// AuthSetupStatus indicates whether the initial desktop administrator account has been configured.
type AuthSetupStatus struct {
	NeedsSetup    bool   `json:"needsSetup"`
	AdminUsername string `json:"adminUsername,omitempty"`
	RecoveryMode  bool   `json:"recoveryMode"`
	TOTPEnabled   bool   `json:"totpEnabled"`
}

// TOTPSetupBeginResult carries the newly generated secret and otpauth URI for offline QR enrollment.
type TOTPSetupBeginResult struct {
	Secret     string `json:"secret"`
	OTPAuthURL string `json:"otpauthUrl"`
	ExpiresAt  string `json:"expiresAt"`
}

// TOTPStatus describes whether Google Authenticator recovery is active and how many backup codes remain.
type TOTPStatus struct {
	Enabled                bool   `json:"enabled"`
	ConfirmedAt            string `json:"confirmedAt,omitempty"`
	RemainingRecoveryCodes int    `json:"remainingRecoveryCodes"`
}

// LabeledLockoutStatus pairs a lockout record with a human-readable scope label for Security Center.
type LabeledLockoutStatus struct {
	Scope  string        `json:"scope"`
	Label  string        `json:"label"`
	Status LockoutStatus `json:"status"`
}

// SecuritySettings mirrors configurable authentication, lockout, and password hygiene policy.
type SecuritySettings struct {
	IdleTimeoutMinutes     int `json:"idleTimeoutMinutes"`
	LockoutThreshold       int `json:"lockoutThreshold"`
	LockoutWindowMinutes   int `json:"lockoutWindowMinutes"`
	LockoutDurationMinutes int `json:"lockoutDurationMinutes"`
	PasswordHistoryDepth   int `json:"passwordHistoryDepth"`
	PolicyVersion          int `json:"policyVersion"`
}

// UserRoleRow mirrors a row in user_roles.
type UserRoleRow struct {
	ID          int64  `json:"id"`
	UserID      string `json:"userId"`
	Role        string `json:"role"`
	Permissions string `json:"permissions,omitempty"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
	CreatedBy   string `json:"createdBy,omitempty"`
	UpdatedBy   string `json:"updatedBy,omitempty"`
}

// SecurityDashboardMetrics summarizes current security posture for Security Center.
type SecurityDashboardMetrics struct {
	ActiveSessions      int `json:"activeSessions"`
	LockedAccounts      int `json:"lockedAccounts"`
	ResetLockedAccounts int `json:"resetLockedAccounts"`
	FailedLogins24h     int `json:"failedLogins24h"`
	TotalUsersWithRoles int `json:"totalUsersWithRoles"`
	PolicyVersion       int `json:"policyVersion"`
}

// SecurityTrendPoint represents a daily authentication event count bucket.
type SecurityTrendPoint struct {
	Date           string `json:"date"`
	FailedAttempts int    `json:"failedAttempts"`
	AuthEvents     int    `json:"authEvents"`
}

type pendingTOTPSetup struct {
	sessionID string
	userID    string
	secret    string
	expiresAt time.Time
}

// Service implements authentication, desktop sessions, RBAC, password policy, lockout, and emergency recovery.
type Service struct {
	db           *sql.DB
	recoveryMode bool
	sessions     *SessionStore
	lockout      *LockoutManager
	audit        *audit.Service
	now          func() time.Time
	mu           sync.Mutex
	totpResetMu  sync.Mutex
	pendingTOTP  *pendingTOTPSetup
}

// NewService constructs a SecurityService backed by SQLCipher DB, session store, lockout manager, and audit service.
func NewService(db *sql.DB, recoveryMode bool, auditSvc *audit.Service) *Service {
	return &Service{
		db:           db,
		recoveryMode: recoveryMode,
		sessions:     NewSessionStore(),
		lockout:      NewLockoutManager(db),
		audit:        auditSvc,
		now:          func() time.Time { return time.Now().UTC() },
	}
}

// SetClock overrides the clock used for TOTP, setup TTL, session expiry, and lockouts (primarily for tests).
func (s *Service) SetClock(now func() time.Time) {
	if now == nil {
		return
	}
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
	if s.sessions != nil {
		s.sessions.now = now
	}
	if s.lockout != nil {
		s.lockout.now = now
	}
}

func (s *Service) currentTime() time.Time {
	s.mu.Lock()
	fn := s.now
	s.mu.Unlock()
	if fn != nil {
		return fn().UTC()
	}
	return time.Now().UTC()
}

// SetDB rebinds the service and its lockout manager to an active database handle without dropping active user sessions.
func (s *Service) SetDB(db *sql.DB) {
	s.db = db
	lm := NewLockoutManager(db)
	s.mu.Lock()
	if s.now != nil {
		lm.now = s.now
	}
	s.mu.Unlock()
	s.lockout = lm
}

func (s *Service) idleTimeoutMinutes() int {
	settings, err := s.loadSettingsUnlocked()
	if err != nil {
		return DefaultIdleTimeoutMins
	}
	return effectiveIdleTimeout(settings.IdleTimeoutMinutes)
}

func (s *Service) recordExpiryAudit(notice *ExpiredSessionNotice, idleTimeoutMins int) {
	if notice == nil || s.audit == nil {
		return
	}
	action := "SESSION_IDLE_TIMEOUT"
	if notice.Reason == ReasonSessionExpired {
		action = "SESSION_EXPIRED"
	}
	_ = s.audit.RecordUserActivity(notice.UserID, action, "session", notice.SessionID, "EXPIRED", "SECURITY", map[string]any{
		"expiredAt":          notice.ExpiredAt.UTC().Format(time.RFC3339),
		"idleTimeoutMinutes": effectiveIdleTimeout(idleTimeoutMins),
	})
}

// RequirePermission validates an active desktop session and checks canonical permission authorization
// without extending the session's idle timestamp.
// Backend services must always use this helper rather than trusting client-supplied role parameters.
func (s *Service) RequirePermission(perm string) (SessionInfo, error) {
	idle := s.idleTimeoutMinutes()
	sess, notice, err := s.sessions.RequirePermission(perm, idle)
	if notice != nil {
		s.recordExpiryAudit(notice, idle)
	}
	return sess, err
}

// RequireAnyPermission enforces that the active desktop session holds at least one of the listed permissions.
func (s *Service) RequireAnyPermission(perms ...string) (SessionInfo, error) {
	var lastErr error
	for _, p := range perms {
		sess, err := s.RequirePermission(p)
		if err == nil {
			return sess, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return SessionInfo{}, lastErr
	}
	return SessionInfo{}, errors.New("permission denied")
}

// GetAuthSetupStatus reports whether an initial administrator password is configured.
func (s *Service) GetAuthSetupStatus() (AuthSetupStatus, error) {
	username := s.readSetting(settingAdminUsername, "")
	hash := s.readSetting(settingAdminPasswordHash, "")
	return AuthSetupStatus{
		NeedsSetup:    hash == "",
		AdminUsername: username,
		RecoveryMode:  s.recoveryMode,
		TOTPEnabled:   s.isTOTPEnabled(),
	}, nil
}

// CompleteAdminSetup creates the initial administrator account if not yet configured and signs them in.
func (s *Service) CompleteAdminSetup(username, password string) (SessionInfo, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return SessionInfo{}, errors.New("username is required")
	}
	if existingHash := s.readSetting(settingAdminPasswordHash, ""); existingHash != "" {
		return SessionInfo{}, errors.New("administrator account is already configured")
	}
	if err := appcrypto.ValidatePasswordComplexity(password); err != nil {
		return SessionInfo{}, err
	}
	hash, err := appcrypto.HashPassword(password)
	if err != nil {
		return SessionInfo{}, err
	}

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if err := upsertSettingTx(tx, settingAdminUsername, username); err != nil {
			return err
		}
		if err := upsertSettingTx(tx, settingAdminPasswordHash, hash); err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO auth_password_history (user_id, password_hash, algorithm)
			VALUES (?, ?, 'argon2id')`, username, hash,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO user_roles (user_id, role, created_by, updated_by)
			VALUES (?, 'administrator', 'system', 'system')
			ON CONFLICT(user_id) DO UPDATE SET role = 'administrator', updated_by = 'system', updated_at = CURRENT_TIMESTAMP`,
			username,
		); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return SessionInfo{}, fmt.Errorf("persist admin setup: %w", err)
	}

	sess := s.sessions.Create(username, username, RoleAdministrator, false)
	_ = s.audit.RecordUserActivity(username, "COMPLETE_ADMIN_SETUP", "user", username, "SUCCESS", "SECURITY", map[string]any{"role": "administrator"})
	return sess, nil
}

// VerifyCredentials validates username + password using Argon2id (or legacy bcrypt with transparent upgrade)
// and updates sliding-window lockout state without creating or mutating the active desktop session.
func (s *Service) VerifyCredentials(username, password string) (string, Role, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return "", "", errors.New("username and password are required")
	}

	settings, err := s.loadSettingsUnlocked()
	if err != nil {
		return "", "", err
	}

	adminUser := s.readSetting(settingAdminUsername, "")
	adminHash := s.readSetting(settingAdminPasswordHash, "")
	if adminHash == "" {
		return "", "", errors.New("administrator account is not configured; complete setup first")
	}

	// Single-user desktop identity check (case-insensitive username match against configured admin).
	targetUser := adminUser
	if targetUser == "" {
		targetUser = username
	}

	lockStatus, err := s.lockout.GetStatus(targetUser, settings.LockoutThreshold)
	if err != nil {
		return "", "", err
	}
	if lockStatus.IsLocked {
		_ = s.audit.RecordUserActivity(username, "LOGIN_BLOCKED_LOCKED", "session", targetUser, "DENIED", "WARNING", map[string]any{
			"lockedUntil": lockStatus.LockedUntil,
		})
		return "", "", fmt.Errorf("account is locked until %s (%ds remaining)", lockStatus.LockedUntil, lockStatus.RemainingSecs)
	}

	userMatches := strings.EqualFold(username, targetUser)
	passMatches := false
	needsRehash := false
	if userMatches {
		passMatches, needsRehash, err = appcrypto.VerifyPassword(password, adminHash)
		if err != nil {
			return "", "", err
		}
	}

	if !userMatches || !passMatches {
		reason := "invalid_password"
		if !userMatches {
			reason = "unknown_username"
		}
		afterLock, recErr := s.lockout.RecordFailure(
			targetUser,
			reason,
			"desktop_login",
			settings.LockoutThreshold,
			settings.LockoutWindowMinutes,
			settings.LockoutDurationMinutes,
		)
		if recErr != nil {
			return "", "", recErr
		}
		_ = s.audit.RecordUserActivity(username, "LOGIN_FAILED", "session", targetUser, "FAILURE", "WARNING", map[string]any{
			"reason":       reason,
			"failureCount": afterLock.FailureCount,
			"isLocked":     afterLock.IsLocked,
		})
		if afterLock.IsLocked {
			return "", "", fmt.Errorf("invalid credentials; account locked until %s", afterLock.LockedUntil)
		}
		rem := settings.LockoutThreshold - afterLock.FailureCount
		if rem < 0 {
			rem = 0
		}
		return "", "", fmt.Errorf("invalid username or password (%d attempts remaining before lockout)", rem)
	}

	// Successful authentication: clear lockout counters and transparently rehash legacy bcrypt -> Argon2id.
	_ = s.lockout.Clear(targetUser)
	if needsRehash {
		if newHash, hErr := appcrypto.HashPassword(password); hErr == nil {
			_ = upsertSettingDB(s.db, settingAdminPasswordHash, newHash)
		}
	}

	role := s.resolveUserRole(targetUser)
	return targetUser, role, nil
}

// Authenticate verifies username + password using Argon2id (or legacy bcrypt with transparent upgrade),
// checks and updates sliding-window lockout state, and creates a desktop session.
func (s *Service) Authenticate(username, password string, rememberMe bool) (SessionInfo, error) {
	targetUser, role, err := s.VerifyCredentials(username, password)
	if err != nil {
		return SessionInfo{}, err
	}
	sess := s.sessions.Create(targetUser, targetUser, role, rememberMe)
	_ = s.audit.RecordUserActivity(targetUser, "LOGIN_SUCCESS", "session", sess.SessionID, "SUCCESS", "INFO", map[string]any{
		"role":       string(role),
		"rememberMe": rememberMe,
	})
	return sess, nil
}

// GetMySession returns the active authenticated desktop session or AuthError without extending lastActive.
func (s *Service) GetMySession() (SessionInfo, error) {
	idle := s.idleTimeoutMinutes()
	status, notice, err := s.sessions.Peek(idle)
	if notice != nil {
		s.recordExpiryAudit(notice, idle)
	}
	if err != nil {
		return SessionInfo{}, err
	}
	return status.Session, nil
}

// GetSessionStatus returns the active session and server-authoritative idle deadline without extending lastActive.
func (s *Service) GetSessionStatus() (SessionStatus, error) {
	idle := s.idleTimeoutMinutes()
	status, notice, err := s.sessions.Peek(idle)
	if notice != nil {
		s.recordExpiryAudit(notice, idle)
	}
	return status, err
}

// TouchSession records UI activity backdated by idleMs (clamped to [0, timeout]) and returns updated SessionStatus.
func (s *Service) TouchSession(idleMs int64) (SessionStatus, error) {
	idle := s.idleTimeoutMinutes()
	status, notice, err := s.sessions.Touch(idle, idleMs)
	if notice != nil {
		s.recordExpiryAudit(notice, idle)
	}
	return status, err
}

// GetMyPermissions returns the current session's canonical RBAC permission list.
func (s *Service) GetMyPermissions() ([]string, error) {
	sess, err := s.GetMySession()
	if err != nil {
		return nil, err
	}
	return sess.Permissions, nil
}

// LogoutWithReason terminates the active desktop session cleanly and records an audit event with reason metadata.
func (s *Service) LogoutWithReason(reason string) error {
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		cleanReason = "user_logout"
	}
	idle := s.idleTimeoutMinutes()
	status, notice, err := s.sessions.Peek(idle)
	if err == nil {
		action := "LOGOUT"
		severity := "INFO"
		if cleanReason == "idle_timeout" {
			action = "SESSION_IDLE_TIMEOUT"
			severity = "SECURITY"
		}
		_ = s.audit.RecordUserActivity(status.Session.UserID, action, "session", status.Session.SessionID, "SUCCESS", severity, map[string]any{
			"reason": cleanReason,
		})
	} else if notice != nil {
		s.recordExpiryAudit(notice, idle)
	}
	s.sessions.ClearActive()
	return nil
}

// Logout terminates the active desktop session cleanly.
func (s *Service) Logout() error {
	return s.LogoutWithReason("user_logout")
}

// ChangePassword updates the admin password after validating complexity, current password, and password history.
func (s *Service) ChangePassword(currentPassword, newPassword string) error {
	sess, err := s.RequirePermission(PermSecurityChangePassword)
	if err != nil {
		return err
	}
	if err := appcrypto.ValidatePasswordComplexity(newPassword); err != nil {
		return err
	}

	curHash := s.readSetting(settingAdminPasswordHash, "")
	ok, _, err := appcrypto.VerifyPassword(currentPassword, curHash)
	if err != nil || !ok {
		return errors.New("current password is incorrect")
	}

	settings, err := s.loadSettingsUnlocked()
	if err != nil {
		return err
	}
	if err := s.checkPasswordHistory(sess.UserID, newPassword, settings.PasswordHistoryDepth); err != nil {
		return err
	}

	newHash, err := appcrypto.HashPassword(newPassword)
	if err != nil {
		return err
	}

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if err := upsertSettingTx(tx, settingAdminPasswordHash, newHash); err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO auth_password_history (user_id, password_hash, algorithm)
			VALUES (?, ?, 'argon2id')`, sess.UserID, newHash,
		); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}

	_ = s.audit.RecordUserActivity(sess.UserID, "CHANGE_PASSWORD", "user", sess.UserID, "SUCCESS", "SECURITY", nil)
	return nil
}

func (s *Service) checkPasswordHistory(userID, candidate string, depth int) error {
	if depth < MinPasswordHistoryDepth {
		depth = MinPasswordHistoryDepth
	}
	if depth > MaxPasswordHistoryDepth {
		depth = MaxPasswordHistoryDepth
	}
	rows, err := s.db.Query(`
		SELECT password_hash FROM auth_password_history
		WHERE user_id = ?
		ORDER BY id DESC
		LIMIT ?`, userID, depth,
	)
	if err != nil {
		return fmt.Errorf("query auth_password_history: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var oldHash string
		if scanErr := rows.Scan(&oldHash); scanErr != nil {
			return scanErr
		}
		if match, _, _ := appcrypto.VerifyPassword(candidate, oldHash); match {
			return fmt.Errorf("%w: new password cannot reuse any of your last %d passwords", appcrypto.ErrPasswordPolicy, depth)
		}
	}
	return rows.Err()
}

// GetSecuritySettings loads active security policy thresholds and version.
func (s *Service) GetSecuritySettings() (SecuritySettings, error) {
	if _, err := s.GetMySession(); err != nil {
		return SecuritySettings{}, err
	}
	return s.loadSettingsUnlocked()
}

// UpdateSecuritySettings persists policy settings, increments policy version, and writes security_policy_versions.
func (s *Service) UpdateSecuritySettings(input SecuritySettings) (SecuritySettings, error) {
	sess, err := s.RequirePermission(PermSecurityLockoutManage)
	if err != nil {
		return SecuritySettings{}, err
	}

	idle := clampInt(input.IdleTimeoutMinutes, 1, 1440)
	thresh := clampInt(input.LockoutThreshold, 1, 50)
	win := clampInt(input.LockoutWindowMinutes, 1, 1440)
	dur := clampInt(input.LockoutDurationMinutes, 1, 10080)
	hist := clampInt(input.PasswordHistoryDepth, MinPasswordHistoryDepth, MaxPasswordHistoryDepth)

	cur, err := s.loadSettingsUnlocked()
	if err != nil {
		return SecuritySettings{}, err
	}
	nextVer := cur.PolicyVersion + 1

	updated := SecuritySettings{
		IdleTimeoutMinutes:     idle,
		LockoutThreshold:       thresh,
		LockoutWindowMinutes:   win,
		LockoutDurationMinutes: dur,
		PasswordHistoryDepth:   hist,
		PolicyVersion:          nextVer,
	}

	policyJSON, _ := json.Marshal(updated)
	rulesJSON, _ := json.Marshal(map[string]any{
		"minLength":         appcrypto.MinPasswordLen,
		"requireUpper":      true,
		"requireLower":      true,
		"requireDigit":      true,
		"requireSymbol":     true,
		"disallowSpace":     true,
		"historyDepth":      hist,
		"hashAlgorithm":     "argon2id",
	})

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		pairs := map[string]string{
			settingIdleTimeoutMins:   strconv.Itoa(idle),
			settingLockoutThreshold:  strconv.Itoa(thresh),
			settingLockoutWindowMins: strconv.Itoa(win),
			settingLockoutDurMins:    strconv.Itoa(dur),
			settingPasswordHistDepth: strconv.Itoa(hist),
			settingPolicyVersion:     strconv.Itoa(nextVer),
		}
		for k, v := range pairs {
			if err := upsertSettingTx(tx, k, v); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`
			INSERT INTO security_policy_versions (version, policy_json, password_rules_json, changed_by)
			VALUES (?, ?, ?, ?)`,
			nextVer, string(policyJSON), string(rulesJSON), sess.UserID,
		)
		return err
	})
	if err != nil {
		return SecuritySettings{}, fmt.Errorf("save security policy: %w", err)
	}

	// Keep the saving administrator's active session alive even if idleTimeoutMinutes was shortened.
	priorIdle := effectiveIdleTimeout(cur.IdleTimeoutMinutes)
	if idle > priorIdle {
		priorIdle = idle
	}
	_, _, _ = s.sessions.Touch(priorIdle, 0)

	_ = s.audit.RecordUserActivity(sess.UserID, "UPDATE_SECURITY_POLICY", "security_policy", strconv.Itoa(nextVer), "SUCCESS", "SECURITY", updated)
	return updated, nil
}

// GetLockoutStatus inspects lockout status for target user (defaults to admin username if empty).
func (s *Service) GetLockoutStatus(userID string) (LockoutStatus, error) {
	if _, err := s.RequirePermission(PermSecurityLockoutManage); err != nil {
		return LockoutStatus{}, err
	}
	if strings.TrimSpace(userID) == "" {
		userID = s.readSetting(settingAdminUsername, "admin")
	}
	settings, err := s.loadSettingsUnlocked()
	if err != nil {
		return LockoutStatus{}, err
	}
	return s.lockout.GetStatus(userID, settings.LockoutThreshold)
}

// GetAllLockoutStatuses returns labeled Sign-in and Password Reset lockout statuses for Security Center.
func (s *Service) GetAllLockoutStatuses() ([]LabeledLockoutStatus, error) {
	if _, err := s.RequirePermission(PermSecurityLockoutManage); err != nil {
		return nil, err
	}
	adminUser := s.readSetting(settingAdminUsername, "admin")
	settings, err := s.loadSettingsUnlocked()
	if err != nil {
		return nil, err
	}
	loginStatus, err := s.lockout.GetStatus(adminUser, settings.LockoutThreshold)
	if err != nil {
		return nil, err
	}
	resetStatus, err := s.lockout.GetStatus(totpResetLockoutPrefix+adminUser, settings.LockoutThreshold)
	if err != nil {
		return nil, err
	}
	return []LabeledLockoutStatus{
		{
			Scope:  "login",
			Label:  adminUser + " (Sign-in)",
			Status: loginStatus,
		},
		{
			Scope:  "password_reset",
			Label:  adminUser + " (Password Reset)",
			Status: resetStatus,
		},
	}, nil
}

// ResetAccountLockout clears failed-attempt lockout state for userID.
func (s *Service) ResetAccountLockout(userID string) error {
	sess, err := s.RequirePermission(PermSecurityLockoutManage)
	if err != nil {
		return err
	}
	if strings.TrimSpace(userID) == "" {
		userID = s.readSetting(settingAdminUsername, "admin")
	}
	if err := s.lockout.Clear(userID); err != nil {
		return err
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "RESET_LOCKOUT", "user", userID, "SUCCESS", "SECURITY", nil)
	return nil
}

// GetActiveSessions lists currently active in-memory sessions.
func (s *Service) GetActiveSessions() ([]SessionInfo, error) {
	if _, err := s.RequirePermission(PermSecuritySessionRead); err != nil {
		return nil, err
	}
	settings, _ := s.loadSettingsUnlocked()
	return s.sessions.ListActive(settings.IdleTimeoutMinutes), nil
}

// TerminateSessionForAdmin revokes a specific active desktop session.
func (s *Service) TerminateSessionForAdmin(sessionID string) error {
	sess, err := s.RequirePermission(PermSecurityLockoutManage)
	if err != nil {
		return err
	}
	if !s.sessions.Terminate(sessionID) {
		return fmt.Errorf("session not found: %s", sessionID)
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "TERMINATE_SESSION", "session", sessionID, "SUCCESS", "SECURITY", nil)
	return nil
}

// GetRolePermissionsMatrix returns the canonical 4-role x 25-permission matrix.
func (s *Service) GetRolePermissionsMatrix() ([]RoleMatrixRow, error) {
	if _, err := s.GetMySession(); err != nil {
		return nil, err
	}
	return GetRoleMatrix(), nil
}

// ListUserRoles lists all records in user_roles.
func (s *Service) ListUserRoles() ([]UserRoleRow, error) {
	if _, err := s.RequirePermission(PermRoleRead); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`
		SELECT id, user_id, role, COALESCE(permissions, ''), COALESCE(created_at, ''),
		       COALESCE(updated_at, ''), COALESCE(created_by, ''), COALESCE(updated_by, '')
		FROM user_roles
		ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query user_roles: %w", err)
	}
	defer rows.Close()

	var out []UserRoleRow
	for rows.Next() {
		var r UserRoleRow
		if scanErr := rows.Scan(&r.ID, &r.UserID, &r.Role, &r.Permissions, &r.CreatedAt, &r.UpdatedAt, &r.CreatedBy, &r.UpdatedBy); scanErr != nil {
			return nil, scanErr
		}
		if canon, ok := ParseRole(r.Role); ok {
			r.Role = string(canon)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AssignUserRole upserts a canonical role assignment in user_roles.
func (s *Service) AssignUserRole(userID, rawRole string) error {
	sess, err := s.RequirePermission(PermRoleWrite)
	if err != nil {
		return err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return errors.New("userId is required")
	}
	canon, ok := ParseRole(rawRole)
	if !ok {
		return fmt.Errorf("invalid role %q (allowed: administrator, manager, operator, viewer)", rawRole)
	}
	if _, err := s.db.Exec(`
		INSERT INTO user_roles (user_id, role, created_by, updated_by)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET role = excluded.role, updated_by = excluded.updated_by, updated_at = CURRENT_TIMESTAMP`,
		userID, string(canon), sess.UserID, sess.UserID,
	); err != nil {
		return fmt.Errorf("upsert user_role: %w", err)
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "ASSIGN_ROLE", "user_role", userID, "SUCCESS", "SECURITY", map[string]any{"role": string(canon)})
	return nil
}

// BootstrapFirstAdminIfEligible grants administrator role if user_roles currently has zero administrator rows.
func (s *Service) BootstrapFirstAdminIfEligible(userID string) (bool, error) {
	if _, err := s.GetMySession(); err != nil {
		return false, err
	}
	var adminCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM user_roles WHERE LOWER(role) IN ('administrator', 'admin')`).Scan(&adminCount); err != nil {
		return false, err
	}
	if adminCount > 0 {
		return false, nil
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, errors.New("userId is required")
	}
	if _, err := s.db.Exec(`
		INSERT INTO user_roles (user_id, role, created_by, updated_by)
		VALUES (?, 'administrator', 'bootstrap', 'bootstrap')
		ON CONFLICT(user_id) DO UPDATE SET role = 'administrator', updated_at = CURRENT_TIMESTAMP`, userID,
	); err != nil {
		return false, err
	}
	_ = s.audit.RecordUserActivity(userID, "BOOTSTRAP_FIRST_ADMIN", "user_role", userID, "SUCCESS", "SECURITY", nil)
	return true, nil
}

// GetSecurityDashboardMetrics returns real DB-backed metrics for Security Center.
func (s *Service) GetSecurityDashboardMetrics() (SecurityDashboardMetrics, error) {
	if _, err := s.RequirePermission(PermSecuritySessionRead); err != nil {
		return SecurityDashboardMetrics{}, err
	}
	settings, err := s.loadSettingsUnlocked()
	if err != nil {
		return SecurityDashboardMetrics{}, err
	}
	active := len(s.sessions.ListActive(settings.IdleTimeoutMinutes))

	var locked int
	var resetLocked int
	nowStr := s.currentTime().Format(time.RFC3339)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM auth_lockout_state WHERE user_id NOT LIKE 'totp_reset:%' AND locked_until IS NOT NULL AND locked_until > ?`, nowStr).Scan(&locked)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM auth_lockout_state WHERE user_id LIKE 'totp_reset:%' AND locked_until IS NOT NULL AND locked_until > ?`, nowStr).Scan(&resetLocked)

	var failed24h int
	cutoff := s.currentTime().Add(-24 * time.Hour).Format(time.RFC3339)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM auth_failed_attempts WHERE attempted_at >= ?`, cutoff).Scan(&failed24h)

	var roleCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM user_roles`).Scan(&roleCount)

	return SecurityDashboardMetrics{
		ActiveSessions:      active,
		LockedAccounts:      locked,
		ResetLockedAccounts: resetLocked,
		FailedLogins24h:     failed24h,
		TotalUsersWithRoles: roleCount,
		PolicyVersion:       settings.PolicyVersion,
	}, nil
}

// GetSecurityTrendSeries returns daily authentication failures & events for the last N days.
func (s *Service) GetSecurityTrendSeries(days int) ([]SecurityTrendPoint, error) {
	if _, err := s.RequirePermission(PermSecuritySessionRead); err != nil {
		return nil, err
	}
	if days <= 0 || days > 90 {
		days = 14
	}
	rows, err := s.db.Query(`
		SELECT substr(attempted_at, 1, 10) AS d, COUNT(*)
		FROM auth_failed_attempts
		WHERE date(substr(attempted_at, 1, 10)) >= date('now', ?)
		GROUP BY d
		ORDER BY d ASC`, fmt.Sprintf("-%d days", days),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	failByDay := make(map[string]int)
	for rows.Next() {
		var d string
		var c int
		if scanErr := rows.Scan(&d, &c); scanErr == nil {
			failByDay[d] = c
		}
	}

	actRows, err := s.db.Query(`
		SELECT substr(timestamp, 1, 10) AS d, COUNT(*)
		FROM user_activity_audit_logs
		WHERE entity_type IN ('session', 'user', 'security_policy')
		  AND date(substr(timestamp, 1, 10)) >= date('now', ?)
		GROUP BY d`, fmt.Sprintf("-%d days", days),
	)
	if err != nil {
		return nil, err
	}
	defer actRows.Close()

	actByDay := make(map[string]int)
	for actRows.Next() {
		var d string
		var c int
		if scanErr := actRows.Scan(&d, &c); scanErr == nil {
			actByDay[d] = c
		}
	}

	out := make([]SecurityTrendPoint, 0, days)
	today := time.Now().UTC()
	for i := days - 1; i >= 0; i-- {
		d := today.AddDate(0, 0, -i).Format("2006-01-02")
		out = append(out, SecurityTrendPoint{
			Date:           d,
			FailedAttempts: failByDay[d],
			AuthEvents:     actByDay[d],
		})
	}
	return out, nil
}

// GetRecentAuthEvents returns recent security/auth audit entries.
func (s *Service) GetRecentAuthEvents(limit int) ([]audit.UserActivityEntry, error) {
	if _, err := s.RequirePermission(PermSecuritySessionRead); err != nil {
		return nil, err
	}
	return s.audit.QueryUserActivityLogs("", limit)
}

// --- Google Authenticator (TOTP) Password Recovery ---

func (s *Service) isTOTPEnabled() bool {
	return s.readSetting(settingTOTPEnabled, "") == "true" && s.readSetting(settingTOTPSecret, "") != ""
}

func (s *Service) verifyCurrentAdminPassword(currentPassword string) error {
	curHash := s.readSetting(settingAdminPasswordHash, "")
	if curHash == "" {
		return errors.New("administrator account is not configured")
	}
	ok, _, err := appcrypto.VerifyPassword(currentPassword, curHash)
	if err != nil || !ok {
		return errors.New("current password is incorrect")
	}
	return nil
}

func (s *Service) loadRecoveryCodeEntries() []appcrypto.RecoveryCodeEntry {
	raw := s.readSetting(settingTOTPRecoveryCodes, "")
	if raw == "" {
		return nil
	}
	var entries []appcrypto.RecoveryCodeEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil
	}
	return entries
}

// GetTOTPStatus reports Google Authenticator recovery status and remaining unused backup codes.
func (s *Service) GetTOTPStatus() (TOTPStatus, error) {
	if _, err := s.GetMySession(); err != nil {
		return TOTPStatus{}, err
	}
	enabled := s.isTOTPEnabled()
	if !enabled {
		return TOTPStatus{Enabled: false}, nil
	}
	entries := s.loadRecoveryCodeEntries()
	rem := 0
	for _, e := range entries {
		if !e.Used {
			rem++
		}
	}
	return TOTPStatus{
		Enabled:                true,
		ConfirmedAt:            s.readSetting(settingTOTPConfirmedAt, ""),
		RemainingRecoveryCodes: rem,
	}, nil
}

// BeginTOTPSetup verifies the administrator's current password and generates a session-bound
// pending TOTP secret (valid for 10 minutes) for offline QR code scanning.
func (s *Service) BeginTOTPSetup(currentPassword string) (TOTPSetupBeginResult, error) {
	sess, err := s.RequirePermission(PermSecurityChangePassword)
	if err != nil {
		return TOTPSetupBeginResult{}, err
	}
	if err := s.verifyCurrentAdminPassword(currentPassword); err != nil {
		return TOTPSetupBeginResult{}, err
	}

	secret, err := appcrypto.GenerateTOTPSecret()
	if err != nil {
		return TOTPSetupBeginResult{}, err
	}
	now := s.currentTime()
	expiresAt := now.Add(totpPendingTTL)
	adminUser := s.readSetting(settingAdminUsername, sess.Username)
	if strings.TrimSpace(adminUser) == "" {
		adminUser = "admin"
	}

	s.mu.Lock()
	s.pendingTOTP = &pendingTOTPSetup{
		sessionID: sess.SessionID,
		userID:    adminUser,
		secret:    secret,
		expiresAt: expiresAt,
	}
	s.mu.Unlock()

	_ = s.audit.RecordUserActivity(sess.UserID, "TOTP_ENROLL_STARTED", "user", adminUser, "SUCCESS", "SECURITY", nil)
	return TOTPSetupBeginResult{
		Secret:     secret,
		OTPAuthURL: appcrypto.BuildOTPAuthURI("Import Manager", adminUser, secret),
		ExpiresAt:  expiresAt.Format(time.RFC3339),
	}, nil
}

// ConfirmTOTPSetup validates the 6-digit authenticator code against the caller's active pending setup,
// persists TOTP recovery settings, and returns 8 one-time backup recovery codes once.
func (s *Service) ConfirmTOTPSetup(code string) ([]string, error) {
	sess, err := s.RequirePermission(PermSecurityChangePassword)
	if err != nil {
		return nil, err
	}

	s.totpResetMu.Lock()
	defer s.totpResetMu.Unlock()

	now := s.currentTime()
	s.mu.Lock()
	pending := s.pendingTOTP
	if pending == nil {
		s.mu.Unlock()
		return nil, errors.New("no pending Google Authenticator setup found; start setup again")
	}
	if pending.sessionID != sess.SessionID {
		s.mu.Unlock()
		return nil, errors.New("pending Google Authenticator setup belongs to another session; start setup again")
	}
	if !now.Before(pending.expiresAt) {
		s.pendingTOTP = nil
		s.mu.Unlock()
		return nil, errors.New("pending Google Authenticator setup expired; start setup again")
	}
	secret := pending.secret
	targetUser := pending.userID
	s.mu.Unlock()

	matched, step, err := appcrypto.VerifyTOTPCode(secret, code, now, 0)
	if err != nil {
		return nil, err
	}
	if !matched {
		return nil, errors.New("invalid 6-digit Google Authenticator code")
	}

	plainCodes, entries, err := appcrypto.GenerateRecoveryCodes(appcrypto.RecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	codesJSON, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		pairs := map[string]string{
			settingTOTPEnabled:       "true",
			settingTOTPSecret:        secret,
			settingTOTPConfirmedAt:   now.Format(time.RFC3339),
			settingTOTPLastUsedStep:  strconv.FormatInt(step, 10),
			settingTOTPRecoveryCodes: string(codesJSON),
		}
		for k, v := range pairs {
			if err := upsertSettingTx(tx, k, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("persist TOTP configuration: %w", err)
	}

	s.mu.Lock()
	s.pendingTOTP = nil
	s.mu.Unlock()

	_ = s.audit.RecordUserActivity(sess.UserID, "TOTP_ENABLED", "user", targetUser, "SUCCESS", "SECURITY", map[string]any{
		"recoveryCodeCount": len(plainCodes),
	})
	return plainCodes, nil
}

// RegenerateRecoveryCodes verifies the current password and replaces all one-time backup recovery codes.
func (s *Service) RegenerateRecoveryCodes(currentPassword string) ([]string, error) {
	sess, err := s.RequirePermission(PermSecurityChangePassword)
	if err != nil {
		return nil, err
	}

	s.totpResetMu.Lock()
	defer s.totpResetMu.Unlock()

	if !s.isTOTPEnabled() {
		return nil, errors.New("Google Authenticator recovery is not enabled")
	}
	if err := s.verifyCurrentAdminPassword(currentPassword); err != nil {
		return nil, err
	}

	plainCodes, entries, err := appcrypto.GenerateRecoveryCodes(appcrypto.RecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	codesJSON, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	if err := upsertSettingDB(s.db, settingTOTPRecoveryCodes, string(codesJSON)); err != nil {
		return nil, fmt.Errorf("save regenerated recovery codes: %w", err)
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "TOTP_RECOVERY_CODES_REGENERATED", "user", sess.UserID, "SUCCESS", "SECURITY", nil)
	return plainCodes, nil
}

// DisableTOTP verifies the current password and removes Google Authenticator and recovery code configuration.
func (s *Service) DisableTOTP(currentPassword string) error {
	sess, err := s.RequirePermission(PermSecurityChangePassword)
	if err != nil {
		return err
	}

	s.totpResetMu.Lock()
	defer s.totpResetMu.Unlock()

	if err := s.verifyCurrentAdminPassword(currentPassword); err != nil {
		return err
	}

	adminUser := s.readSetting(settingAdminUsername, sess.Username)
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if _, delErr := tx.Exec(`DELETE FROM app_settings WHERE key IN (?, ?, ?, ?, ?)`,
			settingTOTPEnabled, settingTOTPSecret, settingTOTPConfirmedAt, settingTOTPLastUsedStep, settingTOTPRecoveryCodes,
		); delErr != nil {
			return delErr
		}
		if _, lockErr := tx.Exec(`DELETE FROM auth_lockout_state WHERE user_id = ?`, totpResetLockoutPrefix+adminUser); lockErr != nil {
			return lockErr
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("disable TOTP: %w", err)
	}

	s.mu.Lock()
	s.pendingTOTP = nil
	s.mu.Unlock()

	_ = s.audit.RecordUserActivity(sess.UserID, "TOTP_DISABLED", "user", adminUser, "SUCCESS", "SECURITY", nil)
	return nil
}

// ResetPasswordWithRecovery resets the administrator password from the sign-in screen using a
// Google Authenticator 6-digit code or an unused one-time recovery code.
func (s *Service) ResetPasswordWithRecovery(code, newPassword string) error {
	s.totpResetMu.Lock()
	defer s.totpResetMu.Unlock()

	adminUser := s.readSetting(settingAdminUsername, "")
	adminHash := s.readSetting(settingAdminPasswordHash, "")
	if adminHash == "" || adminUser == "" {
		return errors.New("administrator account is not configured")
	}
	if !s.isTOTPEnabled() {
		return errors.New("Google Authenticator recovery is not configured for this database")
	}

	return s.resetAdminPasswordWithCodeLocked(adminUser, code, newPassword, "forgot_password", "FORGOT_PASSWORD_RESET_SUCCESS", adminUser)
}

func (s *Service) resetAdminPasswordWithCodeLocked(targetUser, code, newPassword, auditSource, auditSuccessAction, auditActor string) error {
	settings, err := s.loadSettingsUnlocked()
	if err != nil {
		return err
	}

	resetLockKey := totpResetLockoutPrefix + targetUser
	lockStatus, err := s.lockout.GetStatus(resetLockKey, settings.LockoutThreshold)
	if err != nil {
		return err
	}
	if lockStatus.IsLocked {
		_ = s.audit.RecordUserActivity(auditActor, "FORGOT_PASSWORD_RESET_BLOCKED", "user", targetUser, "DENIED", "WARNING", map[string]any{
			"lockedUntil": lockStatus.LockedUntil,
			"source":      auditSource,
		})
		return fmt.Errorf("password reset is locked until %s (%ds remaining)", lockStatus.LockedUntil, lockStatus.RemainingSecs)
	}

	now := s.currentTime()
	secret := s.readSetting(settingTOTPSecret, "")
	lastUsedStep, _ := strconv.ParseInt(s.readSetting(settingTOTPLastUsedStep, "0"), 10, 64)

	matchedTOTP := false
	var matchedStep int64
	if ok, step, vErr := appcrypto.VerifyTOTPCode(secret, code, now, lastUsedStep); vErr == nil && ok {
		matchedTOTP = true
		matchedStep = step
	}

	matchedRecovery := false
	var updatedRecovery []appcrypto.RecoveryCodeEntry
	if !matchedTOTP {
		entries := s.loadRecoveryCodeEntries()
		if updated, ok := appcrypto.VerifyAndConsumeRecoveryCode(entries, code, now); ok {
			matchedRecovery = true
			updatedRecovery = updated
		}
	}

	// Verification MUST finish and fail before complexity or password-history checks run
	// so wrong codes cannot leak password history or trigger Argon2id work.
	if !matchedTOTP && !matchedRecovery {
		afterLock, recErr := s.lockout.RecordFailure(
			resetLockKey,
			"invalid_recovery_code",
			auditSource,
			settings.LockoutThreshold,
			settings.LockoutWindowMinutes,
			settings.LockoutDurationMinutes,
		)
		if recErr != nil {
			return recErr
		}
		_ = s.audit.RecordUserActivity(auditActor, "FORGOT_PASSWORD_RESET_FAILED", "user", targetUser, "FAILURE", "WARNING", map[string]any{
			"failureCount": afterLock.FailureCount,
			"isLocked":     afterLock.IsLocked,
			"source":       auditSource,
		})
		if afterLock.IsLocked {
			return fmt.Errorf("invalid verification code; password reset locked until %s", afterLock.LockedUntil)
		}
		rem := settings.LockoutThreshold - afterLock.FailureCount
		if rem < 0 {
			rem = 0
		}
		return fmt.Errorf("invalid authenticator or recovery code (%d attempts remaining before lockout)", rem)
	}

	// Only after code verification succeeds: validate new password complexity and history.
	if err := appcrypto.ValidatePasswordComplexity(newPassword); err != nil {
		return err
	}
	if err := s.checkPasswordHistory(targetUser, newPassword, settings.PasswordHistoryDepth); err != nil {
		return err
	}

	newHash, err := appcrypto.HashPassword(newPassword)
	if err != nil {
		return err
	}

	var updatedRecoveryJSON string
	if matchedRecovery {
		raw, mErr := json.Marshal(updatedRecovery)
		if mErr != nil {
			return mErr
		}
		updatedRecoveryJSON = string(raw)
	}

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if err := upsertSettingTx(tx, settingAdminUsername, targetUser); err != nil {
			return err
		}
		if err := upsertSettingTx(tx, settingAdminPasswordHash, newHash); err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO auth_password_history (user_id, password_hash, algorithm)
			VALUES (?, ?, 'argon2id')`, targetUser, newHash,
		); err != nil {
			return err
		}
		if matchedTOTP {
			if err := upsertSettingTx(tx, settingTOTPLastUsedStep, strconv.FormatInt(matchedStep, 10)); err != nil {
				return err
			}
		} else if matchedRecovery {
			if err := upsertSettingTx(tx, settingTOTPRecoveryCodes, updatedRecoveryJSON); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`DELETE FROM auth_lockout_state WHERE user_id IN (?, ?)`, targetUser, resetLockKey); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("reset password: %w", err)
	}

	method := "totp"
	if matchedRecovery {
		method = "recovery_code"
	}
	severity := "SECURITY"
	if auditSource == "recovery_mode" {
		severity = "CRITICAL"
	}
	_ = s.audit.RecordUserActivity(auditActor, auditSuccessAction, "user", targetUser, "SUCCESS", severity, map[string]any{
		"method": method,
		"source": auditSource,
	})
	return nil
}

// --- Emergency Recovery Mode (--recovery / IMPORT_MANAGER_RECOVERY=1) ---

// IsRecoveryModeActive reports whether startup recovery flag is enabled.
func (s *Service) IsRecoveryModeActive() bool {
	return s.recoveryMode
}

// RecoveryClearLockout clears account lockout only when emergency recovery mode is active.
func (s *Service) RecoveryClearLockout(userID string) error {
	if !s.recoveryMode {
		return errors.New("recovery mode is not active")
	}
	if strings.TrimSpace(userID) == "" {
		userID = s.readSetting(settingAdminUsername, "admin")
	}
	if err := s.lockout.Clear(userID); err != nil {
		return err
	}
	_ = s.audit.RecordUserActivity("RECOVERY_MODE", "RECOVERY_CLEAR_LOCKOUT", "user", userID, "SUCCESS", "CRITICAL", nil)
	return nil
}

// RecoveryResetSecurityPolicy resets lockout/idle/history settings to defaults when recovery mode is active.
func (s *Service) RecoveryResetSecurityPolicy() error {
	if !s.recoveryMode {
		return errors.New("recovery mode is not active")
	}
	err := transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		defaults := map[string]string{
			settingIdleTimeoutMins:   "30",
			settingLockoutThreshold:  "5",
			settingLockoutWindowMins: "15",
			settingLockoutDurMins:    "30",
			settingPasswordHistDepth: "5",
		}
		for k, v := range defaults {
			if err := upsertSettingTx(tx, k, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	_ = s.audit.RecordUserActivity("RECOVERY_MODE", "RECOVERY_RESET_POLICY", "security_policy", "default", "SUCCESS", "CRITICAL", nil)
	return nil
}

// RecoverySetAdminPassword sets a new Argon2id admin password when launched in emergency recovery mode.
// When Google Authenticator recovery is enabled, a valid TOTP or recovery code is also required.
func (s *Service) RecoverySetAdminPassword(newPassword, verificationCode string) error {
	if !s.recoveryMode {
		return errors.New("recovery mode is not active")
	}

	s.totpResetMu.Lock()
	defer s.totpResetMu.Unlock()

	adminUser := s.readSetting(settingAdminUsername, "admin")
	if s.isTOTPEnabled() {
		return s.resetAdminPasswordWithCodeLocked(adminUser, verificationCode, newPassword, "recovery_mode", "RECOVERY_SET_ADMIN_PASSWORD", "RECOVERY_MODE")
	}

	if err := appcrypto.ValidatePasswordComplexity(newPassword); err != nil {
		return err
	}
	hash, err := appcrypto.HashPassword(newPassword)
	if err != nil {
		return err
	}
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if err := upsertSettingTx(tx, settingAdminUsername, adminUser); err != nil {
			return err
		}
		if err := upsertSettingTx(tx, settingAdminPasswordHash, hash); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO auth_password_history (user_id, password_hash, algorithm) VALUES (?, ?, 'argon2id')`, adminUser, hash)
		return err
	})
	if err != nil {
		return err
	}
	_ = s.lockout.Clear(adminUser)
	_ = s.audit.RecordUserActivity("RECOVERY_MODE", "RECOVERY_SET_ADMIN_PASSWORD", "user", adminUser, "SUCCESS", "CRITICAL", nil)
	return nil
}

func (s *Service) resolveUserRole(userID string) Role {
	var raw string
	err := s.db.QueryRow(`SELECT role FROM user_roles WHERE LOWER(user_id) = LOWER(?)`, userID).Scan(&raw)
	if err == nil {
		if r, ok := ParseRole(raw); ok {
			return r
		}
		return RoleViewer
	}
	if errors.Is(err, sql.ErrNoRows) {
		if adminUser := s.readSetting(settingAdminUsername, ""); adminUser != "" && strings.EqualFold(userID, adminUser) {
			return RoleAdministrator
		}
	}
	return RoleViewer
}

func (s *Service) loadSettingsUnlocked() (SecuritySettings, error) {
	return SecuritySettings{
		IdleTimeoutMinutes:     s.readSettingInt(settingIdleTimeoutMins, 30),
		LockoutThreshold:       s.readSettingInt(settingLockoutThreshold, 5),
		LockoutWindowMinutes:   s.readSettingInt(settingLockoutWindowMins, 15),
		LockoutDurationMinutes: s.readSettingInt(settingLockoutDurMins, 30),
		PasswordHistoryDepth:   s.readSettingInt(settingPasswordHistDepth, 5),
		PolicyVersion:          s.readSettingInt(settingPolicyVersion, 0),
	}, nil
}

func (s *Service) readSetting(key, fallback string) string {
	var val string
	if err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&val); err == nil && val != "" {
		return val
	}
	return fallback
}

func (s *Service) readSettingInt(key string, fallback int) int {
	raw := s.readSetting(key, "")
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return n
}

func upsertSettingDB(db *sql.DB, key, val string) error {
	_, err := db.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, datetime('now'))
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, val,
	)
	return err
}

func upsertSettingTx(tx *sql.Tx, key, val string) error {
	_, err := tx.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, datetime('now'))
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, val,
	)
	return err
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}
