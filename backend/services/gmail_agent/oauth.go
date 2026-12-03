package gmail_agent

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	DefaultRedirectURI = "http://127.0.0.1:8765/callback"
	DefaultAuthBaseURL = "https://accounts.google.com/o/oauth2/v2/auth"
	DefaultTokenURL    = "https://oauth2.googleapis.com/token"
	DefaultAPIBaseURL  = "https://www.googleapis.com"
	OAuthScopes        = "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email"
)

type oauthClientConfig struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type storedTokens struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	Expiry       string `json:"expiry"`
	Email        string `json:"email"`
}

type oauthFlowScope struct {
	companyID   string
	db          *sql.DB
	userID      string
	redirectURI string
}

func clientAccountKeyFor(companyID string) string {
	return crypto.GmailOAuthClientAccountPrefix + companyID
}

func tokensAccountKeyFor(companyID string) string {
	return crypto.GmailOAuthTokensAccountPrefix + companyID
}

// SaveClientConfig persists per-company Gmail OAuth2 desktop client credentials in Credential Manager.
func (s *Service) SaveClientConfig(in models.GmailOAuthClientInput) error {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return err
	}
	if s.secrets == nil {
		return gmailErr("credential store unavailable", nil)
	}
	clientID := strings.TrimSpace(in.ClientID)
	clientSecret := strings.TrimSpace(in.ClientSecret)
	if clientID == "" || clientSecret == "" {
		return gmailErr("clientId and clientSecret are required", nil)
	}
	raw, err := json.Marshal(oauthClientConfig{
		ClientID:     clientID,
		ClientSecret: clientSecret,
	})
	if err != nil {
		return gmailErr("marshal client config", err)
	}
	companyID := s.activeCompanyID()
	if err := s.secrets.SetSecret(clientAccountKeyFor(companyID), string(raw)); err != nil {
		return gmailErr("save client config", err)
	}
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("gmail_agent", "client_config", "UPSERT", sess.UserID, nil, map[string]string{"companyId": companyID, "configured": "true"}, nil)
	}
	return nil
}

// GetOAuthStatus returns the active company's Gmail OAuth2 client configuration and connection state.
func (s *Service) GetOAuthStatus() (models.GmailOAuthStatus, error) {
	if _, err := s.security.RequireAnyPermission(security.PermDataRead, security.PermBackupSettings); err != nil {
		return models.GmailOAuthStatus{}, err
	}
	return s.getOAuthStatusUnlocked(s.activeDB(), s.activeCompanyID()), nil
}

func (s *Service) getOAuthStatusUnlocked(db *sql.DB, companyID string) models.GmailOAuthStatus {
	status := models.GmailOAuthStatus{
		TokenStatus: "disconnected",
	}
	if _, usingDrive, err := s.loadClientConfigFor(db, companyID); err == nil {
		status.HasClientConfig = true
		status.UsingDriveClient = usingDrive
	}
	if tok, err := s.loadTokensFor(companyID); err == nil && tok.AccessToken != "" {
		status.Connected = true
		status.AccountEmail = tok.Email
		status.TokenExpiry = tok.Expiry
		status.TokenStatus = computeTokenStatus(tok)
	}
	return status
}

func computeTokenStatus(tok storedTokens) string {
	if tok.AccessToken == "" {
		return "disconnected"
	}
	if tok.Expiry != "" {
		if exp, err := time.Parse(time.RFC3339, tok.Expiry); err == nil {
			if time.Now().UTC().Add(60 * time.Second).Before(exp) {
				return "valid"
			}
			if tok.RefreshToken != "" {
				return "refreshable"
			}
			return "expired"
		}
	}
	if tok.RefreshToken != "" {
		return "refreshable"
	}
	return "valid"
}

// StartOAuthFlow generates the Google OAuth2 consent URL and starts a single-shot loopback listener.
func (s *Service) StartOAuthFlow() (string, error) {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	db := s.db
	companyID := s.companyID
	if companyID == "" {
		companyID = defaultCompanyID
	}
	redirectURI := s.RedirectURI
	s.mu.Unlock()

	cfg, _, err := s.loadClientConfigFor(db, companyID)
	if err != nil {
		return "", err
	}

	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return "", gmailErr("generate OAuth state", err)
	}
	state := hex.EncodeToString(stateBytes)

	s.closeActiveOAuthListener()

	s.mu.Lock()
	curCompanyID := s.companyID
	if curCompanyID == "" {
		curCompanyID = defaultCompanyID
	}
	if curCompanyID != companyID {
		s.mu.Unlock()
		return "", gmailErr("active company changed while starting OAuth flow; please retry", nil)
	}
	s.pendingState = state
	s.mu.Unlock()

	authURL := s.buildAuthorizeURL(cfg.ClientID, redirectURI, state)

	parsedRedirect, err := url.Parse(redirectURI)
	if err == nil && parsedRedirect.Host != "" {
		ln, listenErr := net.Listen("tcp", parsedRedirect.Host)
		if listenErr != nil {
			return "", gmailErr(fmt.Sprintf("OAuth loopback listener could not bind to %s (port may be in use)", parsedRedirect.Host), listenErr)
		}
		flow := oauthFlowScope{
			companyID:   companyID,
			db:          db,
			userID:      sess.UserID,
			redirectURI: redirectURI,
		}
		srv, mux := s.newLoopbackServer(state, flow)
		s.mu.Lock()
		s.oauthLn = ln
		s.oauthSrv = srv
		s.mu.Unlock()
		go s.serveLoopbackCallback(ln, srv, mux, state)
	}
	return authURL, nil
}

func (s *Service) closeActiveOAuthListener() {
	s.mu.Lock()
	srv := s.oauthSrv
	ln := s.oauthLn
	s.oauthSrv = nil
	s.oauthLn = nil
	s.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = srv.Shutdown(ctx)
		cancel()
	}
	if ln != nil {
		_ = ln.Close()
	}
}

func (s *Service) buildAuthorizeURL(clientID, redirectURI, state string) string {
	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", OAuthScopes)
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("state", state)
	return s.AuthBaseURL + "?" + q.Encode()
}

func (s *Service) newLoopbackServer(expectedState string, flow oauthFlowScope) (*http.Server, *http.ServeMux) {
	mux := http.NewServeMux()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			go func() {
				time.Sleep(150 * time.Millisecond)
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = srv.Shutdown(ctx)
			}()
		}()
		code := r.URL.Query().Get("code")
		state := r.URL.Query().Get("state")
		errParam := r.URL.Query().Get("error")
		if errParam != "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, fmt.Sprintf(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>Connection Error</title><style>body{font-family:system-ui,-apple-system,sans-serif;background:#0f172a;color:#f8fafc;padding:3rem;text-align:center}h2{color:#ef4444}.box{background:#1e293b;border:1px solid #334155;border-radius:8px;padding:2rem;max-width:520px;margin:2rem auto;line-height:1.6}</style></head><body><div class="box"><h2>Authentication Canceled or Denied</h2><p>Google reported: <strong>%s</strong></p><p>You may close this tab and try again in Import Manager.</p></div></body></html>`, html.EscapeString(errParam)))
			return
		}
		if state != expectedState || code == "" {
			http.Error(w, "Invalid OAuth callback state or missing authorization code", http.StatusBadRequest)
			return
		}
		if err := s.exchangeCodeAndPersist(r.Context(), code, flow); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, fmt.Sprintf(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>Connection Failed</title><style>body{font-family:system-ui,-apple-system,sans-serif;background:#0f172a;color:#f8fafc;padding:3rem;text-align:center}h2{color:#ef4444}.box{background:#1e293b;border:1px solid #334155;border-radius:8px;padding:2rem;max-width:520px;margin:2rem auto;line-height:1.6}</style></head><body><div class="box"><h2>Authorization Incomplete</h2><p>%s</p><p>Please return to Import Manager and try again.</p></div></body></html>`, html.EscapeString(err.Error())))
			return
		}
		s.mu.Lock()
		if s.pendingState == expectedState {
			s.pendingState = ""
		}
		s.mu.Unlock()
		if s.audit != nil && flow.userID != "" && s.activeCompanyID() == flow.companyID {
			_ = s.audit.RecordTableAudit("gmail_agent", "oauth", "CONNECT", flow.userID, nil, map[string]string{"companyId": flow.companyID, "connected": "true"}, nil)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><title>Connected to Gmail</title><style>body{font-family:system-ui,-apple-system,sans-serif;background:#0f172a;color:#f8fafc;padding:3rem;text-align:center}h2{color:#22c55e}.box{background:#1e293b;border:1px solid #334155;border-radius:8px;padding:2rem;max-width:520px;margin:2rem auto;line-height:1.6}</style></head><body><div class="box"><h2>✓ Gmail Connected!</h2><p>Your Gmail account has been linked to Import Manager (read-only) for this company.</p><p style="color:#94a3b8">You may close this browser tab and return to Import Manager.</p></div></body></html>`)
	})

	return srv, mux
}

func (s *Service) serveLoopbackCallback(ln net.Listener, srv *http.Server, _ *http.ServeMux, _ string) {
	defer func() {
		_ = ln.Close()
		s.mu.Lock()
		if s.oauthLn == ln {
			s.oauthLn = nil
		}
		if s.oauthSrv == srv {
			s.oauthSrv = nil
		}
		s.mu.Unlock()
	}()

	go func() {
		time.Sleep(3 * time.Minute)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	_ = srv.Serve(ln)
}

// CompleteOAuthCode manually exchanges an authorization code for tokens (CLI/headless fallback or tests).
func (s *Service) CompleteOAuthCode(code, state string) (models.GmailOAuthStatus, error) {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return models.GmailOAuthStatus{}, err
	}
	s.mu.Lock()
	expected := s.pendingState
	if expected != "" && state != expected {
		s.mu.Unlock()
		return models.GmailOAuthStatus{}, gmailErr("state mismatch during OAuth exchange", nil)
	}
	s.pendingState = ""
	db := s.db
	companyID := s.companyID
	if companyID == "" {
		companyID = defaultCompanyID
	}
	redirectURI := s.RedirectURI
	s.mu.Unlock()
	s.closeActiveOAuthListener()

	flow := oauthFlowScope{
		companyID:   companyID,
		db:          db,
		userID:      sess.UserID,
		redirectURI: redirectURI,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.exchangeCodeAndPersist(ctx, code, flow); err != nil {
		return models.GmailOAuthStatus{}, err
	}
	if s.audit != nil && s.activeCompanyID() == companyID {
		_ = s.audit.RecordTableAudit("gmail_agent", "oauth", "CONNECT", sess.UserID, nil, map[string]string{"companyId": companyID, "connected": "true"}, nil)
	}
	return s.getOAuthStatusUnlocked(db, companyID), nil
}

// TestConnection verifies token validity (refreshing proactively or on HTTP 401) against Google userinfo.
func (s *Service) TestConnection() (models.GmailOAuthStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.security.RequirePermission(security.PermBackupSettings); err != nil {
		return models.GmailOAuthStatus{}, err
	}
	db := s.activeDB()
	companyID := s.activeCompanyID()
	tok, err := s.ensureValidAccessTokenFor(ctx, db, companyID)
	if err != nil {
		return models.GmailOAuthStatus{}, err
	}

	resp, updatedTok, err := s.doAuthorizedFor(ctx, db, companyID, tok, func(accessToken string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, s.APIBaseURL+"/oauth2/v2/userinfo", nil)
		if reqErr != nil {
			return nil, gmailErr("build userinfo request", reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return req, nil
	})
	if err != nil {
		return models.GmailOAuthStatus{}, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return models.GmailOAuthStatus{}, gmailErr(fmt.Sprintf("userinfo check HTTP %d: %s", resp.StatusCode, string(body)), nil)
	}

	var info struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(body, &info); err == nil && info.Email != "" && info.Email != updatedTok.Email {
		updatedTok.Email = info.Email
		_ = s.saveTokensForActiveCompany(companyID, updatedTok)
	}

	st := s.getOAuthStatusUnlocked(db, companyID)
	st.Message = "Gmail OAuth connection verified"
	return st, nil
}

// Disconnect removes stored Gmail OAuth tokens for the active company only.
func (s *Service) Disconnect() error {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return err
	}
	if s.secrets == nil {
		return gmailErr("credential store unavailable", nil)
	}
	s.closeActiveOAuthListener()
	companyID := s.activeCompanyID()
	if err := s.secrets.DeleteSecret(tokensAccountKeyFor(companyID)); err != nil {
		return gmailErr("disconnect account", err)
	}
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("gmail_agent", "oauth", "DISCONNECT", sess.UserID, nil, map[string]string{"companyId": companyID}, nil)
	}
	return nil
}

func (s *Service) exchangeCodeAndPersist(ctx context.Context, code string, flow oauthFlowScope) error {
	if strings.TrimSpace(code) == "" {
		return gmailErr("authorization code is required", nil)
	}
	if s.activeCompanyID() != flow.companyID {
		return gmailErr("active company changed during OAuth exchange; please retry", nil)
	}
	cfg, _, err := s.loadClientConfigFor(flow.db, flow.companyID)
	if err != nil {
		return err
	}

	redirectURI := flow.redirectURI
	if redirectURI == "" {
		redirectURI = s.RedirectURI
	}

	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	form.Set("redirect_uri", redirectURI)
	form.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return gmailErr("build token request", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return gmailErr("token exchange request failed", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return gmailErr(fmt.Sprintf("token endpoint returned HTTP %d: %s", resp.StatusCode, string(body)), nil)
	}

	var parsed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return gmailErr("parse token response", err)
	}
	if parsed.AccessToken == "" {
		return gmailErr("empty access_token from Google OAuth", nil)
	}
	if parsed.Scope != "" && !strings.Contains(parsed.Scope, "gmail.readonly") && !strings.Contains(parsed.Scope, "gmail") {
		return gmailErr("Gmail read-only permission was not granted by your Google account. In the Google sign-in consent window, please allow read-only Gmail access", nil)
	}

	expiry := time.Now().UTC().Add(time.Duration(max(parsed.ExpiresIn, 3600)) * time.Second).Format(time.RFC3339)
	tok := storedTokens{
		AccessToken:  parsed.AccessToken,
		RefreshToken: parsed.RefreshToken,
		Expiry:       expiry,
	}
	if tok.RefreshToken == "" {
		if prevTok, prevErr := s.loadTokensFor(flow.companyID); prevErr == nil && prevTok.RefreshToken != "" {
			tok.RefreshToken = prevTok.RefreshToken
		}
	}
	if email, err := s.fetchUserEmail(ctx, tok.AccessToken); err == nil {
		tok.Email = email
	}
	return s.saveTokensForActiveCompany(flow.companyID, tok)
}

func (s *Service) fetchUserEmail(ctx context.Context, accessToken string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.APIBaseURL+"/oauth2/v2/userinfo", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	var info struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", err
	}
	return info.Email, nil
}

func (s *Service) ensureValidAccessToken(ctx context.Context) (storedTokens, error) {
	return s.ensureValidAccessTokenFor(ctx, s.activeDB(), s.activeCompanyID())
}

func (s *Service) ensureValidAccessTokenFor(ctx context.Context, db *sql.DB, companyID string) (storedTokens, error) {
	tok, err := s.loadTokensFor(companyID)
	if err != nil {
		return storedTokens{}, err
	}
	if tok.Expiry != "" {
		if exp, parseErr := time.Parse(time.RFC3339, tok.Expiry); parseErr == nil {
			if time.Now().UTC().Add(60 * time.Second).Before(exp) {
				return tok, nil
			}
		}
	}
	if tok.RefreshToken == "" {
		if tok.Expiry != "" {
			if exp, parseErr := time.Parse(time.RFC3339, tok.Expiry); parseErr == nil && !time.Now().UTC().Before(exp) {
				return storedTokens{}, gmailErr("Google session expired and no refresh token is available. Please click 'Disconnect' and re-connect your Gmail account", nil)
			}
		}
		return tok, nil
	}
	return s.refreshAccessTokenFor(ctx, db, companyID, tok)
}

func (s *Service) refreshAccessTokenFor(ctx context.Context, db *sql.DB, companyID string, tok storedTokens) (storedTokens, error) {
	if tok.RefreshToken == "" {
		return storedTokens{}, gmailErr("Google session expired or unauthorized and no refresh token is available. Please Disconnect and re-connect", nil)
	}
	if s.activeCompanyID() != companyID {
		return storedTokens{}, gmailErr("active company changed during token refresh; please retry", nil)
	}
	cfg, _, err := s.loadClientConfigFor(db, companyID)
	if err != nil {
		return storedTokens{}, err
	}

	form := url.Values{}
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	form.Set("refresh_token", tok.RefreshToken)
	form.Set("grant_type", "refresh_token")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return storedTokens{}, gmailErr("build refresh request", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return storedTokens{}, gmailErr("refresh token request failed", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if strings.Contains(string(body), "invalid_grant") {
			return storedTokens{}, gmailErr("Google session expired or revoked. Please click 'Disconnect' and re-connect your Gmail account", nil)
		}
		return storedTokens{}, gmailErr(fmt.Sprintf("refresh HTTP %d: %s", resp.StatusCode, string(body)), nil)
	}

	var parsed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.AccessToken == "" {
		return storedTokens{}, gmailErr("parse refresh response", err)
	}
	tok.AccessToken = parsed.AccessToken
	if parsed.RefreshToken != "" {
		tok.RefreshToken = parsed.RefreshToken
	}
	tok.Expiry = time.Now().UTC().Add(time.Duration(max(parsed.ExpiresIn, 3600)) * time.Second).Format(time.RFC3339)
	if err := s.saveTokensForActiveCompany(companyID, tok); err != nil {
		return storedTokens{}, err
	}
	return tok, nil
}

// doAuthorized executes an HTTP request and retries once with a refreshed token on HTTP 401.
func (s *Service) doAuthorized(ctx context.Context, tok storedTokens, makeReq func(accessToken string) (*http.Request, error)) (*http.Response, storedTokens, error) {
	return s.doAuthorizedFor(ctx, s.activeDB(), s.activeCompanyID(), tok, makeReq)
}

func (s *Service) doAuthorizedFor(ctx context.Context, db *sql.DB, companyID string, tok storedTokens, makeReq func(accessToken string) (*http.Request, error)) (*http.Response, storedTokens, error) {
	req, err := makeReq(tok.AccessToken)
	if err != nil {
		return nil, tok, err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, tok, err
	}
	if resp.StatusCode == http.StatusUnauthorized && tok.RefreshToken != "" {
		_ = resp.Body.Close()
		refreshed, rErr := s.refreshAccessTokenFor(ctx, db, companyID, tok)
		if rErr != nil {
			return nil, tok, rErr
		}
		tok = refreshed
		retryReq, reqErr := makeReq(tok.AccessToken)
		if reqErr != nil {
			return nil, tok, reqErr
		}
		resp, err = s.httpClient.Do(retryReq)
		if err != nil {
			return nil, tok, err
		}
	}
	return resp, tok, nil
}

func (s *Service) loadClientConfigFor(db *sql.DB, companyID string) (oauthClientConfig, bool, error) {
	if s.secrets == nil {
		return oauthClientConfig{}, false, gmailErr("credential store unavailable", nil)
	}
	raw, err := s.secrets.GetSecret(clientAccountKeyFor(companyID))
	if err == nil {
		var cfg oauthClientConfig
		if uErr := json.Unmarshal([]byte(raw), &cfg); uErr != nil {
			return oauthClientConfig{}, false, gmailErr("parse client config", uErr)
		}
		if strings.TrimSpace(cfg.ClientID) != "" && strings.TrimSpace(cfg.ClientSecret) != "" {
			return cfg, false, nil
		}
	} else if !errors.Is(err, crypto.ErrSecretNotFound) {
		return oauthClientConfig{}, false, gmailErr("read client config", err)
	}

	appCfg, cfgErr := loadConfigFromDB(db)
	if cfgErr == nil && appCfg.ReuseDriveOAuthClient {
		driveRaw, dErr := s.secrets.GetSecret(crypto.GoogleDriveOAuthClientAccount)
		if dErr == nil {
			var driveCfg oauthClientConfig
			if uErr := json.Unmarshal([]byte(driveRaw), &driveCfg); uErr != nil {
				return oauthClientConfig{}, true, gmailErr("parse shared Google Drive client config", uErr)
			}
			if strings.TrimSpace(driveCfg.ClientID) != "" && strings.TrimSpace(driveCfg.ClientSecret) != "" {
				return driveCfg, true, nil
			}
		} else if !errors.Is(dErr, crypto.ErrSecretNotFound) {
			return oauthClientConfig{}, true, gmailErr("read shared Google Drive client config", dErr)
		}
	}

	return oauthClientConfig{}, false, gmailErr("Gmail OAuth client credentials not configured", nil)
}

func (s *Service) loadTokensFor(companyID string) (storedTokens, error) {
	if s.secrets == nil {
		return storedTokens{}, gmailErr("credential store unavailable", nil)
	}
	raw, err := s.secrets.GetSecret(tokensAccountKeyFor(companyID))
	if err != nil {
		if errors.Is(err, crypto.ErrSecretNotFound) {
			return storedTokens{}, gmailErr("Gmail account is not connected", nil)
		}
		return storedTokens{}, gmailErr("read OAuth tokens", err)
	}
	var tok storedTokens
	if err := json.Unmarshal([]byte(raw), &tok); err != nil {
		return storedTokens{}, gmailErr("parse OAuth tokens", err)
	}
	return tok, nil
}

func (s *Service) saveTokensForActiveCompany(expectedCompanyID string, tok storedTokens) error {
	if s.secrets == nil {
		return gmailErr("credential store unavailable", nil)
	}
	raw, err := json.Marshal(tok)
	if err != nil {
		return gmailErr("encode OAuth tokens", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	curCompanyID := s.companyID
	if curCompanyID == "" {
		curCompanyID = defaultCompanyID
	}
	if curCompanyID != expectedCompanyID {
		return gmailErr("active company changed during OAuth exchange; please retry", nil)
	}
	if err := s.secrets.SetSecret(tokensAccountKeyFor(expectedCompanyID), string(raw)); err != nil {
		return gmailErr("persist OAuth tokens", err)
	}
	return nil
}
