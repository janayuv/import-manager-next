package gmail_agent_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

type testEnv struct {
	db      *sql.DB
	mgr     *connection.Manager
	sec     *security.Service
	aud     *audit.Service
	secrets crypto.SecretStore
	svc     *gmail_agent.Service
	dbKey   string
}

func openCompanyDB(t *testing.T, name, dbKey string) (*connection.Manager, *sql.DB) {
	t.Helper()
	mgr, err := connection.OpenEncrypted(filepath.Join(t.TempDir(), name+".db"), dbKey)
	if err != nil {
		t.Fatalf("open encrypted db %s: %v", name, err)
	}
	if _, err := migrations.Run(context.Background(), mgr.DB(), "1.0.0", nil); err != nil {
		_ = mgr.Close()
		t.Fatalf("run migrations on %s: %v", name, err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	return mgr, mgr.DB()
}

func setupGmailEnv(t *testing.T) *testEnv {
	t.Helper()
	dbKey := "gmail-agent-test-key-0123456789abcdef"
	t.Setenv("IMPORT_MANAGER_DB_KEY", dbKey)
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring.json"))

	mgr, db := openCompanyDB(t, "comp_a", dbKey)
	aud := audit.NewService(db)
	sec := security.NewService(db, false, aud)
	if _, err := sec.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("CompleteAdminSetup failed: %v", err)
	}
	ks := crypto.NewWinCredKeyStore()
	svc := gmail_agent.NewService(db, sec, aud, ks, "comp_a", dbKey)

	return &testEnv{
		db:      db,
		mgr:     mgr,
		sec:     sec,
		aud:     aud,
		secrets: ks,
		svc:     svc,
		dbKey:   dbKey,
	}
}

func switchSessionRole(t *testing.T, env *testEnv, role string) {
	t.Helper()
	if _, err := env.db.Exec(`UPDATE user_roles SET role = ? WHERE user_id = 'admin'`, role); err != nil {
		t.Fatalf("update role to %s: %v", role, err)
	}
	if _, err := env.sec.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("re-authenticate as %s: %v", role, err)
	}
}

func freeLocalCallbackURI(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return "http://" + addr + "/callback"
}

func TestGmailAgentConfigAndRBAC(t *testing.T) {
	env := setupGmailEnv(t)

	// Unauthenticated requests must be rejected.
	if err := env.sec.Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if _, err := env.svc.GetConfig(); err == nil {
		t.Fatalf("expected unauthenticated GetConfig to fail")
	}

	// Operator can read config/status, but cannot mutate settings or OAuth.
	switchSessionRole(t, env, "operator")

	cfg, err := env.svc.GetConfig()
	if err != nil {
		t.Fatalf("operator GetConfig failed: %v", err)
	}
	if !cfg.ReuseDriveOAuthClient || cfg.PollingIntervalMinutes != 15 || cfg.LookbackDays != 7 {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
	if _, err := env.svc.GetOAuthStatus(); err != nil {
		t.Fatalf("operator GetOAuthStatus failed: %v", err)
	}

	if _, err := env.svc.SaveConfig(models.SaveGmailAgentConfigInput{
		Enabled:                true,
		ReuseDriveOAuthClient:  true,
		AllowedSenders:         []string{"ops@example.com"},
		PollingIntervalMinutes: 15,
		LookbackDays:           7,
	}); err == nil {
		t.Fatalf("expected operator SaveConfig to be denied")
	}
	if err := env.svc.SaveClientConfig(models.GmailOAuthClientInput{
		ClientID:     "cid",
		ClientSecret: "csec",
	}); err == nil {
		t.Fatalf("expected operator SaveClientConfig to be denied")
	}
	if _, err := env.svc.StartOAuthFlow(); err == nil {
		t.Fatalf("expected operator StartOAuthFlow to be denied")
	}
	if err := env.svc.Disconnect(); err == nil {
		t.Fatalf("expected operator Disconnect to be denied")
	}

	// Manager is allowed to update config and OAuth client settings.
	switchSessionRole(t, env, "manager")

	// Seed prior sync metadata in app_settings to ensure SaveConfig preserves it.
	_, err = env.db.Exec(`
		INSERT INTO app_settings (key, value) VALUES ('gmail_agent_config', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		`{"enabled":true,"reuseDriveOAuthClient":true,"allowedSenders":[],"pollingIntervalMinutes":15,"lookbackDays":7,"lastSyncAt":"2026-12-03T04:00:00Z","lastSyncStatus":"SUCCESS","lastSyncError":"","lastSyncNewCount":3}`,
	)
	if err != nil {
		t.Fatalf("seed app_settings: %v", err)
	}

	saved, err := env.svc.SaveConfig(models.SaveGmailAgentConfigInput{
		Enabled:                true,
		ReuseDriveOAuthClient:  false,
		AllowedSenders:         []string{"  Main.User@Company.COM ", "main.user@company.com", "", "forwarder@logistics.in"},
		PollingIntervalMinutes: 30,
		LookbackDays:           14,
	})
	if err != nil {
		t.Fatalf("manager SaveConfig failed: %v", err)
	}
	if saved.ReuseDriveOAuthClient {
		t.Fatalf("expected ReuseDriveOAuthClient=false")
	}
	if len(saved.AllowedSenders) != 2 || saved.AllowedSenders[0] != "main.user@company.com" || saved.AllowedSenders[1] != "forwarder@logistics.in" {
		t.Fatalf("expected normalized deduplicated allowedSenders, got %v", saved.AllowedSenders)
	}
	if saved.LastSyncAt != "2026-12-03T04:00:00Z" || saved.LastSyncStatus != "SUCCESS" || saved.LastSyncNewCount != 3 {
		t.Fatalf("expected SaveConfig to preserve lastSync metadata, got %+v", saved)
	}
}

func TestPerCompanyOAuthClientAndDriveFallback(t *testing.T) {
	env := setupGmailEnv(t)
	env.svc.RedirectURI = freeLocalCallbackURI(t)

	// Save a Google Drive OAuth client in Credential Manager.
	driveRaw, _ := json.Marshal(map[string]string{
		"clientId":     "drive-shared-client-id",
		"clientSecret": "drive-shared-secret",
	})
	if err := env.secrets.SetSecret(crypto.GoogleDriveOAuthClientAccount, string(driveRaw)); err != nil {
		t.Fatalf("seed Drive OAuth client: %v", err)
	}

	// Default config has ReuseDriveOAuthClient=true -> falls back to Drive client.
	st, err := env.svc.GetOAuthStatus()
	if err != nil {
		t.Fatalf("GetOAuthStatus failed: %v", err)
	}
	if !st.HasClientConfig || !st.UsingDriveClient || st.Connected || st.TokenStatus != "disconnected" {
		t.Fatalf("expected Drive client fallback status, got %+v", st)
	}
	authURL, err := env.svc.StartOAuthFlow()
	if err != nil {
		t.Fatalf("StartOAuthFlow with Drive fallback failed: %v", err)
	}
	if !strings.Contains(authURL, "drive-shared-client-id") ||
		!strings.Contains(authURL, url.QueryEscape("https://www.googleapis.com/auth/gmail.readonly")) ||
		!strings.Contains(authURL, url.QueryEscape("https://www.googleapis.com/auth/userinfo.email")) {
		t.Fatalf("unexpected authURL: %s", authURL)
	}

	// Save company-specific Gmail client for comp_a -> overrides Drive fallback.
	if err := env.svc.SaveClientConfig(models.GmailOAuthClientInput{
		ClientID:     "comp-a-gmail-client-id",
		ClientSecret: "comp-a-gmail-secret",
	}); err != nil {
		t.Fatalf("SaveClientConfig comp_a failed: %v", err)
	}
	st, err = env.svc.GetOAuthStatus()
	if err != nil {
		t.Fatalf("GetOAuthStatus after SaveClientConfig failed: %v", err)
	}
	if !st.HasClientConfig || st.UsingDriveClient {
		t.Fatalf("expected company-specific client (UsingDriveClient=false), got %+v", st)
	}
	authURL, err = env.svc.StartOAuthFlow()
	if err != nil {
		t.Fatalf("StartOAuthFlow comp_a failed: %v", err)
	}
	if !strings.Contains(authURL, "comp-a-gmail-client-id") {
		t.Fatalf("expected comp-a-gmail-client-id in authURL, got %s", authURL)
	}

	// Switch to comp_b: comp_a's Gmail client must NOT leak to comp_b.
	_, dbB := openCompanyDB(t, "comp_b", env.dbKey)
	env.svc.SetDB(dbB, "comp_b")
	env.sec.SetDB(dbB)

	stB, err := env.svc.GetOAuthStatus()
	if err != nil {
		t.Fatalf("GetOAuthStatus comp_b failed: %v", err)
	}
	if !stB.HasClientConfig || !stB.UsingDriveClient {
		t.Fatalf("expected comp_b to fall back to Drive client, got %+v", stB)
	}

	// Disable Drive fallback on comp_b -> no client config available.
	if _, err := env.svc.SaveConfig(models.SaveGmailAgentConfigInput{
		Enabled:                true,
		ReuseDriveOAuthClient:  false,
		PollingIntervalMinutes: 15,
		LookbackDays:           7,
	}); err != nil {
		t.Fatalf("SaveConfig comp_b failed: %v", err)
	}
	stB, err = env.svc.GetOAuthStatus()
	if err != nil {
		t.Fatalf("GetOAuthStatus comp_b after disabling fallback failed: %v", err)
	}
	if stB.HasClientConfig || stB.UsingDriveClient {
		t.Fatalf("expected HasClientConfig=false when ReuseDriveOAuthClient=false, got %+v", stB)
	}
	if _, err := env.svc.StartOAuthFlow(); err == nil {
		t.Fatalf("expected StartOAuthFlow to fail without client config")
	}
}

func TestOAuthFlowTokenExchangeRefreshIsolationAndDisconnect(t *testing.T) {
	env := setupGmailEnv(t)

	var mu sync.Mutex
	refreshCalls := 0
	userInfoCallsWithV1 := 0
	currentValidToken := "access-token-v1"
	issuedEmail := "imports-a@company.com"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			grantType := r.FormValue("grant_type")
			if grantType == "refresh_token" {
				refreshCalls++
				currentValidToken = fmt.Sprintf("access-token-refreshed-%d", refreshCalls)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  currentValidToken,
				"refresh_token": "mock-refresh-token",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			auth := r.Header.Get("Authorization")
			if auth == "Bearer access-token-v1" {
				userInfoCallsWithV1++
				if userInfoCallsWithV1 > 1 && refreshCalls == 0 {
					// Simulate server-side token invalidation triggering 401 -> refresh -> retry.
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte(`{"error":{"code":401,"message":"Invalid Credentials"}}`))
					return
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"email": issuedEmail})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	env.svc.AuthBaseURL = srv.URL + "/auth"
	env.svc.TokenURL = srv.URL + "/token"
	env.svc.APIBaseURL = srv.URL
	callbackURI := freeLocalCallbackURI(t)
	env.svc.RedirectURI = callbackURI

	if err := env.svc.SaveClientConfig(models.GmailOAuthClientInput{
		ClientID:     "gmail-client-a",
		ClientSecret: "gmail-secret-a",
	}); err != nil {
		t.Fatalf("SaveClientConfig failed: %v", err)
	}

	authURL, err := env.svc.StartOAuthFlow()
	if err != nil {
		t.Fatalf("StartOAuthFlow failed: %v", err)
	}
	parsedAuth, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authURL: %v", err)
	}
	state := parsedAuth.Query().Get("state")
	if state == "" {
		t.Fatalf("expected non-empty state in authURL")
	}

	// Verify state mismatch and empty state are both rejected when StartOAuthFlow set pendingState.
	if _, err := env.svc.CompleteOAuthCode("mock-code", ""); err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Fatalf("expected state mismatch error for empty state after StartOAuthFlow, got %v", err)
	}
	if _, err := env.svc.CompleteOAuthCode("mock-code", "wrong-state"); err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Fatalf("expected state mismatch error for wrong state, got %v", err)
	}

	// Complete via loopback HTTP callback!
	resp, err := http.Get(callbackURI + "?code=loopback-code&state=" + url.QueryEscape(state))
	if err != nil {
		t.Fatalf("loopback callback request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from loopback callback, got %d", resp.StatusCode)
	}

	st, err := env.svc.GetOAuthStatus()
	if err != nil {
		t.Fatalf("GetOAuthStatus failed: %v", err)
	}
	if !st.Connected || st.AccountEmail != "imports-a@company.com" || st.TokenStatus != "valid" {
		t.Fatalf("unexpected status after loopback callback: %+v", st)
	}

	// Verify token was stored under per-company key.
	if _, err := env.secrets.GetSecret(crypto.GmailOAuthTokensAccountPrefix + "comp_a"); err != nil {
		t.Fatalf("expected token stored for comp_a: %v", err)
	}

	// TestConnection hits 401 on access-token-v1 -> auto-refreshes -> retries -> succeeds.
	st, err = env.svc.TestConnection()
	if err != nil {
		t.Fatalf("TestConnection 401 auto-refresh failed: %v", err)
	}
	if !st.Connected || st.TokenStatus != "valid" || refreshCalls != 1 {
		t.Fatalf("expected 1 refresh call and valid status, got st=%+v refreshCalls=%d", st, refreshCalls)
	}

	// Switch to comp_b: must be isolated (disconnected), and can connect a separate account.
	_, dbB := openCompanyDB(t, "comp_b", env.dbKey)
	env.svc.SetDB(dbB, "comp_b")
	env.sec.SetDB(dbB)

	stB, err := env.svc.GetOAuthStatus()
	if err != nil {
		t.Fatalf("GetOAuthStatus comp_b failed: %v", err)
	}
	if stB.Connected || stB.TokenStatus != "disconnected" {
		t.Fatalf("expected comp_b disconnected, got %+v", stB)
	}

	mu.Lock()
	issuedEmail = "imports-b@company.com"
	mu.Unlock()
	if err := env.svc.SaveClientConfig(models.GmailOAuthClientInput{
		ClientID:     "gmail-client-b",
		ClientSecret: "gmail-secret-b",
	}); err != nil {
		t.Fatalf("SaveClientConfig comp_b failed: %v", err)
	}
	env.svc.RedirectURI = freeLocalCallbackURI(t)
	if _, err := env.svc.CompleteOAuthCode("code-b", ""); err != nil {
		t.Fatalf("CompleteOAuthCode comp_b failed: %v", err)
	}

	// Switch back to comp_a -> comp_a still has imports-a@company.com, disconnect only disconnects comp_a.
	env.svc.SetDB(env.db, "comp_a")
	env.sec.SetDB(env.db)
	stA, err := env.svc.GetOAuthStatus()
	if err != nil || !stA.Connected || stA.AccountEmail != "imports-a@company.com" {
		t.Fatalf("expected comp_a account preserved, got %+v err=%v", stA, err)
	}
	if err := env.svc.Disconnect(); err != nil {
		t.Fatalf("Disconnect comp_a failed: %v", err)
	}
	stA, _ = env.svc.GetOAuthStatus()
	if stA.Connected || stA.TokenStatus != "disconnected" {
		t.Fatalf("expected comp_a disconnected, got %+v", stA)
	}

	// Verify comp_b remained connected.
	env.svc.SetDB(dbB, "comp_b")
	env.sec.SetDB(dbB)
	stB, err = env.svc.GetOAuthStatus()
	if err != nil || !stB.Connected || stB.AccountEmail != "imports-b@company.com" {
		t.Fatalf("expected comp_b to stay connected after comp_a disconnect, got %+v err=%v", stB, err)
	}

	// Verify loopback error callback escapes HTML payloads.
	errCallbackURI := freeLocalCallbackURI(t)
	env.svc.RedirectURI = errCallbackURI
	if _, err := env.svc.StartOAuthFlow(); err != nil {
		t.Fatalf("StartOAuthFlow for error-escape test failed: %v", err)
	}
	errResp, err := http.Get(errCallbackURI + "?error=" + url.QueryEscape("<script>alert(1)</script>"))
	if err != nil {
		t.Fatalf("loopback error callback failed: %v", err)
	}
	defer errResp.Body.Close()
	buf := make([]byte, 4096)
	n, _ := errResp.Body.Read(buf)
	bodyStr := string(buf[:n])
	if errResp.StatusCode != http.StatusBadRequest || strings.Contains(bodyStr, "<script>") || !strings.Contains(bodyStr, "&lt;script&gt;") {
		t.Fatalf("expected escaped HTML error output, got status=%d body=%s", errResp.StatusCode, bodyStr)
	}
}

func TestOAuthLoopbackAbortsOnMidFlightCompanySwitch(t *testing.T) {
	env := setupGmailEnv(t)

	tokenStarted := make(chan struct{})
	releaseToken := make(chan struct{})
	var once sync.Once

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			once.Do(func() { close(tokenStarted) })
			<-releaseToken
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "comp-a-inflight-access-token",
				"refresh_token": "comp-a-inflight-refresh-token",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "imports-a@company.com"})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	env.svc.AuthBaseURL = srv.URL + "/auth"
	env.svc.TokenURL = srv.URL + "/token"
	env.svc.APIBaseURL = srv.URL
	callbackURI := freeLocalCallbackURI(t)
	env.svc.RedirectURI = callbackURI

	if err := env.svc.SaveClientConfig(models.GmailOAuthClientInput{
		ClientID:     "gmail-client-a",
		ClientSecret: "gmail-secret-a",
	}); err != nil {
		t.Fatalf("SaveClientConfig failed: %v", err)
	}

	authURL, err := env.svc.StartOAuthFlow()
	if err != nil {
		t.Fatalf("StartOAuthFlow failed: %v", err)
	}
	parsedAuth, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authURL: %v", err)
	}
	state := parsedAuth.Query().Get("state")

	type callbackResult struct {
		status int
		body   string
		err    error
	}
	cbDone := make(chan callbackResult, 1)
	go func() {
		resp, reqErr := http.Get(callbackURI + "?code=slow-code&state=" + url.QueryEscape(state))
		if reqErr != nil {
			cbDone <- callbackResult{err: reqErr}
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		cbDone <- callbackResult{status: resp.StatusCode, body: string(raw)}
	}()

	select {
	case <-tokenStarted:
	case <-time.After(5 * time.Second):
		close(releaseToken)
		t.Fatalf("timed out waiting for token exchange to start")
	}

	// Switch active company mid-flight while /token exchange is blocked > 500ms.
	_, dbB := openCompanyDB(t, "comp_b_race", env.dbKey)
	env.svc.SetDB(dbB, "comp_b")
	env.sec.SetDB(dbB)

	close(releaseToken)

	res := <-cbDone
	if res.err != nil {
		t.Fatalf("loopback HTTP call failed: %v", res.err)
	}
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, "active company changed") {
		t.Fatalf("expected 400 abort mentioning active company changed, got status=%d body=%s", res.status, res.body)
	}

	// Neither comp_b nor comp_a may receive tokens from the aborted cross-company exchange.
	if _, err := env.secrets.GetSecret(crypto.GmailOAuthTokensAccountPrefix + "comp_b"); !errors.Is(err, crypto.ErrSecretNotFound) {
		t.Fatalf("expected no tokens written to comp_b, got err=%v", err)
	}
	if _, err := env.secrets.GetSecret(crypto.GmailOAuthTokensAccountPrefix + "comp_a"); !errors.Is(err, crypto.ErrSecretNotFound) {
		t.Fatalf("expected no tokens written to comp_a after mid-flight abort, got err=%v", err)
	}
	stB, err := env.svc.GetOAuthStatus()
	if err != nil || stB.Connected || stB.TokenStatus != "disconnected" {
		t.Fatalf("expected comp_b disconnected, got %+v err=%v", stB, err)
	}
}

func b64url(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func seedConnectedGmailAccount(t *testing.T, env *testEnv, srv *httptest.Server) {
	t.Helper()
	env.svc.AuthBaseURL = srv.URL + "/auth"
	env.svc.TokenURL = srv.URL + "/token"
	env.svc.APIBaseURL = srv.URL
	env.svc.RedirectURI = freeLocalCallbackURI(t)

	if err := env.svc.SaveClientConfig(models.GmailOAuthClientInput{
		ClientID:     "gmail-sync-client",
		ClientSecret: "gmail-sync-secret",
	}); err != nil {
		t.Fatalf("SaveClientConfig failed: %v", err)
	}
	if _, err := env.svc.CompleteOAuthCode("sync-auth-code", ""); err != nil {
		t.Fatalf("CompleteOAuthCode failed: %v", err)
	}
}

func TestSyncAndParseForwardedEmail(t *testing.T) {
	env := setupGmailEnv(t)

	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n")
	csvBytes := []byte("part_no,qty,price\nPART-100,10,25.50\n")
	xlsBytes := []byte("legacy-binary-xls")

	var mu sync.Mutex
	var lastListQuery string
	listCalls := 0
	getMsgCalls := map[string]int{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "sync-access-token",
				"refresh_token": "sync-refresh-token",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "dedicated-inbox@company.com"})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages":
			listCalls++
			lastListQuery = r.URL.Query().Get("q")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]string{
					{"id": "msg-fwd-pdf", "threadId": "thr-1"},
					{"id": "msg-csv-only", "threadId": "thr-2"},
					{"id": "msg-unauthorized", "threadId": "thr-3"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-fwd-pdf":
			getMsgCalls["msg-fwd-pdf"]++
			fwdBody := "Please process this pre-alert.\n\n---------- Forwarded message ---------\nFrom: Maersk Exports <alerts@maersk-partner.com>\nDate: Thu, Dec 3, 2026 at 9:15 AM\nSubject: Pre-Alert BL MAEU998877\n\nAttached commercial invoice PDF and legacy sheet."
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           "msg-fwd-pdf",
				"threadId":     "thr-1",
				"snippet":      "Please process this pre-alert.",
				"internalDate": "1796289300000",
				"payload": map[string]any{
					"mimeType": "multipart/mixed",
					"headers": []map[string]string{
						{"name": "From", "value": "Ops Manager <main.user@company.com>"},
						{"name": "Subject", "value": "Fwd: Pre-Alert BL MAEU998877"},
						{"name": "Date", "value": "Thu, 03 Dec 2026 09:20:00 +0530"},
					},
					"parts": []map[string]any{
						{
							"mimeType": "multipart/alternative",
							"parts": []map[string]any{
								{
									"mimeType": "text/plain",
									"body":     map[string]any{"data": b64url([]byte(fwdBody))},
								},
								{
									"mimeType": "text/html",
									"body":     map[string]any{"data": b64url([]byte("<p>Ignored HTML fallback</p>"))},
								},
							},
						},
						{
							"filename": "Invoice_MAEU998877.pdf",
							"mimeType": "application/pdf",
							"body": map[string]any{
								"attachmentId": "att-pdf-1",
								"size":         len(pdfBytes),
							},
						},
						{
							"filename": "old_schedule.xls",
							"mimeType": "application/vnd.ms-excel",
							"body": map[string]any{
								"attachmentId": "att-xls-1",
								"size":         len(xlsBytes),
							},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-fwd-pdf/attachments/att-pdf-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"size": len(pdfBytes),
				"data": b64url(pdfBytes),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-fwd-pdf/attachments/att-xls-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"size": len(xlsBytes),
				"data": b64url(xlsBytes),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-csv-only":
			getMsgCalls["msg-csv-only"]++
			htmlOnly := "<div>---------- Forwarded message ---------</div><div>From: Forwarder Desk &lt;desk@forwarder.in&gt;</div><div><br></div><div>See CSV packing list attached.</div>"
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           "msg-csv-only",
				"threadId":     "thr-2",
				"snippet":      "See CSV packing list attached.",
				"internalDate": "1796290000000",
				"payload": map[string]any{
					"mimeType": "multipart/mixed",
					"headers": []map[string]string{
						{"name": "From", "value": "main.user@company.com"},
						{"name": "Subject", "value": "Fwd: Packing List CSV"},
					},
					"parts": []map[string]any{
						{
							"mimeType": "text/html",
							"body":     map[string]any{"data": b64url([]byte(htmlOnly))},
						},
						{
							"filename": "packing_list.csv",
							"mimeType": "text/csv",
							"body":     map[string]any{"data": b64url(csvBytes), "size": len(csvBytes)},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-unauthorized":
			getMsgCalls["msg-unauthorized"]++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "msg-unauthorized",
				"threadId": "thr-3",
				"payload": map[string]any{
					"mimeType": "text/plain",
					"headers": []map[string]string{
						{"name": "From", "value": "Spammer <promo@untrusted.org>"},
						{"name": "Subject", "value": "Unrelated Spam"},
					},
					"body": map[string]any{"data": b64url([]byte("Buy now"))},
				},
			})
		default:
			http.Error(w, "unexpected route: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	seedConnectedGmailAccount(t, env, srv)

	if _, err := env.svc.SaveConfig(models.SaveGmailAgentConfigInput{
		Enabled:                true,
		ReuseDriveOAuthClient:  true,
		AllowedSenders:         []string{"main.user@company.com"},
		PollingIntervalMinutes: 15,
		LookbackDays:           7,
	}); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	var eventsMu sync.Mutex
	emittedEvents := make(map[string]int)
	env.svc.SetEventEmitter(func(name string, _ any) {
		eventsMu.Lock()
		emittedEvents[name]++
		eventsMu.Unlock()
	})

	// Viewer cannot trigger SyncNow (requires PermDataWrite).
	switchSessionRole(t, env, "viewer")
	if _, err := env.svc.SyncNow(); err == nil {
		t.Fatalf("expected viewer SyncNow to be denied")
	}

	// Operator can trigger SyncNow and read staged attachments.
	switchSessionRole(t, env, "operator")
	res, err := env.svc.SyncNow()
	if err != nil {
		t.Fatalf("SyncNow failed: %v", err)
	}
	if res.FetchedCount != 3 || res.NewEmailsCount != 2 || res.SkippedCount != 1 || res.PendingPrepCount != 1 || res.PendingAICount != 1 || res.ErrorCount != 0 {
		t.Fatalf("unexpected sync result: %+v", res)
	}
	if !strings.Contains(lastListQuery, "after:") || !strings.Contains(lastListQuery, "from:(main.user@company.com)") {
		t.Fatalf("expected Gmail query with after: and from:(main.user@company.com), got %q", lastListQuery)
	}

	eventsMu.Lock()
	prepEvents := emittedEvents["gmail:prep_needed"]
	syncEvents := emittedEvents["gmail:sync_updated"]
	eventsMu.Unlock()
	if prepEvents != 1 || syncEvents != 1 {
		t.Fatalf("expected gmail:prep_needed and gmail:sync_updated events, got prep=%d sync=%d", prepEvents, syncEvents)
	}

	// Verify msg-fwd-pdf DB row and forwarded_from extraction.
	var emailID, fromHdr, fwdFrom, bodyText, procStatus string
	err = env.db.QueryRow(`
		SELECT id, from_header, forwarded_from, body_text, processing_status
		FROM gmail_agent_emails WHERE gmail_message_id = 'msg-fwd-pdf'`).
		Scan(&emailID, &fromHdr, &fwdFrom, &bodyText, &procStatus)
	if err != nil {
		t.Fatalf("query msg-fwd-pdf failed: %v", err)
	}
	if fromHdr != "Ops Manager <main.user@company.com>" {
		t.Fatalf("unexpected from_header: %q", fromHdr)
	}
	if fwdFrom != "Maersk Exports <alerts@maersk-partner.com>" {
		t.Fatalf("unexpected forwarded_from: %q", fwdFrom)
	}
	if procStatus != "PENDING_PREP" {
		t.Fatalf("expected PENDING_PREP for email with PDF, got %q", procStatus)
	}
	if !strings.Contains(bodyText, "Attached commercial invoice PDF") {
		t.Fatalf("unexpected body_text: %q", bodyText)
	}

	// Verify msg-csv-only (HTML-only + CSV) -> PENDING_AI & HTML stripped forwarded_from.
	var csvEmailID, csvFwdFrom, csvBody, csvProcStatus string
	err = env.db.QueryRow(`
		SELECT id, forwarded_from, body_text, processing_status
		FROM gmail_agent_emails WHERE gmail_message_id = 'msg-csv-only'`).
		Scan(&csvEmailID, &csvFwdFrom, &csvBody, &csvProcStatus)
	if err != nil {
		t.Fatalf("query msg-csv-only failed: %v", err)
	}
	if csvFwdFrom != "Forwarder Desk <desk@forwarder.in>" {
		t.Fatalf("unexpected HTML forwarded_from: %q", csvFwdFrom)
	}
	if csvProcStatus != "PENDING_AI" {
		t.Fatalf("expected PENDING_AI when zero PENDING attachments, got %q", csvProcStatus)
	}
	if strings.Contains(csvBody, "<div>") || !strings.Contains(csvBody, "See CSV packing list attached.") {
		t.Fatalf("expected stripped HTML body, got %q", csvBody)
	}

	// Verify unauthorized sender was NOT persisted.
	var unauthCount int
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM gmail_agent_emails WHERE gmail_message_id = 'msg-unauthorized'`).Scan(&unauthCount)
	if unauthCount != 0 {
		t.Fatalf("expected unauthorized sender email to be skipped, got %d rows", unauthCount)
	}

	// Verify encrypted attachment blob in SQLite is not plaintext, and GetAttachmentPayload decrypts accurately.
	var pdfAttID, pdfPrepStatus string
	var encBlob []byte
	err = env.db.QueryRow(`
		SELECT id, prep_status, encrypted_payload
		FROM gmail_agent_attachments
		WHERE email_id = ? AND filename = 'Invoice_MAEU998877.pdf'`, emailID).
		Scan(&pdfAttID, &pdfPrepStatus, &encBlob)
	if err != nil {
		t.Fatalf("query PDF attachment failed: %v", err)
	}
	if pdfPrepStatus != "PENDING" {
		t.Fatalf("expected PDF prep_status=PENDING, got %q", pdfPrepStatus)
	}
	if bytes.Contains(encBlob, []byte("%PDF-1.4")) {
		t.Fatalf("expected encrypted_payload not to contain plaintext PDF header")
	}

	// Verify .xls marked UNSUPPORTED without encrypted payload.
	var xlsStatus, xlsErr string
	var xlsBlob []byte
	err = env.db.QueryRow(`
		SELECT prep_status, prep_error, encrypted_payload
		FROM gmail_agent_attachments
		WHERE email_id = ? AND filename = 'old_schedule.xls'`, emailID).
		Scan(&xlsStatus, &xlsErr, &xlsBlob)
	if err != nil {
		t.Fatalf("query XLS attachment failed: %v", err)
	}
	if xlsStatus != "UNSUPPORTED" || xlsErr == "" || len(xlsBlob) != 0 {
		t.Fatalf("expected XLS UNSUPPORTED with error and no payload, got status=%q err=%q blobLen=%d", xlsStatus, xlsErr, len(xlsBlob))
	}

	// Verify CSV attachment is READY with extracted_text.
	var csvStatus, csvText string
	err = env.db.QueryRow(`
		SELECT prep_status, extracted_text
		FROM gmail_agent_attachments
		WHERE email_id = ? AND filename = 'packing_list.csv'`, csvEmailID).
		Scan(&csvStatus, &csvText)
	if err != nil {
		t.Fatalf("query CSV attachment failed: %v", err)
	}
	if csvStatus != "READY" || !strings.Contains(csvText, "PART-100,10,25.50") {
		t.Fatalf("expected CSV READY with extracted text, got status=%q text=%q", csvStatus, csvText)
	}

	// Verify ListPendingAttachmentPreps returns only PENDING attachments.
	pending, err := env.svc.ListPendingAttachmentPreps()
	if err != nil {
		t.Fatalf("ListPendingAttachmentPreps failed: %v", err)
	}
	if len(pending) != 1 || pending[0].ID != pdfAttID || pending[0].Filename != "Invoice_MAEU998877.pdf" {
		t.Fatalf("expected 1 pending attachment (%s), got %+v", pdfAttID, pending)
	}

	// Verify GetAttachmentPayload decrypts PDF bytes identically.
	payload, err := env.svc.GetAttachmentPayload(pdfAttID)
	if err != nil {
		t.Fatalf("GetAttachmentPayload failed: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(payload.Base64Data)
	if err != nil {
		t.Fatalf("decode Base64Data failed: %v", err)
	}
	if !bytes.Equal(decoded, pdfBytes) {
		t.Fatalf("decrypted payload mismatch: got %q want %q", decoded, pdfBytes)
	}

	// Second sync must deduplicate msg-fwd-pdf and msg-csv-only without re-fetching their full bodies.
	mu.Lock()
	prevPdfCalls := getMsgCalls["msg-fwd-pdf"]
	prevCsvCalls := getMsgCalls["msg-csv-only"]
	mu.Unlock()

	res2, err := env.svc.SyncNow()
	if err != nil {
		t.Fatalf("second SyncNow failed: %v", err)
	}
	if res2.NewEmailsCount != 0 || res2.SkippedCount != 3 {
		t.Fatalf("expected 0 new and 3 skipped on second sync, got %+v", res2)
	}
	mu.Lock()
	if getMsgCalls["msg-fwd-pdf"] != prevPdfCalls || getMsgCalls["msg-csv-only"] != prevCsvCalls {
		mu.Unlock()
		t.Fatalf("expected already-ingested messages not to be re-fetched via messages.get")
	}
	mu.Unlock()
}

func TestRunScheduledSync_RespectsInterval(t *testing.T) {
	env := setupGmailEnv(t)

	var mu sync.Mutex
	listCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "sched-access-token",
				"refresh_token": "sched-refresh-token",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "sched@company.com"})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages":
			listCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{"resultSizeEstimate": 0})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	seedConnectedGmailAccount(t, env, srv)

	rc := connection.NewRestoreControl()
	env.svc.SetRestoreControl(rc)

	// 1. Manual Only (pollingIntervalMinutes = 0) -> must skip.
	if _, err := env.svc.SaveConfig(models.SaveGmailAgentConfigInput{
		Enabled:                true,
		ReuseDriveOAuthClient:  true,
		PollingIntervalMinutes: 0,
		LookbackDays:           7,
	}); err != nil {
		t.Fatalf("SaveConfig manual-only failed: %v", err)
	}
	if err := env.svc.RunScheduledSync(context.Background()); err != nil {
		t.Fatalf("RunScheduledSync manual-only returned error: %v", err)
	}
	if listCalls != 0 {
		t.Fatalf("expected 0 list calls when pollingIntervalMinutes=0, got %d", listCalls)
	}

	// 2. Enable 15m interval with empty lastSyncAt -> must run immediately.
	if _, err := env.svc.SaveConfig(models.SaveGmailAgentConfigInput{
		Enabled:                true,
		ReuseDriveOAuthClient:  true,
		PollingIntervalMinutes: 15,
		LookbackDays:           7,
	}); err != nil {
		t.Fatalf("SaveConfig 15m failed: %v", err)
	}
	if err := env.svc.RunScheduledSync(context.Background()); err != nil {
		t.Fatalf("RunScheduledSync initial due run failed: %v", err)
	}
	if listCalls != 1 {
		t.Fatalf("expected 1 list call on initial due sync, got %d", listCalls)
	}

	// 3. Immediate re-invocation within 15m -> must skip.
	if err := env.svc.RunScheduledSync(context.Background()); err != nil {
		t.Fatalf("RunScheduledSync within interval returned error: %v", err)
	}
	if listCalls != 1 {
		t.Fatalf("expected still 1 list call within 15m interval, got %d", listCalls)
	}

	// 4. Backdate lastSyncAt past 15m, lock RestoreControl -> must skip.
	staleTS := time.Now().UTC().Add(-20 * time.Minute).Format(time.RFC3339)
	if _, err := env.db.Exec(`
		UPDATE app_settings
		SET value = json_set(value, '$.lastSyncAt', ?)
		WHERE key = 'gmail_agent_config'`, staleTS); err != nil {
		t.Fatalf("backdate lastSyncAt failed: %v", err)
	}
	rc.SetRestoring(true, "restore test")
	if err := env.svc.RunScheduledSync(context.Background()); err != nil {
		t.Fatalf("RunScheduledSync under restore lock failed: %v", err)
	}
	if listCalls != 1 {
		t.Fatalf("expected still 1 list call while RestoreControl is locked, got %d", listCalls)
	}

	// 5. Unlock RestoreControl -> due sync runs.
	rc.SetRestoring(false, "")
	if err := env.svc.RunScheduledSync(context.Background()); err != nil {
		t.Fatalf("RunScheduledSync after restore unlock failed: %v", err)
	}
	if listCalls != 2 {
		t.Fatalf("expected 2 list calls after restore unlock and elapsed interval, got %d", listCalls)
	}
}

func TestSync_AbortsImmediatelyOnMidSyncRestoreControl(t *testing.T) {
	env := setupGmailEnv(t)
	rc := connection.NewRestoreControl()
	env.svc.SetRestoreControl(rc)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "mid-sync-token",
				"refresh_token": "mid-sync-refresh",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "restore-test@company.com"})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]string{
					{"id": "msg-before-restore", "threadId": "thr-1"},
					{"id": "msg-during-restore", "threadId": "thr-2"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-before-restore":
			// Simulate restore starting while the first message is being fetched, before DB insert.
			rc.SetRestoring(true, "mid-sync restore started")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "msg-before-restore",
				"threadId": "thr-1",
				"payload": map[string]any{
					"mimeType": "text/plain",
					"headers": []map[string]string{
						{"name": "From", "value": "ops@company.com"},
						{"name": "Subject", "value": "Pre-alert"},
					},
					"body": map[string]any{"data": b64url([]byte("Shipment info"))},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-during-restore":
			t.Errorf("msg-during-restore should not be fetched once RestoreControl is locked")
			http.Error(w, "should not be called", http.StatusInternalServerError)
		default:
			http.Error(w, "unexpected route: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	seedConnectedGmailAccount(t, env, srv)

	_, err := env.svc.SyncNow()
	if !errors.Is(err, connection.ErrRestoreInProgress) {
		t.Fatalf("expected ErrRestoreInProgress on mid-sync restore lock, got %v", err)
	}

	var emailCount int
	if qErr := env.db.QueryRow(`SELECT COUNT(*) FROM gmail_agent_emails`).Scan(&emailCount); qErr != nil {
		t.Fatalf("count emails failed: %v", qErr)
	}
	if emailCount != 0 {
		t.Fatalf("expected 0 staged emails after mid-sync restore abort, got %d", emailCount)
	}

	var appSettingsCount int
	if qErr := env.db.QueryRow(`SELECT COUNT(*) FROM app_settings WHERE key = 'gmail_agent_config'`).Scan(&appSettingsCount); qErr != nil {
		t.Fatalf("count app_settings failed: %v", qErr)
	}
	if appSettingsCount != 0 {
		t.Fatalf("expected no app_settings sync metadata write during restore lock, got %d rows", appSettingsCount)
	}

	var auditCount int
	if qErr := env.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'gmail_agent' AND row_id = 'sync'`).Scan(&auditCount); qErr != nil {
		t.Fatalf("count audit_logs failed: %v", qErr)
	}
	if auditCount != 0 {
		t.Fatalf("expected no sync audit_logs write during restore lock, got %d rows", auditCount)
	}

	// Second scenario: first message succeeds and is staged (NewEmailsCount > 0),
	// then RestoreControl locks before the second message -> must still abort without
	// writing app_settings or audit_logs.
	rc.SetRestoring(false, "")
	var stageMu sync.Mutex
	msg1Done := false
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]string{
					{"id": "msg-ok-1", "threadId": "thr-10"},
					{"id": "msg-blocked-2", "threadId": "thr-11"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-ok-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "msg-ok-1",
				"threadId": "thr-10",
				"payload": map[string]any{
					"mimeType": "text/plain",
					"headers": []map[string]string{
						{"name": "From", "value": "ops@company.com"},
						{"name": "Subject", "value": "First OK"},
					},
					"body": map[string]any{"data": b64url([]byte("First message"))},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-blocked-2":
			stageMu.Lock()
			msg1Done = true
			stageMu.Unlock()
			rc.SetRestoring(true, "restore started before msg 2")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "msg-blocked-2",
				"threadId": "thr-11",
				"payload": map[string]any{
					"mimeType": "text/plain",
					"headers": []map[string]string{
						{"name": "From", "value": "ops@company.com"},
						{"name": "Subject", "value": "Second Blocked"},
					},
					"body": map[string]any{"data": b64url([]byte("Second message"))},
				},
			})
		default:
			http.Error(w, "unexpected route: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv2.Close()
	env.svc.APIBaseURL = srv2.URL

	_, err = env.svc.SyncNow()
	if !errors.Is(err, connection.ErrRestoreInProgress) {
		t.Fatalf("expected ErrRestoreInProgress on 2nd message restore lock, got %v", err)
	}
	stageMu.Lock()
	if !msg1Done {
		stageMu.Unlock()
		t.Fatalf("expected msg-blocked-2 fetch to trigger restore lock")
	}
	stageMu.Unlock()

	if qErr := env.db.QueryRow(`SELECT COUNT(*) FROM gmail_agent_emails`).Scan(&emailCount); qErr != nil {
		t.Fatalf("count emails failed: %v", qErr)
	}
	if emailCount != 1 {
		t.Fatalf("expected only msg-ok-1 staged before restore abort, got %d", emailCount)
	}
	if qErr := env.db.QueryRow(`SELECT COUNT(*) FROM app_settings WHERE key = 'gmail_agent_config'`).Scan(&appSettingsCount); qErr != nil {
		t.Fatalf("count app_settings failed: %v", qErr)
	}
	if appSettingsCount != 0 {
		t.Fatalf("expected no app_settings sync metadata write after mid-sync restore abort, got %d", appSettingsCount)
	}
	if qErr := env.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'gmail_agent' AND row_id = 'sync'`).Scan(&auditCount); qErr != nil {
		t.Fatalf("count audit_logs failed: %v", qErr)
	}
	if auditCount != 0 {
		t.Fatalf("expected no sync audit_logs write after mid-sync restore abort, got %d", auditCount)
	}
}

func TestSync_UnnamedAttachmentsWithAttachmentID(t *testing.T) {
	env := setupGmailEnv(t)

	csvBytes := []byte("part,qty\nP1,5\n")
	txtBytes := []byte("Vessel: MV Horizon\nETA: 2026-12-20\n")
	binBytes := []byte{0x01, 0x02, 0x03, 0x04}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "anon-att-token",
				"refresh_token": "anon-att-refresh",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "anon-att@company.com"})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]string{
					{"id": "msg-anon-atts", "threadId": "thr-anon"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-anon-atts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "msg-anon-atts",
				"threadId": "thr-anon",
				"payload": map[string]any{
					"mimeType": "multipart/mixed",
					"headers": []map[string]string{
						{"name": "From", "value": "ops@company.com"},
						{"name": "Subject", "value": "Unnamed attachments"},
					},
					"parts": []map[string]any{
						{
							"mimeType": "text/plain",
							"body":     map[string]any{"data": b64url([]byte("Main body text"))},
						},
						{
							"filename": "",
							"mimeType": "text/csv",
							"body": map[string]any{
								"attachmentId": "att-anon-csv",
								"size":         len(csvBytes),
							},
						},
						{
							"filename": "",
							"mimeType": "text/plain",
							"body": map[string]any{
								"attachmentId": "att-anon-txt",
								"size":         len(txtBytes),
							},
						},
						{
							"filename": "",
							"mimeType": "application/octet-stream",
							"body": map[string]any{
								"attachmentId": "att-anon-bin",
								"size":         len(binBytes),
							},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-anon-atts/attachments/att-anon-csv":
			_ = json.NewEncoder(w).Encode(map[string]any{"size": len(csvBytes), "data": b64url(csvBytes)})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-anon-atts/attachments/att-anon-txt":
			_ = json.NewEncoder(w).Encode(map[string]any{"size": len(txtBytes), "data": b64url(txtBytes)})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-anon-atts/attachments/att-anon-bin":
			_ = json.NewEncoder(w).Encode(map[string]any{"size": len(binBytes), "data": b64url(binBytes)})
		default:
			http.Error(w, "unexpected route: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	seedConnectedGmailAccount(t, env, srv)

	res, err := env.svc.SyncNow()
	if err != nil {
		t.Fatalf("SyncNow failed: %v", err)
	}
	if res.NewEmailsCount != 1 || res.PendingAICount != 1 || res.PendingPrepCount != 0 {
		t.Fatalf("expected 1 new PENDING_AI email, got %+v", res)
	}

	type attRow struct {
		filename   string
		mimeType   string
		prepStatus string
		extracted  string
		prepError  string
	}
	rows, err := env.db.Query(`
		SELECT filename, mime_type, prep_status, extracted_text, prep_error
		FROM gmail_agent_attachments
		ORDER BY filename ASC`)
	if err != nil {
		t.Fatalf("query attachments failed: %v", err)
	}
	defer rows.Close()

	var got []attRow
	for rows.Next() {
		var r attRow
		if err := rows.Scan(&r.filename, &r.mimeType, &r.prepStatus, &r.extracted, &r.prepError); err != nil {
			t.Fatalf("scan attachment row: %v", err)
		}
		got = append(got, r)
	}
	if len(got) != 3 {
		t.Fatalf("expected all 3 unnamed attachments to be staged, got %d: %+v", len(got), got)
	}

	byMime := map[string]attRow{}
	for _, r := range got {
		byMime[r.mimeType] = r
	}
	if csvRow, ok := byMime["text/csv"]; !ok || csvRow.prepStatus != "READY" || !strings.Contains(csvRow.extracted, "P1,5") {
		t.Fatalf("expected unnamed text/csv attachment READY with extracted text, got %+v", csvRow)
	}
	if txtRow, ok := byMime["text/plain"]; !ok || txtRow.prepStatus != "READY" || !strings.Contains(txtRow.extracted, "MV Horizon") {
		t.Fatalf("expected unnamed text/plain attachment READY with extracted text, got %+v", txtRow)
	}
	if binRow, ok := byMime["application/octet-stream"]; !ok || binRow.prepStatus != "UNSUPPORTED" || binRow.prepError == "" {
		t.Fatalf("expected unnamed application/octet-stream attachment UNSUPPORTED with prepError, got %+v", binRow)
	}
}
