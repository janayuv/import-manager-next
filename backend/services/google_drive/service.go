package google_drive

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	DefaultRedirectURI    = "http://127.0.0.1:8765/callback"
	DefaultFolderName     = "ImportManagerBackups"
	DefaultRetentionLimit = 30
	DefaultAuthBaseURL    = "https://accounts.google.com/o/oauth2/v2/auth"
	DefaultTokenURL       = "https://oauth2.googleapis.com/token"
	DefaultAPIBaseURL     = "https://www.googleapis.com"
	OAuthScopes           = "https://www.googleapis.com/auth/drive https://www.googleapis.com/auth/userinfo.email"
)

type oauthClientConfig struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type storedTokens struct {
	AccessToken      string            `json:"accessToken"`
	RefreshToken     string            `json:"refreshToken"`
	Expiry           string            `json:"expiry"`
	Email            string            `json:"email"`
	FolderID         string            `json:"folderId"`
	CompanyFolderIDs map[string]string `json:"companyFolderIds,omitempty"`
}

// ActiveCompanyProvider resolves the currently active company metadata.
type ActiveCompanyProvider interface {
	GetActiveCompany() (models.Company, error)
}

// Service manages Google Drive OAuth2 loopback authorization and encrypted backup cloud synchronization.
type Service struct {
	db              *sql.DB
	security        *security.Service
	audit           *audit.Service
	secrets         crypto.SecretStore
	companyProvider ActiveCompanyProvider
	backupsDir      string
	httpClient      *http.Client
	AuthBaseURL     string
	TokenURL        string
	APIBaseURL      string
	RedirectURI     string

	mu            sync.Mutex
	pendingState  string
	oauthSrv      *http.Server
	oauthLn       net.Listener
	activeUploads atomic.Int32
}

// IsUploadRunning returns true while a Google Drive backup upload is in progress.
func (s *Service) IsUploadRunning() bool {
	return s.activeUploads.Load() > 0
}

// NewService creates a Google Drive sync service.
func NewService(db *sql.DB, sec *security.Service, aud *audit.Service, secrets crypto.SecretStore, backupsDir string) *Service {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	return &Service{
		db:          db,
		security:    sec,
		audit:       aud,
		secrets:     secrets,
		backupsDir:  backupsDir,
		httpClient:  &http.Client{Transport: transport},
		AuthBaseURL: DefaultAuthBaseURL,
		TokenURL:    DefaultTokenURL,
		APIBaseURL:  DefaultAPIBaseURL,
		RedirectURI: DefaultRedirectURI,
	}
}

// SetDB rebinds the service to an active database handle.
func (s *Service) SetDB(db *sql.DB) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db = db
}

// SetCompanyProvider attaches the active company provider so Drive backups are isolated per company.
func (s *Service) SetCompanyProvider(provider ActiveCompanyProvider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.companyProvider = provider
}

func sanitizeDriveCompanySlug(shortCode string) string {
	upper := strings.ToUpper(strings.TrimSpace(shortCode))
	var b strings.Builder
	for _, r := range upper {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "PRIMARY"
	}
	return b.String()
}

func (s *Service) activeCompanySlug() string {
	s.mu.Lock()
	db := s.db
	provider := s.companyProvider
	s.mu.Unlock()

	if ident, err := transactions.ReadCompanyIdentity(db); err == nil && ident != nil && strings.TrimSpace(ident.ShortCode) != "" {
		return sanitizeDriveCompanySlug(ident.ShortCode)
	}
	if provider != nil {
		if activeComp, err := provider.GetActiveCompany(); err == nil && strings.TrimSpace(activeComp.ShortCode) != "" {
			return sanitizeDriveCompanySlug(activeComp.ShortCode)
		}
	}
	return "PRIMARY"
}

func gdriveErr(msg string, err error) error {
	if err != nil {
		return fmt.Errorf("GDRIVE_ERROR: %s: %w", msg, err)
	}
	return fmt.Errorf("GDRIVE_ERROR: %s", msg)
}

func formatDriveAPIError(action string, statusCode int, body []byte) error {
	raw := string(body)
	if statusCode == http.StatusForbidden || statusCode == http.StatusUnauthorized {
		if strings.Contains(raw, "ACCESS_TOKEN_SCOPE_INSUFFICIENT") || strings.Contains(raw, "insufficientPermissions") {
			return gdriveErr("Google Drive permission missing on your account. Please click 'Disconnect' and re-connect, and make sure to check the 'See, edit, create, and delete all your Google Drive files' checkbox during Google sign-in", nil)
		}
		if strings.Contains(raw, "invalid_grant") || strings.Contains(raw, "Token has been expired or revoked") {
			return gdriveErr("Google session expired or revoked. Please click 'Disconnect' and re-connect your Google account", nil)
		}
	}
	return gdriveErr(fmt.Sprintf("%s HTTP %d: %s", action, statusCode, raw), nil)
}

// SaveClientConfig persists Google OAuth2 desktop client credentials in Windows Credential Manager.
func (s *Service) SaveClientConfig(input models.GoogleDriveConfigInput) error {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.ClientID) == "" || strings.TrimSpace(input.ClientSecret) == "" {
		return gdriveErr("client_id and client_secret are required", nil)
	}
	raw, err := json.Marshal(oauthClientConfig{
		ClientID:     strings.TrimSpace(input.ClientID),
		ClientSecret: strings.TrimSpace(input.ClientSecret),
	})
	if err != nil {
		return gdriveErr("marshal client config", err)
	}
	if err := s.secrets.SetSecret(crypto.GoogleDriveOAuthClientAccount, string(raw)); err != nil {
		return gdriveErr("save client config", err)
	}
	_ = s.audit.RecordTableAudit("google_drive", "client_config", "UPSERT", sess.UserID, nil, map[string]string{"configured": "true"}, nil)
	return nil
}

// GetStatus returns current Google Drive client & OAuth connection status.
func (s *Service) GetStatus() (models.GoogleDriveStatus, error) {
	if _, err := s.security.RequireAnyPermission(security.PermBackupCreate, security.PermBackupRestore, security.PermBackupSettings); err != nil {
		return models.GoogleDriveStatus{}, err
	}
	slug := s.activeCompanySlug()
	status := models.GoogleDriveStatus{
		FolderName:     fmt.Sprintf("%s/%s", DefaultFolderName, slug),
		RetentionLimit: DefaultRetentionLimit,
		TokenStatus:    "disconnected",
	}
	if _, err := s.loadClientConfig(); err == nil {
		status.HasClientConfig = true
	}
	if tok, err := s.loadTokens(); err == nil && tok.AccessToken != "" {
		status.Connected = true
		status.AccountEmail = tok.Email
		status.FolderID = tok.FolderID
		if tok.CompanyFolderIDs != nil && tok.CompanyFolderIDs[slug] != "" {
			status.FolderID = tok.CompanyFolderIDs[slug]
		}
		status.TokenExpiry = tok.Expiry
		status.TokenStatus = computeTokenStatus(tok)
	}
	return status, nil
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

// TestConnection verifies token validity (refreshing if needed) and confirms the Drive backup folder is accessible.
func (s *Service) TestConnection() (models.GoogleDriveStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.security.RequireAnyPermission(security.PermBackupCreate, security.PermBackupRestore, security.PermBackupSettings); err != nil {
		return models.GoogleDriveStatus{}, err
	}
	tok, err := s.ensureValidAccessToken(ctx)
	if err != nil {
		return models.GoogleDriveStatus{}, err
	}
	if _, _, err := s.ensureCompanyBackupFolder(ctx, &tok); err != nil {
		return models.GoogleDriveStatus{}, err
	}
	return s.GetStatus()
}

// Disconnect removes stored OAuth tokens from Credential Manager.
func (s *Service) Disconnect() error {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return err
	}
	if err := s.secrets.DeleteSecret(crypto.GoogleDriveTokensAccount); err != nil {
		return gdriveErr("disconnect account", err)
	}
	_ = s.audit.RecordTableAudit("google_drive", "oauth", "DISCONNECT", sess.UserID, nil, nil, nil)
	return nil
}

// StartOAuthFlow generates the Google consent URL and spins up a single-shot 127.0.0.1:8765 callback listener.
func (s *Service) StartOAuthFlow() (string, error) {
	if _, err := s.security.RequirePermission(security.PermBackupSettings); err != nil {
		return "", err
	}
	cfg, err := s.loadClientConfig()
	if err != nil {
		return "", err
	}

	stateBytes := make([]byte, 16)
	_, _ = rand.Read(stateBytes)
	state := hex.EncodeToString(stateBytes)

	s.closeActiveOAuthListener()

	s.mu.Lock()
	s.pendingState = state
	s.mu.Unlock()

	authURL := s.buildAuthorizeURL(cfg.ClientID, s.RedirectURI, state)

	parsedRedirect, err := url.Parse(s.RedirectURI)
	if err == nil && parsedRedirect.Host != "" {
		ln, listenErr := net.Listen("tcp", parsedRedirect.Host)
		if listenErr != nil {
			return "", gdriveErr(fmt.Sprintf("OAuth loopback listener could not bind to %s (port may be in use)", parsedRedirect.Host), listenErr)
		}
		go s.serveLoopbackCallback(ln, state)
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

func (s *Service) serveLoopbackCallback(ln net.Listener, expectedState string) {
	mux := http.NewServeMux()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	s.mu.Lock()
	s.oauthLn = ln
	s.oauthSrv = srv
	s.mu.Unlock()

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
		if err := s.exchangeCodeAndPersist(r.Context(), code); err != nil {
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
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><title>Connected to Google Drive</title><style>body{font-family:system-ui,-apple-system,sans-serif;background:#0f172a;color:#f8fafc;padding:3rem;text-align:center}h2{color:#22c55e}.box{background:#1e293b;border:1px solid #334155;border-radius:8px;padding:2rem;max-width:520px;margin:2rem auto;line-height:1.6}</style></head><body><div class="box"><h2>✓ Google Drive Connected!</h2><p>Your Google Drive account has been successfully linked to Import Manager for backups.</p><p style="color:#94a3b8">You may close this browser tab and return to Import Manager.</p></div></body></html>`)
	})

	go func() {
		time.Sleep(3 * time.Minute)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	_ = srv.Serve(ln)
}

// CompleteOAuthCode manually exchanges an authorization code (used in headless/CLI fallback or tests).
func (s *Service) CompleteOAuthCode(code, state string) (models.GoogleDriveStatus, error) {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return models.GoogleDriveStatus{}, err
	}
	s.mu.Lock()
	expected := s.pendingState
	if expected != "" && state != "" && state != expected {
		s.mu.Unlock()
		return models.GoogleDriveStatus{}, gdriveErr("state mismatch during OAuth exchange", nil)
	}
	s.pendingState = ""
	s.mu.Unlock()
	s.closeActiveOAuthListener()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.exchangeCodeAndPersist(ctx, code); err != nil {
		return models.GoogleDriveStatus{}, err
	}
	_ = s.audit.RecordTableAudit("google_drive", "oauth", "CONNECT", sess.UserID, nil, map[string]string{"connected": "true"}, nil)
	return s.GetStatus()
}

func (s *Service) exchangeCodeAndPersist(ctx context.Context, code string) error {
	if strings.TrimSpace(code) == "" {
		return gdriveErr("authorization code is required", nil)
	}
	cfg, err := s.loadClientConfig()
	if err != nil {
		return err
	}

	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	form.Set("redirect_uri", s.RedirectURI)
	form.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return gdriveErr("build token request", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return gdriveErr("token exchange request failed", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return gdriveErr(fmt.Sprintf("token endpoint returned HTTP %d: %s", resp.StatusCode, string(body)), nil)
	}

	var parsed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return gdriveErr("parse token response", err)
	}
	if parsed.AccessToken == "" {
		return gdriveErr("empty access_token from Google OAuth", nil)
	}
	if parsed.Scope != "" && !strings.Contains(parsed.Scope, "drive") {
		return gdriveErr("Google Drive permission was not granted by your Google account. In the Google sign-in consent window, you must check the box to allow Google Drive access", nil)
	}

	expiry := time.Now().UTC().Add(time.Duration(max(parsed.ExpiresIn, 3600)) * time.Second).Format(time.RFC3339)
	tok := storedTokens{
		AccessToken:  parsed.AccessToken,
		RefreshToken: parsed.RefreshToken,
		Expiry:       expiry,
	}
	if tok.RefreshToken == "" {
		if prevTok, prevErr := s.loadTokens(); prevErr == nil && prevTok.RefreshToken != "" {
			tok.RefreshToken = prevTok.RefreshToken
		}
	}
	if email, err := s.fetchUserEmail(ctx, tok.AccessToken); err == nil {
		tok.Email = email
	}
	return s.saveTokens(tok)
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
	tok, err := s.loadTokens()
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
				return storedTokens{}, gdriveErr("Google session expired and no refresh token is available. Please click 'Disconnect' and re-connect your Google account", nil)
			}
		}
		return tok, nil
	}
	return s.refreshAccessToken(ctx, tok)
}

func (s *Service) refreshAccessToken(ctx context.Context, tok storedTokens) (storedTokens, error) {
	if tok.RefreshToken == "" {
		return storedTokens{}, gdriveErr("Google session expired or unauthorized and no refresh token is available. Please Disconnect and re-connect", nil)
	}
	cfg, err := s.loadClientConfig()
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
		return storedTokens{}, gdriveErr("build refresh request", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return storedTokens{}, gdriveErr("refresh token request failed", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if strings.Contains(string(body), "invalid_grant") {
			return storedTokens{}, gdriveErr("Google session expired or revoked. Please click 'Disconnect' and re-connect your Google account", nil)
		}
		return storedTokens{}, gdriveErr(fmt.Sprintf("refresh HTTP %d: %s", resp.StatusCode, string(body)), nil)
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.AccessToken == "" {
		return storedTokens{}, gdriveErr("parse refresh response", err)
	}
	tok.AccessToken = parsed.AccessToken
	tok.Expiry = time.Now().UTC().Add(time.Duration(max(parsed.ExpiresIn, 3600)) * time.Second).Format(time.RFC3339)
	_ = s.saveTokens(tok)
	return tok, nil
}

// doAuthorized executes an HTTP request and retries once with a refreshed token on HTTP 401.
func (s *Service) doAuthorized(ctx context.Context, tok storedTokens, makeReq func(accessToken string) (*http.Request, error)) (*http.Response, storedTokens, error) {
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
		refreshed, rErr := s.refreshAccessToken(ctx, tok)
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

func (s *Service) ensureBackupFolder(ctx context.Context, tok *storedTokens) (string, error) {
	if tok.FolderID != "" {
		return tok.FolderID, nil
	}
	query := url.QueryEscape(fmt.Sprintf("name='%s' and mimeType='application/vnd.google-apps.folder' and trashed=false", DefaultFolderName))
	listURL := fmt.Sprintf("%s/drive/v3/files?q=%s&fields=files(id,name)", s.APIBaseURL, query)
	resp, updatedTok, err := s.doAuthorized(ctx, *tok, func(accessToken string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
		if reqErr != nil {
			return nil, gdriveErr("build folder lookup request", reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return req, nil
	})
	*tok = updatedTok
	if err != nil {
		return "", gdriveErr("folder lookup failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return "", formatDriveAPIError("folder lookup", resp.StatusCode, body)
	}

	var listResp struct {
		Files []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listResp); err == nil && len(listResp.Files) > 0 {
		tok.FolderID = listResp.Files[0].ID
		_ = s.saveTokens(*tok)
		return tok.FolderID, nil
	}

	metaBody, _ := json.Marshal(map[string]any{
		"name":     DefaultFolderName,
		"mimeType": "application/vnd.google-apps.folder",
	})
	createResp, updatedTok, err := s.doAuthorized(ctx, *tok, func(accessToken string) (*http.Request, error) {
		createReq, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, s.APIBaseURL+"/drive/v3/files?fields=id", bytes.NewReader(metaBody))
		if reqErr != nil {
			return nil, gdriveErr("build create folder request", reqErr)
		}
		createReq.Header.Set("Authorization", "Bearer "+accessToken)
		createReq.Header.Set("Content-Type", "application/json")
		return createReq, nil
	})
	*tok = updatedTok
	if err != nil {
		return "", gdriveErr("create backup folder failed", err)
	}
	defer createResp.Body.Close()
	if createResp.StatusCode < 200 || createResp.StatusCode >= 300 {
		body, _ := io.ReadAll(createResp.Body)
		return "", formatDriveAPIError("create folder", createResp.StatusCode, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil || created.ID == "" {
		return "", gdriveErr("parse created folder id", err)
	}
	tok.FolderID = created.ID
	_ = s.saveTokens(*tok)
	return created.ID, nil
}

func (s *Service) ensureCompanyBackupFolder(ctx context.Context, tok *storedTokens) (string, string, error) {
	rootID, err := s.ensureBackupFolder(ctx, tok)
	if err != nil {
		return "", "", err
	}
	slug := s.activeCompanySlug()
	if tok.CompanyFolderIDs != nil && tok.CompanyFolderIDs[slug] != "" {
		return tok.CompanyFolderIDs[slug], slug, nil
	}

	query := url.QueryEscape(fmt.Sprintf("name='%s' and '%s' in parents and mimeType='application/vnd.google-apps.folder' and trashed=false", slug, rootID))
	listURL := fmt.Sprintf("%s/drive/v3/files?q=%s&fields=files(id,name)", s.APIBaseURL, query)
	resp, updatedTok, err := s.doAuthorized(ctx, *tok, func(accessToken string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
		if reqErr != nil {
			return nil, gdriveErr("build company folder lookup request", reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return req, nil
	})
	*tok = updatedTok
	if err != nil {
		return "", slug, gdriveErr("company folder lookup failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return "", slug, formatDriveAPIError("company folder lookup", resp.StatusCode, body)
	}

	var listResp struct {
		Files []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listResp); err == nil && len(listResp.Files) > 0 {
		if tok.CompanyFolderIDs == nil {
			tok.CompanyFolderIDs = make(map[string]string)
		}
		tok.CompanyFolderIDs[slug] = listResp.Files[0].ID
		_ = s.saveTokens(*tok)
		return tok.CompanyFolderIDs[slug], slug, nil
	}

	metaBody, _ := json.Marshal(map[string]any{
		"name":     slug,
		"mimeType": "application/vnd.google-apps.folder",
		"parents":  []string{rootID},
	})
	createResp, updatedTok, err := s.doAuthorized(ctx, *tok, func(accessToken string) (*http.Request, error) {
		createReq, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, s.APIBaseURL+"/drive/v3/files?fields=id", bytes.NewReader(metaBody))
		if reqErr != nil {
			return nil, gdriveErr("build create company folder request", reqErr)
		}
		createReq.Header.Set("Authorization", "Bearer "+accessToken)
		createReq.Header.Set("Content-Type", "application/json")
		return createReq, nil
	})
	*tok = updatedTok
	if err != nil {
		return "", slug, gdriveErr("create company backup folder failed", err)
	}
	defer createResp.Body.Close()
	if createResp.StatusCode < 200 || createResp.StatusCode >= 300 {
		body, _ := io.ReadAll(createResp.Body)
		return "", slug, formatDriveAPIError("create company folder", createResp.StatusCode, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil || created.ID == "" {
		return "", slug, gdriveErr("parse created company folder id", err)
	}
	if tok.CompanyFolderIDs == nil {
		tok.CompanyFolderIDs = make(map[string]string)
	}
	tok.CompanyFolderIDs[slug] = created.ID
	_ = s.saveTokens(*tok)
	return created.ID, slug, nil
}

// UploadBackup uploads a local encrypted backup file into Google Drive's ImportManagerBackups folder
// and enforces retention of at most 30 cloud backups.
func (s *Service) UploadBackup(localFilePath string) (models.GoogleDriveRemoteFile, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	sess, err := s.security.RequirePermission(security.PermBackupCreate)
	if err != nil {
		return models.GoogleDriveRemoteFile{}, err
	}
	return s.uploadBackupInternal(ctx, sess.UserID, localFilePath)
}

// UploadScheduledBackup uploads an encrypted backup file from background schedulers without requiring an interactive user session.
func (s *Service) UploadScheduledBackup(ctx context.Context, actor, localFilePath string) (models.GoogleDriveRemoteFile, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
	}
	return s.uploadBackupInternal(ctx, actor, localFilePath)
}

func (s *Service) uploadBackupInternal(ctx context.Context, actor, localFilePath string) (models.GoogleDriveRemoteFile, error) {
	s.activeUploads.Add(1)
	defer s.activeUploads.Add(-1)

	tok, err := s.ensureValidAccessToken(ctx)
	if err != nil {
		return models.GoogleDriveRemoteFile{}, err
	}
	folderID, slug, err := s.ensureCompanyBackupFolder(ctx, &tok)
	if err != nil {
		return models.GoogleDriveRemoteFile{}, err
	}

	payload, err := os.ReadFile(localFilePath)
	if err != nil {
		return models.GoogleDriveRemoteFile{}, gdriveErr("read local backup file", err)
	}
	filename := filepath.Base(localFilePath)

	uploadOnce := func(curTok storedTokens, targetFolderID string) (*http.Response, storedTokens, error) {
		var bodyBuf bytes.Buffer
		writer := multipart.NewWriter(&bodyBuf)
		metaHeader := make(textproto.MIMEHeader)
		metaHeader.Set("Content-Type", "application/json; charset=UTF-8")
		metaPart, err := writer.CreatePart(metaHeader)
		if err != nil {
			return nil, curTok, gdriveErr("create metadata part", err)
		}
		metaJSON, _ := json.Marshal(map[string]any{
			"name":    filename,
			"parents": []string{targetFolderID},
		})
		_, _ = metaPart.Write(metaJSON)

		mediaHeader := make(textproto.MIMEHeader)
		mediaHeader.Set("Content-Type", "application/octet-stream")
		mediaPart, err := writer.CreatePart(mediaHeader)
		if err != nil {
			return nil, curTok, gdriveErr("create media part", err)
		}
		_, _ = mediaPart.Write(payload)
		_ = writer.Close()

		boundary := writer.Boundary()
		bodyBytes := bodyBuf.Bytes()
		uploadURL := s.APIBaseURL + "/upload/drive/v3/files?uploadType=multipart&fields=id,name,size,createdTime,modifiedTime"
		return s.doAuthorized(ctx, curTok, func(accessToken string) (*http.Request, error) {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, bytes.NewReader(bodyBytes))
			if reqErr != nil {
				return nil, gdriveErr("build upload request", reqErr)
			}
			req.Header.Set("Authorization", "Bearer "+accessToken)
			req.Header.Set("Content-Type", "multipart/related; boundary="+boundary)
			return req, nil
		})
	}

	resp, tok, err := uploadOnce(tok, folderID)
	if err != nil {
		return models.GoogleDriveRemoteFile{}, gdriveErr("upload request failed", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		_ = resp.Body.Close()
		// Cached folderID may have been deleted/trashed in Drive; clear and recreate folder once.
		if tok.CompanyFolderIDs != nil {
			delete(tok.CompanyFolderIDs, slug)
		}
		tok.FolderID = ""
		_ = s.saveTokens(tok)
		if newFolderID, _, fErr := s.ensureCompanyBackupFolder(ctx, &tok); fErr == nil {
			folderID = newFolderID
			resp, tok, err = uploadOnce(tok, folderID)
			if err != nil {
				return models.GoogleDriveRemoteFile{}, gdriveErr("upload retry failed", err)
			}
		}
	}
	defer resp.Body.Close()

	rawResp, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return models.GoogleDriveRemoteFile{}, formatDriveAPIError("upload", resp.StatusCode, rawResp)
	}

	var uploaded struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Size         string `json:"size"`
		CreatedTime  string `json:"createdTime"`
		ModifiedTime string `json:"modifiedTime"`
	}
	if err := json.Unmarshal(rawResp, &uploaded); err != nil {
		return models.GoogleDriveRemoteFile{}, gdriveErr("parse upload response", err)
	}
	sizeVal, _ := strconv.ParseInt(uploaded.Size, 10, 64)
	if sizeVal == 0 {
		sizeVal = int64(len(payload))
	}

	remote := models.GoogleDriveRemoteFile{
		ID:           uploaded.ID,
		Name:         uploaded.Name,
		SizeBytes:    sizeVal,
		CreatedTime:  uploaded.CreatedTime,
		ModifiedTime: uploaded.ModifiedTime,
		Locator:      "gdrive:" + uploaded.ID,
	}

	_ = s.enforceRetention(ctx, tok, folderID)
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("google_drive", uploaded.ID, "UPLOAD", actor, nil, remote, nil)
	}
	return remote, nil
}

// ListBackups lists encrypted backups inside the ImportManagerBackups Google Drive folder.
func (s *Service) ListBackups() ([]models.GoogleDriveRemoteFile, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.security.RequireAnyPermission(security.PermBackupCreate, security.PermBackupRestore); err != nil {
		return nil, err
	}
	tok, err := s.ensureValidAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	folderID, _, err := s.ensureCompanyBackupFolder(ctx, &tok)
	if err != nil {
		return nil, err
	}
	return s.listFolderFiles(ctx, tok, folderID)
}

func (s *Service) listFolderFiles(ctx context.Context, tok storedTokens, folderID string) ([]models.GoogleDriveRemoteFile, error) {
	q := url.QueryEscape(fmt.Sprintf("'%s' in parents and trashed=false", folderID))
	var out []models.GoogleDriveRemoteFile
	pageToken := ""

	for {
		listURL := fmt.Sprintf("%s/drive/v3/files?q=%s&pageSize=100&orderBy=createdTime%%20desc&fields=nextPageToken,files(id,name,mimeType,size,createdTime,modifiedTime)", s.APIBaseURL, q)
		if pageToken != "" {
			listURL += "&pageToken=" + url.QueryEscape(pageToken)
		}
		resp, updatedTok, err := s.doAuthorized(ctx, tok, func(accessToken string) (*http.Request, error) {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
			if reqErr != nil {
				return nil, gdriveErr("build list request", reqErr)
			}
			req.Header.Set("Authorization", "Bearer "+accessToken)
			return req, nil
		})
		tok = updatedTok
		if err != nil {
			return nil, gdriveErr("list remote backups failed", err)
		}

		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, formatDriveAPIError("list remote backups", resp.StatusCode, body)
		}
		var parsed struct {
			NextPageToken string `json:"nextPageToken"`
			Files         []struct {
				ID           string `json:"id"`
				Name         string `json:"name"`
				MimeType     string `json:"mimeType"`
				Size         string `json:"size"`
				CreatedTime  string `json:"createdTime"`
				ModifiedTime string `json:"modifiedTime"`
			} `json:"files"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, gdriveErr("parse drive file list", err)
		}
		for _, f := range parsed.Files {
			if f.MimeType == "application/vnd.google-apps.folder" {
				continue
			}
			sz, _ := strconv.ParseInt(f.Size, 10, 64)
			out = append(out, models.GoogleDriveRemoteFile{
				ID:           f.ID,
				Name:         f.Name,
				SizeBytes:    sz,
				CreatedTime:  f.CreatedTime,
				ModifiedTime: f.ModifiedTime,
				Locator:      "gdrive:" + f.ID,
			})
		}
		if parsed.NextPageToken == "" || parsed.NextPageToken == pageToken {
			break
		}
		pageToken = parsed.NextPageToken
	}

	if out == nil {
		out = []models.GoogleDriveRemoteFile{}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedTime > out[j].CreatedTime
	})
	return out, nil
}

func (s *Service) enforceRetention(ctx context.Context, tok storedTokens, folderID string) error {
	files, err := s.listFolderFiles(ctx, tok, folderID)
	if err != nil {
		return err
	}
	var backupFiles []models.GoogleDriveRemoteFile
	for _, f := range files {
		lower := strings.ToLower(f.Name)
		if strings.HasSuffix(lower, ".imbk2") || strings.HasSuffix(lower, ".imbk1") {
			backupFiles = append(backupFiles, f)
		}
	}
	if len(backupFiles) <= DefaultRetentionLimit {
		return nil
	}
	for _, extra := range backupFiles[DefaultRetentionLimit:] {
		resp, updatedTok, err := s.doAuthorized(ctx, tok, func(accessToken string) (*http.Request, error) {
			delReq, reqErr := http.NewRequestWithContext(ctx, http.MethodDelete, s.APIBaseURL+"/drive/v3/files/"+url.PathEscape(extra.ID), nil)
			if reqErr != nil {
				return nil, reqErr
			}
			delReq.Header.Set("Authorization", "Bearer "+accessToken)
			return delReq, nil
		})
		tok = updatedTok
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}
	return nil
}

// DownloadBackup downloads a cloud backup (accepts raw fileId or "gdrive:<fileId>") into local backupsDir.
func (s *Service) DownloadBackup(fileIDOrLocator, targetFilename string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	sess, err := s.security.RequirePermission(security.PermBackupRestore)
	if err != nil {
		return "", err
	}
	fileID := strings.TrimPrefix(strings.TrimSpace(fileIDOrLocator), "gdrive:")
	if fileID == "" {
		return "", gdriveErr("file id or gdrive:<id> locator is required", nil)
	}
	tok, err := s.ensureValidAccessToken(ctx)
	if err != nil {
		return "", err
	}

	dlURL := fmt.Sprintf("%s/drive/v3/files/%s?alt=media", s.APIBaseURL, url.PathEscape(fileID))
	resp, _, err := s.doAuthorized(ctx, tok, func(accessToken string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
		if reqErr != nil {
			return nil, gdriveErr("build download request", reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return req, nil
	})
	if err != nil {
		return "", gdriveErr("download request failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return "", formatDriveAPIError("download backup", resp.StatusCode, body)
	}
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", gdriveErr("read download payload", err)
	}

	companyDir := filepath.Join(s.backupsDir, s.activeCompanySlug())
	if err := os.MkdirAll(companyDir, 0o700); err != nil {
		return "", err
	}
	name := filepath.Base(strings.TrimSpace(targetFilename))
	if name == "" || name == "." {
		name = fmt.Sprintf("gdrive_%s.imbk2", fileID)
	}
	outPath := filepath.Join(companyDir, name)
	if err := os.WriteFile(outPath, payload, 0o600); err != nil {
		return "", gdriveErr("save downloaded backup", err)
	}
	_, _ = crypto.WriteSidecarSHA256(outPath, payload)
	_ = s.audit.RecordTableAudit("google_drive", fileID, "DOWNLOAD", sess.UserID, nil, map[string]string{"localPath": outPath}, nil)
	return outPath, nil
}

// DeleteBackup deletes a cloud backup file from Google Drive (accepts raw fileId or "gdrive:<fileId>").
func (s *Service) DeleteBackup(fileIDOrLocator string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sess, err := s.security.RequirePermission(security.PermBackupCreate)
	if err != nil {
		return err
	}
	fileID := strings.TrimPrefix(strings.TrimSpace(fileIDOrLocator), "gdrive:")
	if fileID == "" {
		return gdriveErr("file id or gdrive:<id> locator is required", nil)
	}
	tok, err := s.ensureValidAccessToken(ctx)
	if err != nil {
		return err
	}

	delURL := fmt.Sprintf("%s/drive/v3/files/%s", s.APIBaseURL, url.PathEscape(fileID))
	resp, _, err := s.doAuthorized(ctx, tok, func(accessToken string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodDelete, delURL, nil)
		if reqErr != nil {
			return nil, gdriveErr("build delete request", reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return req, nil
	})
	if err != nil {
		return gdriveErr("delete remote backup failed", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return formatDriveAPIError("delete backup", resp.StatusCode, body)
	}

	_ = s.audit.RecordTableAudit("google_drive", fileID, "DELETE", sess.UserID, nil, nil, nil)
	return nil
}

func (s *Service) loadClientConfig() (oauthClientConfig, error) {
	if s.secrets == nil {
		return oauthClientConfig{}, gdriveErr("credential store unavailable", nil)
	}
	raw, err := s.secrets.GetSecret(crypto.GoogleDriveOAuthClientAccount)
	if err != nil {
		if errors.Is(err, crypto.ErrSecretNotFound) {
			return oauthClientConfig{}, gdriveErr("Google OAuth client credentials not configured", nil)
		}
		return oauthClientConfig{}, gdriveErr("read client config", err)
	}
	var cfg oauthClientConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return oauthClientConfig{}, gdriveErr("parse client config", err)
	}
	return cfg, nil
}

func (s *Service) loadTokens() (storedTokens, error) {
	if s.secrets == nil {
		return storedTokens{}, gdriveErr("credential store unavailable", nil)
	}
	raw, err := s.secrets.GetSecret(crypto.GoogleDriveTokensAccount)
	if err != nil {
		if errors.Is(err, crypto.ErrSecretNotFound) {
			return storedTokens{}, gdriveErr("Google Drive account is not connected", nil)
		}
		return storedTokens{}, gdriveErr("read OAuth tokens", err)
	}
	var tok storedTokens
	if err := json.Unmarshal([]byte(raw), &tok); err != nil {
		return storedTokens{}, gdriveErr("parse OAuth tokens", err)
	}
	return tok, nil
}

func (s *Service) saveTokens(tok storedTokens) error {
	raw, err := json.Marshal(tok)
	if err != nil {
		return gdriveErr("encode OAuth tokens", err)
	}
	if err := s.secrets.SetSecret(crypto.GoogleDriveTokensAccount, string(raw)); err != nil {
		return gdriveErr("persist OAuth tokens", err)
	}
	return nil
}
