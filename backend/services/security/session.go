package security

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultSessionTTL      = 12 * time.Hour
	RememberMeSessionTTL   = 30 * 24 * time.Hour
	DefaultIdleTimeoutMins = 30

	AuthErrorCode = "UNAUTHENTICATED"
)

type AuthReason string

const (
	ReasonIdleTimeout      AuthReason = "IDLE_TIMEOUT"
	ReasonSessionExpired   AuthReason = "SESSION_EXPIRED"
	ReasonSessionRevoked   AuthReason = "SESSION_REVOKED"
	ReasonNotAuthenticated AuthReason = "NOT_AUTHENTICATED"
)

var (
	ErrUnauthenticated = errors.New("authentication required")
	ErrForbidden       = errors.New("insufficient permissions")
)

// AuthError is a typed authentication failure wrapping ErrUnauthenticated so callers
// checking errors.Is(err, ErrUnauthenticated) continue to match while Wails MarshalError
// serializes structured error details to the frontend.
type AuthError struct {
	Code    string     `json:"code"`
	Reason  AuthReason `json:"reason"`
	Message string     `json:"message"`
}

func (e *AuthError) Error() string {
	if e == nil {
		return ErrUnauthenticated.Error()
	}
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", ErrUnauthenticated.Error(), e.Message)
	}
	return ErrUnauthenticated.Error()
}

func (e *AuthError) Unwrap() error {
	return ErrUnauthenticated
}

// SessionInfo represents the active desktop user session and resolved RBAC permissions.
type SessionInfo struct {
	SessionID   string   `json:"sessionId"`
	UserID      string   `json:"userId"`
	Username    string   `json:"username"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
	RememberMe  bool     `json:"rememberMe"`
	CreatedAt   string   `json:"createdAt"`
	LastActive  string   `json:"lastActive"`
	ExpiresAt   string   `json:"expiresAt"`
}

// SessionStatus describes the active desktop session and server-authoritative idle deadline.
type SessionStatus struct {
	Session            SessionInfo `json:"session"`
	RemainingSeconds   int         `json:"remainingSeconds"`
	IdleTimeoutMinutes int         `json:"idleTimeoutMinutes"`
}

// ExpiredSessionNotice reports a single-winner session expiry transition for audit logging.
type ExpiredSessionNotice struct {
	UserID    string
	SessionID string
	Reason    AuthReason
	ExpiredAt time.Time
}

type internalSession struct {
	info       SessionInfo
	created    time.Time
	lastActive time.Time
	expires    time.Time
}

// SessionStore manages active desktop sessions in-process with idle timeout & TTL enforcement.
type SessionStore struct {
	mu            sync.RWMutex
	activeID      string
	lastEndReason AuthReason
	sessions      map[string]*internalSession
	now           func() time.Time
}

func NewSessionStore() *SessionStore {
	return &SessionStore{
		sessions: make(map[string]*internalSession),
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func effectiveIdleTimeout(idleTimeoutMins int) int {
	if idleTimeoutMins <= 0 {
		return DefaultIdleTimeoutMins
	}
	return idleTimeoutMins
}

func authMessageForReason(reason AuthReason) string {
	switch reason {
	case ReasonIdleTimeout:
		return "idle timeout exceeded"
	case ReasonSessionExpired:
		return "session expired"
	case ReasonSessionRevoked:
		return "session terminated by administrator"
	default:
		return "authentication required"
	}
}

func clampInt64(v, minV, maxV int64) int64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func buildSessionStatus(sess *internalSession, mins int, timeout time.Duration, now time.Time) SessionStatus {
	idleRem := sess.lastActive.Add(timeout).Sub(now)
	ttlRem := sess.expires.Sub(now)
	rem := idleRem
	if ttlRem < rem {
		rem = ttlRem
	}
	remSecs := int(rem.Seconds())
	if remSecs < 0 {
		remSecs = 0
	}
	return SessionStatus{
		Session:            sess.info,
		RemainingSeconds:   remSecs,
		IdleTimeoutMinutes: mins,
	}
}

func (s *SessionStore) Create(userID, username string, role Role, rememberMe bool) SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	ttl := DefaultSessionTTL
	if rememberMe {
		ttl = RememberMeSessionTTL
	}
	id := uuid.NewString()
	info := SessionInfo{
		SessionID:   id,
		UserID:      userID,
		Username:    username,
		Role:        string(role),
		Permissions: PermissionsForRole(role),
		RememberMe:  rememberMe,
		CreatedAt:   now.Format(time.RFC3339),
		LastActive:  now.Format(time.RFC3339),
		ExpiresAt:   now.Add(ttl).Format(time.RFC3339),
	}
	s.sessions[id] = &internalSession{
		info:       info,
		created:    now,
		lastActive: now,
		expires:    now.Add(ttl),
	}
	s.activeID = id
	s.lastEndReason = ""
	return info
}

func (s *SessionStore) peekLocked(idleTimeoutMins int) (*internalSession, SessionStatus, *ExpiredSessionNotice, error) {
	mins := effectiveIdleTimeout(idleTimeoutMins)
	timeout := time.Duration(mins) * time.Minute

	if s.activeID == "" {
		reason := s.lastEndReason
		if reason == "" {
			reason = ReasonNotAuthenticated
		}
		return nil, SessionStatus{}, nil, &AuthError{
			Code:    AuthErrorCode,
			Reason:  reason,
			Message: authMessageForReason(reason),
		}
	}
	sess, ok := s.sessions[s.activeID]
	if !ok {
		s.activeID = ""
		reason := s.lastEndReason
		if reason == "" {
			reason = ReasonNotAuthenticated
		}
		return nil, SessionStatus{}, nil, &AuthError{
			Code:    AuthErrorCode,
			Reason:  reason,
			Message: authMessageForReason(reason),
		}
	}

	now := s.now()
	if now.After(sess.expires) {
		notice := &ExpiredSessionNotice{
			UserID:    sess.info.UserID,
			SessionID: sess.info.SessionID,
			Reason:    ReasonSessionExpired,
			ExpiredAt: sess.expires,
		}
		delete(s.sessions, s.activeID)
		s.activeID = ""
		s.lastEndReason = ReasonSessionExpired
		return nil, SessionStatus{}, notice, &AuthError{
			Code:    AuthErrorCode,
			Reason:  ReasonSessionExpired,
			Message: authMessageForReason(ReasonSessionExpired),
		}
	}
	if now.Sub(sess.lastActive) > timeout {
		notice := &ExpiredSessionNotice{
			UserID:    sess.info.UserID,
			SessionID: sess.info.SessionID,
			Reason:    ReasonIdleTimeout,
			ExpiredAt: sess.lastActive.Add(timeout),
		}
		delete(s.sessions, s.activeID)
		s.activeID = ""
		s.lastEndReason = ReasonIdleTimeout
		return nil, SessionStatus{}, notice, &AuthError{
			Code:    AuthErrorCode,
			Reason:  ReasonIdleTimeout,
			Message: authMessageForReason(ReasonIdleTimeout),
		}
	}

	return sess, buildSessionStatus(sess, mins, timeout, now), nil, nil
}

// Peek validates the active session without extending lastActive.
func (s *SessionStore) Peek(idleTimeoutMins int) (SessionStatus, *ExpiredSessionNotice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, status, notice, err := s.peekLocked(idleTimeoutMins)
	return status, notice, err
}

// Touch validates the active session and records activity backdated by idleMs clamped to [0, timeout].
func (s *SessionStore) Touch(idleTimeoutMins int, idleMs int64) (SessionStatus, *ExpiredSessionNotice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, _, notice, err := s.peekLocked(idleTimeoutMins)
	if err != nil {
		return SessionStatus{}, notice, err
	}

	mins := effectiveIdleTimeout(idleTimeoutMins)
	timeout := time.Duration(mins) * time.Minute
	clampedMs := clampInt64(idleMs, 0, timeout.Milliseconds())
	now := s.now()
	at := now.Add(-time.Duration(clampedMs) * time.Millisecond)
	if at.After(sess.lastActive) {
		sess.lastActive = at
		sess.info.LastActive = at.Format(time.RFC3339)
	}
	return buildSessionStatus(sess, mins, timeout, now), nil, nil
}

// Current returns the active session via non-mutating Peek for compatibility.
func (s *SessionStore) Current(idleTimeoutMins int) (SessionInfo, error) {
	status, _, err := s.Peek(idleTimeoutMins)
	if err != nil {
		return SessionInfo{}, err
	}
	return status.Session, nil
}

func (s *SessionStore) ClearActive() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeID != "" {
		delete(s.sessions, s.activeID)
		s.activeID = ""
	}
	s.lastEndReason = ""
}

func (s *SessionStore) Terminate(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[sessionID]; !ok {
		return false
	}
	delete(s.sessions, sessionID)
	if s.activeID == sessionID {
		s.activeID = ""
		s.lastEndReason = ReasonSessionRevoked
	}
	return true
}

func (s *SessionStore) ListActive(idleTimeoutMins int) []SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()

	mins := effectiveIdleTimeout(idleTimeoutMins)
	timeout := time.Duration(mins) * time.Minute
	now := s.now()
	var out []SessionInfo
	for id, sess := range s.sessions {
		ttlExpired := now.After(sess.expires)
		idleExpired := now.Sub(sess.lastActive) > timeout
		if ttlExpired || idleExpired {
			delete(s.sessions, id)
			if s.activeID == id {
				s.activeID = ""
				if ttlExpired {
					s.lastEndReason = ReasonSessionExpired
				} else {
					s.lastEndReason = ReasonIdleTimeout
				}
			}
			continue
		}
		out = append(out, sess.info)
	}
	return out
}

// RequirePermission enforces backend authentication and permission verification against the active session without extending lastActive.
func (s *SessionStore) RequirePermission(perm string, idleTimeoutMins int) (SessionInfo, *ExpiredSessionNotice, error) {
	status, notice, err := s.Peek(idleTimeoutMins)
	if err != nil {
		return SessionInfo{}, notice, err
	}
	role, ok := ParseRole(status.Session.Role)
	if !ok || !RoleHasPermission(role, perm) {
		return SessionInfo{}, nil, fmt.Errorf("%w: missing permission %s for role %s", ErrForbidden, perm, status.Session.Role)
	}
	return status.Session, nil, nil
}
