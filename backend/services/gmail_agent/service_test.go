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
	"sync/atomic"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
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

type mockAIExtractor struct {
	mu      sync.Mutex
	calls   []models.AIExtractedLogisticsInput
	handler func(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error)
}

func (m *mockAIExtractor) ExtractLogisticsEmail(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
	m.mu.Lock()
	m.calls = append(m.calls, in)
	h := m.handler
	m.mu.Unlock()
	if h != nil {
		return h(ctx, in)
	}
	return models.AIExtractedLogisticsResult{}, nil
}

func seedTestSupplier(t *testing.T, db *sql.DB, id, name string) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO suppliers (id, supplier_name, short_name, country, email, phone, is_active)
		VALUES (?, ?, ?, 'Germany', 'supplier@example.com', '+49123456', 1)`,
		id, name, name,
	); err != nil {
		t.Fatalf("seed supplier %s: %v", id, err)
	}
}

func seedTestItem(t *testing.T, db *sql.DB, id, partNo, desc, unit, hsn string, unitPrice float64, bcd, sws, igst string) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO items (id, part_number, item_description, unit, currency, unit_price, hsn_code, is_active, bcd, sws, igst)
		VALUES (?, ?, ?, ?, 'USD', ?, ?, 1, ?, ?, ?)`,
		id, partNo, desc, unit, unitPrice, hsn, bcd, sws, igst,
	); err != nil {
		t.Fatalf("seed item %s: %v", id, err)
	}
}

func seedTestStagedEmail(t *testing.T, db *sql.DB, emailID, msgID, subject, body, status string, attID, attName string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(`
		INSERT INTO gmail_agent_emails (
			id, gmail_message_id, gmail_thread_id, from_header, forwarded_from,
			subject, received_at, snippet, body_text, processing_status, created_at, updated_at
		) VALUES (?, ?, 'thr-test', 'ops@company.com', 'Forwarder <fwd@logistics.com>', ?, ?, 'snippet', ?, ?, ?, ?)`,
		emailID, msgID, subject, now, body, status, now, now,
	); err != nil {
		t.Fatalf("seed staged email %s: %v", emailID, err)
	}
	if attID != "" {
		if _, err := db.Exec(`
			INSERT INTO gmail_agent_attachments (
				id, email_id, gmail_attachment_id, filename, mime_type, size_bytes, prep_status, created_at
			) VALUES (?, ?, 'g-att-1', ?, 'application/pdf', 1024, 'PENDING', ?)`,
			attID, emailID, attName, now,
		); err != nil {
			t.Fatalf("seed staged attachment %s: %v", attID, err)
		}
	}
}

func diffFieldMap(fields []models.GmailDiffField) map[string]models.GmailDiffField {
	out := make(map[string]models.GmailDiffField, len(fields))
	for _, f := range fields {
		out[f.Field] = f
	}
	return out
}

func TestMatchShipment_ByBLInvoiceContainerAndDiff(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-1", "Bosch GmbH")
	seedTestItem(t, env.db, "ITM-1", "PRT-100", "Precision Valve", "NOS", "84818090", 50.0, "7.5", "10", "18")

	// Shipment A: matched by BL/AWB# (even if email also mentions Shipment B's invoice)
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
			bl_awb_number, vessel_name, etd, eta, revised_eta, status, is_frozen
		) VALUES (
			'SHP-A', 'SUP-1', 'INV-A-001', '2026-11-10', 'Machinery',
			1000.0, 'USD', 'FOB', 'SEA', 'FCL',
			'MAEU-998877', 'MV OLD VESSEL', '2026-11-12', '2026-12-01', '2026-12-01', 'in-transit', 0
		)`); err != nil {
		t.Fatalf("insert SHP-A: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type)
		VALUES ('CONT-A-1', 'SHP-A', 'MSCU1111111', '40HC')`); err != nil {
		t.Fatalf("insert CONT-A-1: %v", err)
	}

	// Shipment B: has an active Draft invoice and a container for Invoice# & Container# matching tests
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
			bl_awb_number, vessel_name, etd, eta, status, is_frozen
		) VALUES (
			'SHP-B', 'SUP-1', 'INV-B-002', '2026-11-15', 'Electronics',
			2000.0, 'EUR', 'CIF', 'SEA', 'FCL',
			'HLCU-555555', 'MV BETA', '2026-11-16', '2026-12-10', 'in-transit', 0
		)`); err != nil {
		t.Fatalf("insert SHP-B: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type)
		VALUES ('CONT-B-1', 'SHP-B', 'TEMU2222222', '20GP')`); err != nil {
		t.Fatalf("insert CONT-B-1: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO invoices (id, shipment_id, status)
		VALUES ('INVREC-B', 'SHP-B', 'Draft')`); err != nil {
		t.Fatalf("insert invoice for SHP-B: %v", err)
	}

	var eventsMu sync.Mutex
	propEvents := 0
	env.svc.SetEventEmitter(func(name string, _ any) {
		if name == "gmail:proposals_updated" {
			eventsMu.Lock()
			propEvents++
			eventsMu.Unlock()
		}
	})

	aiMock := &mockAIExtractor{}
	env.svc.SetAIExtractor(aiMock)

	// 1. Priority test: BL matches SHP-A even though InvoiceNumber matches SHP-B.
	//    Also tests scalar diff (RevisedETA, VesselName, empty ForwarderName), new container ADD_CONTAINER, and ADD_INVOICE.
	seedTestStagedEmail(t, env.db, "EML-1", "gm-1", "Pre-Alert MAEU-998877", "Body 1", "PENDING_PREP", "ATT-1", "bl.pdf")
	aiMock.handler = func(_ context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		if len(in.ImageDataURLs) != 1 || len(in.Attachments) != 1 || !strings.Contains(in.Attachments[0].ExtractedText, "MAEU998877") {
			t.Fatalf("expected prepared attachment text and image data url passed to AI, got %+v", in)
		}
		return models.AIExtractedLogisticsResult{
			DocCategory:   "MIXED",
			SupplierName:  "Bosch GmbH",
			GoodsCategory: "Spares", // non-live populated field must NOT overwrite SHP-A's 'Machinery'
			Incoterm:      "CIF",    // non-live populated field must NOT overwrite SHP-A's 'FOB'
			InvoiceNumber: "INV-B-002",
			InvoiceDate:   "2026-11-10",
			Currency:      "USD",
			TotalValue:    1000.0,
			BLAWBNumber:   "maeu998877", // normalized match to MAEU-998877
			BLAWBDate:     "2026-11-12", // empty in DB -> should appear in diff
			VesselName:    "MV NEW HORIZON",
			ForwarderName: "Kuehne+Nagel",
			RevisedETA:    "2026-12-08",
			GrossWeightKg: 1450.5,
			Containers: []models.AIExtractedContainer{
				{ContainerNumber: "MSCU1111111", ContainerSizeType: "40HC"}, // existing
				{ContainerNumber: "MSCU9999999", ContainerSizeType: "40HC"}, // new
			},
			Lines: []models.AIExtractedLogisticsLine{
				{PartNumber: "PRT-100", Description: "Precision Valve", Unit: "NOS", Quantity: 20, UnitPrice: 50.0},
			},
			ModelUsed: "openrouter/free",
		}, nil
	}

	detail1, err := env.svc.SubmitPreparedEmail("EML-1", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-1", ExtractedText: "BL MAEU998877 Vessel MV NEW HORIZON", PrepStatus: "READY"},
	}, []string{"data:image/jpeg;base64,/9j/4AAQ=="})
	if err != nil {
		t.Fatalf("SubmitPreparedEmail EML-1 failed: %v", err)
	}
	if detail1.Summary.ProposalAction != "UPDATE_SHIPMENT" || detail1.Summary.MatchedShipmentID != "SHP-A" {
		t.Fatalf("expected BL match to SHP-A (higher priority than Invoice SHP-B), got action=%s matched=%s", detail1.Summary.ProposalAction, detail1.Summary.MatchedShipmentID)
	}
	if !strings.Contains(detail1.Summary.MatchReason, "BL/AWB") {
		t.Fatalf("expected MatchReason mentioning BL/AWB, got %q", detail1.Summary.MatchReason)
	}
	if detail1.Diff.InvoiceAction != "ADD_INVOICE" || detail1.Diff.InvoiceAlreadyExists {
		t.Fatalf("expected ADD_INVOICE and InvoiceAlreadyExists=false for SHP-A, got %+v", detail1.Diff)
	}
	if len(detail1.Diff.AddContainers) != 1 || detail1.Diff.AddContainers[0].ContainerNumber != "MSCU9999999" {
		t.Fatalf("expected 1 new AddContainer MSCU9999999, got %+v", detail1.Diff.AddContainers)
	}
	fMap := diffFieldMap(detail1.Diff.Fields)
	if fMap["revisedEta"].OldValue != "2026-12-01" || fMap["revisedEta"].NewValue != "2026-12-08" {
		t.Fatalf("expected revisedEta diff 2026-12-01 -> 2026-12-08, got %+v", fMap["revisedEta"])
	}
	if fMap["vesselName"].OldValue != "MV OLD VESSEL" || fMap["vesselName"].NewValue != "MV NEW HORIZON" {
		t.Fatalf("expected vesselName diff, got %+v", fMap["vesselName"])
	}
	if fMap["forwarderName"].NewValue != "Kuehne+Nagel" || fMap["blAwbDate"].NewValue != "2026-11-12" {
		t.Fatalf("expected empty DB fields forwarderName and blAwbDate in diff, got %+v", fMap)
	}
	if _, exists := fMap["goodsCategory"]; exists {
		t.Fatalf("expected non-empty non-live field goodsCategory NOT in diff, got %+v", fMap["goodsCategory"])
	}
	if _, exists := fMap["incoterm"]; exists {
		t.Fatalf("expected non-empty non-live field incoterm NOT in diff, got %+v", fMap["incoterm"])
	}

	// 2. Invoice# match -> SHP-B (which already has invoice INVREC-B -> invoiceAlreadyExists=true)
	seedTestStagedEmail(t, env.db, "EML-2", "gm-2", "Invoice INV-B-002", "Body 2", "PENDING_PREP", "ATT-2", "inv.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory:   "COMMERCIAL_INVOICE",
			SupplierName:  "Bosch GmbH",
			InvoiceNumber: "inv-b-002",
			InvoiceDate:   "2026-11-15",
			Currency:      "EUR",
			TotalValue:    2000.0,
			BLAWBNumber:   "UNMATCHED-BL-999",
			Lines: []models.AIExtractedLogisticsLine{
				{PartNumber: "PRT-100", Description: "Precision Valve", Unit: "NOS", Quantity: 10, UnitPrice: 50.0},
			},
			ModelUsed: "openrouter/free",
		}, nil
	}
	detail2, err := env.svc.SubmitPreparedEmail("EML-2", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-2", ExtractedText: "Invoice INV-B-002", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail EML-2 failed: %v", err)
	}
	if detail2.Summary.ProposalAction != "UPDATE_SHIPMENT" || detail2.Summary.MatchedShipmentID != "SHP-B" {
		t.Fatalf("expected Invoice match to SHP-B, got action=%s matched=%s", detail2.Summary.ProposalAction, detail2.Summary.MatchedShipmentID)
	}
	if !strings.Contains(detail2.Summary.MatchReason, "Invoice") {
		t.Fatalf("expected MatchReason mentioning Invoice, got %q", detail2.Summary.MatchReason)
	}
	if !detail2.Diff.InvoiceAlreadyExists || detail2.Diff.InvoiceAction != "NONE" || detail2.Diff.ExistingInvoiceID != "INVREC-B" || detail2.Diff.ExistingInvoiceStatus != "Draft" {
		t.Fatalf("expected invoiceAlreadyExists=true for SHP-B, got %+v", detail2.Diff)
	}

	// 3. Container# match -> SHP-B when BL & Invoice don't match
	seedTestStagedEmail(t, env.db, "EML-3", "gm-3", "Arrival Notice", "Body 3", "PENDING_PREP", "ATT-3", "an.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory:   "PRE_ALERT",
			ForwarderName: "DHL Global",
			RevisedETA:    "2026-12-14",
			Containers: []models.AIExtractedContainer{
				{ContainerNumber: "TEMU2222222", ContainerSizeType: "20GP"},
			},
			ModelUsed: "openrouter/free",
		}, nil
	}
	detail3, err := env.svc.SubmitPreparedEmail("EML-3", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-3", ExtractedText: "Container TEMU2222222 Revised ETA 2026-12-14", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail EML-3 failed: %v", err)
	}
	if detail3.Summary.ProposalAction != "UPDATE_SHIPMENT" || detail3.Summary.MatchedShipmentID != "SHP-B" {
		t.Fatalf("expected Container match to SHP-B, got action=%s matched=%s", detail3.Summary.ProposalAction, detail3.Summary.MatchedShipmentID)
	}
	if !strings.Contains(detail3.Summary.MatchReason, "Container") {
		t.Fatalf("expected MatchReason mentioning Container, got %q", detail3.Summary.MatchReason)
	}
	if detail3.Summary.ResolvedSupplierID != "SUP-1" || detail3.Summary.ApprovalStatus != "PENDING_REVIEW" {
		t.Fatalf("expected supplier inherited from matched shipment and PENDING_REVIEW, got supplier=%q status=%q", detail3.Summary.ResolvedSupplierID, detail3.Summary.ApprovalStatus)
	}

	eventsMu.Lock()
	if propEvents != 3 {
		eventsMu.Unlock()
		t.Fatalf("expected 3 gmail:proposals_updated events, got %d", propEvents)
	}
	eventsMu.Unlock()
}

func TestMatchShipment_FlagsFrozenOrReconciledBOE(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-FZ", "Frozen Supplier Ltd")

	// 1. Frozen shipment
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, bl_awb_number, status, is_frozen
		) VALUES (
			'SHP-FROZEN', 'SUP-FZ', 'INV-FZ-1', '2026-10-01', 'Parts',
			5000.0, 'USD', 'CIF', 'BL-FROZEN-1', 'delivered', 1
		)`); err != nil {
		t.Fatalf("insert frozen shipment: %v", err)
	}

	// 2. Unfrozen shipment with reconciled BOE calculation
	if _, err := env.db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid, boe_stage)
		VALUES ('BOE-REC-1', 'BE-REC-1', '2026-10-05', 'INMAA4', 400000, 75000, 75000, 'FINAL_COPY')`); err != nil {
		t.Fatalf("insert BOE-REC-1: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, bl_awb_number, boe_id, status, is_frozen
		) VALUES (
			'SHP-BOE-REC', 'SUP-FZ', 'INV-BOE-1', '2026-10-02', 'Parts',
			6000.0, 'USD', 'CIF', 'BL-BOE-REC-1', 'BOE-REC-1', 'ready-dly', 0
		)`); err != nil {
		t.Fatalf("insert SHP-BOE-REC: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-REC-1', 'SHP-BOE-REC', 'BOE-REC-1', 'Frozen Supplier Ltd', 'INV-BOE-1', 'Reconciled', '{}', '[]', '{}')`); err != nil {
		t.Fatalf("insert boe_calculations: %v", err)
	}

	// 3. Unfrozen shipment with FIRST_COPY unpaid BOE (must NOT be blocked)
	if _, err := env.db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid, boe_stage)
		VALUES ('BOE-FC-1', 'BE-FC-1', '2026-11-20', 'INMAA4', 200000, 35000, 0, 'FIRST_COPY')`); err != nil {
		t.Fatalf("insert BOE-FC-1: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, bl_awb_number, boe_id, status, is_frozen
		) VALUES (
			'SHP-BOE-FC', 'SUP-FZ', 'INV-FC-1', '2026-11-18', 'Parts',
			3000.0, 'USD', 'CIF', 'BL-BOE-FC-1', 'BOE-FC-1', 'customs-clearance', 0
		)`); err != nil {
		t.Fatalf("insert SHP-BOE-FC: %v", err)
	}

	aiMock := &mockAIExtractor{}
	env.svc.SetAIExtractor(aiMock)

	// Frozen test
	seedTestStagedEmail(t, env.db, "EML-FZ", "gm-fz", "Update BL-FROZEN-1", "ETA update", "PENDING_PREP", "ATT-FZ", "upd.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory: "BL_DETAILS",
			BLAWBNumber: "BL-FROZEN-1",
			RevisedETA:  "2026-12-20",
			ModelUsed:   "openrouter/free",
		}, nil
	}
	dFrozen, err := env.svc.SubmitPreparedEmail("EML-FZ", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-FZ", ExtractedText: "BL-FROZEN-1", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail frozen failed: %v", err)
	}
	if dFrozen.Diff.BlockedReason == "" || dFrozen.Summary.BlockedReason == "" || !strings.Contains(strings.ToLower(dFrozen.Diff.BlockedReason), "frozen") {
		t.Fatalf("expected BlockedReason mentioning frozen shipment, got diff=%q summary=%q", dFrozen.Diff.BlockedReason, dFrozen.Summary.BlockedReason)
	}

	// Reconciled BOE test
	seedTestStagedEmail(t, env.db, "EML-REC", "gm-rec", "Update BL-BOE-REC-1", "Vessel update", "PENDING_PREP", "ATT-REC", "upd2.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory: "BL_DETAILS",
			BLAWBNumber: "BL-BOE-REC-1",
			VesselName:  "MV CHANGED",
			ModelUsed:   "openrouter/free",
		}, nil
	}
	dRec, err := env.svc.SubmitPreparedEmail("EML-REC", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-REC", ExtractedText: "BL-BOE-REC-1", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail reconciled BOE failed: %v", err)
	}
	if dRec.Diff.BlockedReason == "" || dRec.Summary.BlockedReason == "" || !strings.Contains(strings.ToLower(dRec.Diff.BlockedReason), "boe") {
		t.Fatalf("expected BlockedReason mentioning reconciled/final BOE, got diff=%q summary=%q", dRec.Diff.BlockedReason, dRec.Summary.BlockedReason)
	}

	// First Copy BOE should NOT be blocked
	seedTestStagedEmail(t, env.db, "EML-FC", "gm-fc", "Update BL-BOE-FC-1", "ETA update", "PENDING_PREP", "ATT-FC", "upd3.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory: "BL_DETAILS",
			BLAWBNumber: "BL-BOE-FC-1",
			RevisedETA:  "2026-12-22",
			ModelUsed:   "openrouter/free",
		}, nil
	}
	dFC, err := env.svc.SubmitPreparedEmail("EML-FC", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-FC", ExtractedText: "BL-BOE-FC-1", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail FIRST_COPY BOE failed: %v", err)
	}
	if dFC.Diff.BlockedReason != "" || dFC.Summary.BlockedReason != "" {
		t.Fatalf("expected no BlockedReason for FIRST_COPY BOE, got diff=%q summary=%q", dFC.Diff.BlockedReason, dFC.Summary.BlockedReason)
	}
}

func TestValidateMasters_MissingSupplierAndPartsAndRecheck(t *testing.T) {
	env := setupGmailEnv(t)

	// Seed only one of the two parts; supplier 'Shenzhen Precision Co., Ltd.' and 'PRT-NEW-99' are missing.
	seedTestItem(t, env.db, "ITM-EX-1", "PRT-EXIST-01", "Existing Relay", "PCS", "85364900", 12.0, "7.5", "10", "18")

	// Use SyncNow with a plain-text + CSV email (PENDING_AI) to verify ProcessPendingAIEmails hook too.
	csvBytes := []byte("part,qty,price\nPRT-EXIST-01,10,12.00\nPRT-NEW-99,5,45.00\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "val-token",
				"refresh_token": "val-refresh",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "inbox@company.com"})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]string{{"id": "msg-masters-1", "threadId": "thr-m1"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-masters-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "msg-masters-1",
				"threadId": "thr-m1",
				"payload": map[string]any{
					"mimeType": "multipart/mixed",
					"headers": []map[string]string{
						{"name": "From", "value": "ops@company.com"},
						{"name": "Subject", "value": "Fwd: Invoice INV-2026-777"},
					},
					"parts": []map[string]any{
						{
							"mimeType": "text/plain",
							"body":     map[string]any{"data": b64url([]byte("Please book INV-2026-777 from Shenzhen Precision Co., Ltd."))},
						},
						{
							"filename": "lines.csv",
							"mimeType": "text/csv",
							"body":     map[string]any{"data": b64url(csvBytes), "size": len(csvBytes)},
						},
					},
				},
			})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	seedConnectedGmailAccount(t, env, srv)

	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "COMMERCIAL_INVOICE",
				SupplierName:  "Shenzhen Precision Co., Ltd.",
				GoodsCategory: "Electronics",
				Incoterm:      "CIF",
				ShipmentMode:  "AIR",
				ShipmentType:  "AIR",
				InvoiceNumber: "INV-2026-777",
				InvoiceDate:   "2026-12-01",
				Currency:      "USD",
				TotalValue:    345.0,
				BLAWBNumber:   "17699887766",
				Lines: []models.AIExtractedLogisticsLine{
					{PartNumber: "PRT-EXIST-01", Description: "Existing Relay", Unit: "PCS", Quantity: 10, UnitPrice: 12.0},
					{PartNumber: "PRT-NEW-99", Description: "New Sensor Module", Unit: "PCS", Quantity: 5, UnitPrice: 45.0},
				},
				ModelUsed: "openrouter/free",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	syncRes, err := env.svc.SyncNow()
	if err != nil {
		t.Fatalf("SyncNow failed: %v", err)
	}
	if syncRes.ProcessedCount != 1 {
		t.Fatalf("expected ProcessPendingAIEmails to process 1 PENDING_AI email, got ProcessedCount=%d", syncRes.ProcessedCount)
	}

	var propID, approvalStatus, missingJSON, extractedJSON string
	err = env.db.QueryRow(`
		SELECT p.id, p.approval_status, p.missing_masters_json, p.extracted_json
		FROM gmail_agent_proposals p
		JOIN gmail_agent_emails e ON e.id = p.email_id
		WHERE e.gmail_message_id = 'msg-masters-1'`).
		Scan(&propID, &approvalStatus, &missingJSON, &extractedJSON)
	if err != nil {
		t.Fatalf("query proposal failed: %v", err)
	}
	if approvalStatus != "NEEDS_MASTER_DATA" {
		t.Fatalf("expected NEEDS_MASTER_DATA, got %q", approvalStatus)
	}

	var alert models.GmailMissingMastersAlert
	if err := json.Unmarshal([]byte(missingJSON), &alert); err != nil {
		t.Fatalf("unmarshal missing_masters_json: %v", err)
	}
	if !alert.HasMissing || !alert.MissingSupplier || alert.InvoiceNumber != "INV-2026-777" {
		t.Fatalf("unexpected missing masters alert: %+v", alert)
	}
	if len(alert.MissingParts) != 1 || alert.MissingParts[0].PartNumber != "PRT-NEW-99" || alert.MissingParts[0].InvoiceNumber != "INV-2026-777" {
		t.Fatalf("expected missing part PRT-NEW-99 for INV-2026-777, got %+v", alert.MissingParts)
	}
	if !strings.Contains(alert.Message, "INV-2026-777") || !strings.Contains(alert.Message, "Shenzhen Precision Co., Ltd.") || !strings.Contains(alert.Message, "PRT-NEW-99") {
		t.Fatalf("expected alert message to name Invoice No, Supplier, and missing Part No, got %q", alert.Message)
	}

	// Verify HSN Rule: matched line gets item_master HSN/duty rates; unmatched line keeps empty HSN/0 rates.
	var stagedPayload models.GmailExtractedPayload
	if err := json.Unmarshal([]byte(extractedJSON), &stagedPayload); err != nil {
		t.Fatalf("unmarshal extracted_json: %v", err)
	}
	if len(stagedPayload.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(stagedPayload.Lines))
	}
	if !stagedPayload.Lines[0].Matched || stagedPayload.Lines[0].HSNCode != "85364900" || stagedPayload.Lines[0].DutyPercent != 7.5 || stagedPayload.Lines[0].SWSPercent != 10 || stagedPayload.Lines[0].IGSTPercent != 18 {
		t.Fatalf("expected matched line 0 populated from item_master, got %+v", stagedPayload.Lines[0])
	}
	if stagedPayload.Lines[1].Matched || stagedPayload.Lines[1].HSNCode != "" || stagedPayload.Lines[1].DutyPercent != 0 || stagedPayload.Lines[1].SWSPercent != 0 || stagedPayload.Lines[1].IGSTPercent != 0 {
		t.Fatalf("expected unmatched line 1 to have empty HSN and 0 duty rates, got %+v", stagedPayload.Lines[1])
	}

	// Now create missing Supplier (normalized name match without 'Co., Ltd.') and missing Item in DB, then RecheckMasters.
	seedTestSupplier(t, env.db, "SUP-SZ-1", "Shenzhen Precision")
	seedTestItem(t, env.db, "ITM-NEW-99", "PRT-NEW-99", "New Sensor Module", "PCS", "90318000", 40.0, "10.0", "10", "18")

	rechecked, err := env.svc.RecheckMasters(propID)
	if err != nil {
		t.Fatalf("RecheckMasters failed: %v", err)
	}
	if rechecked.Summary.ApprovalStatus != "PENDING_REVIEW" {
		t.Fatalf("expected PENDING_REVIEW after RecheckMasters, got %q (missing=%+v)", rechecked.Summary.ApprovalStatus, rechecked.MissingMasters)
	}
	if rechecked.MissingMasters.HasMissing || len(rechecked.MissingMasters.MissingParts) != 0 || rechecked.MissingMasters.MissingSupplier {
		t.Fatalf("expected empty missing masters after recheck, got %+v", rechecked.MissingMasters)
	}
	if rechecked.Summary.ResolvedSupplierID != "SUP-SZ-1" || rechecked.Summary.ResolvedSupplierName != "Shenzhen Precision" {
		t.Fatalf("expected resolved supplier SUP-SZ-1, got id=%q name=%q", rechecked.Summary.ResolvedSupplierID, rechecked.Summary.ResolvedSupplierName)
	}
	if len(rechecked.Extracted.Lines) != 2 {
		t.Fatalf("expected 2 lines after recheck, got %d", len(rechecked.Extracted.Lines))
	}
	ln1 := rechecked.Extracted.Lines[1]
	if !ln1.Matched || ln1.ItemID != "ITM-NEW-99" || ln1.HSNCode != "90318000" || ln1.DutyPercent != 10.0 || ln1.SWSPercent != 10.0 || ln1.IGSTPercent != 18.0 || !ln1.PriceDiverged {
		t.Fatalf("expected rechecked line 1 populated strictly from item_master with PriceDiverged=true (45 vs 40), got %+v", ln1)
	}
}

func TestRunScheduledSync_ProcessesPendingAIWithoutUserSession(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-SYS", "Alpine Logistics GmbH")
	seedTestItem(t, env.db, "ITM-SYS", "PRT-SYS-1", "Hydraulic Seal", "NOS", "40169320", 15.0, "10", "10", "18")

	// Mock Gmail + OpenRouter HTTP servers
	gmailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "sched-ai-token",
				"refresh_token": "sched-ai-refresh",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "sched-ai@company.com"})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]string{{"id": "msg-sched-ai", "threadId": "thr-sa"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-sched-ai":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "msg-sched-ai",
				"threadId": "thr-sa",
				"payload": map[string]any{
					"mimeType": "text/plain",
					"headers": []map[string]string{
						{"name": "From", "value": "ops@company.com"},
						{"name": "Subject", "value": "Pre-alert INV-SYS-01"},
					},
					"body": map[string]any{"data": b64url([]byte("Supplier Alpine Logistics GmbH, Invoice INV-SYS-01, Part PRT-SYS-1 x 10 @ 15.00 USD"))},
				},
			})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	}))
	defer gmailSrv.Close()

	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload := `{
			"docCategory": "PRE_ALERT",
			"supplierName": "Alpine Logistics GmbH",
			"goodsCategory": "Spares",
			"incoterm": "CIF",
			"shipmentMode": "AIR",
			"shipmentType": "AIR",
			"invoiceNumber": "INV-SYS-01",
			"invoiceDate": "2026-12-02",
			"currency": "USD",
			"totalValue": 150.0,
			"blAwbNumber": "17655443322",
			"lines": [{"partNumber":"PRT-SYS-1","description":"Hydraulic Seal","unit":"NOS","quantity":10,"unitPrice":15.0}]
		}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "openrouter/free",
			"choices": []map[string]any{{"message": map[string]any{"content": payload}}},
		})
	}))
	defer aiSrv.Close()

	seedConnectedGmailAccount(t, env, gmailSrv)

	aiSvc := ai.NewService(env.db, env.sec, env.aud, env.secrets)
	aiSvc.BaseURL = aiSrv.URL
	if _, err := aiSvc.SaveAPIKey("sk-or-v1-schedtestkey1234567890"); err != nil {
		t.Fatalf("SaveAPIKey failed: %v", err)
	}
	if _, err := aiSvc.SaveSettings(models.SaveAISettingsInput{
		Enabled:             true,
		PrimaryModel:        "openrouter/free",
		DailyCallLimit:      25,
		RedactSensitiveData: true,
	}); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	env.svc.SetAIExtractor(aiSvc)
	env.svc.SetScheduledAIExtractor(ai.NewSystemLogisticsExtractor(aiSvc))

	// Log out user session so scheduler runs unauthenticated.
	if err := env.sec.Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}

	if err := env.svc.RunScheduledSync(context.Background()); err != nil {
		t.Fatalf("RunScheduledSync unauthenticated failed: %v", err)
	}

	var propAction, approvalStatus, supplierID string
	err := env.db.QueryRow(`
		SELECT p.proposal_action, p.approval_status, COALESCE(p.resolved_supplier_id, '')
		FROM gmail_agent_proposals p
		JOIN gmail_agent_emails e ON e.id = p.email_id
		WHERE e.gmail_message_id = 'msg-sched-ai'`).
		Scan(&propAction, &approvalStatus, &supplierID)
	if err != nil {
		t.Fatalf("expected proposal staged by RunScheduledSync without session, err=%v", err)
	}
	if propAction != "CREATE_SHIPMENT" || approvalStatus != "PENDING_REVIEW" || supplierID != "SUP-SYS" {
		t.Fatalf("unexpected proposal staged: action=%s status=%s sup=%s", propAction, approvalStatus, supplierID)
	}

	// Verify RBAC gates on interactive methods while logged out / viewer.
	if _, err := env.svc.SubmitPreparedEmail("EML-X", nil, nil); err == nil {
		t.Fatalf("expected unauthenticated SubmitPreparedEmail to fail")
	}
	if _, err := env.svc.RecheckMasters("PRP-X"); err == nil {
		t.Fatalf("expected unauthenticated RecheckMasters to fail")
	}
	switchSessionRole(t, env, "viewer")
	if _, err := env.svc.SubmitPreparedEmail("EML-X", nil, nil); err == nil {
		t.Fatalf("expected viewer SubmitPreparedEmail to fail")
	}
	if _, err := env.svc.RecheckMasters("PRP-X"); err == nil {
		t.Fatalf("expected viewer RecheckMasters to fail")
	}
}

func TestSync_TransientAIDisabledOrQuotaLeavesPendingAIAndSyncSuccess(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-TR", "Transient Test Supplier")
	seedTestItem(t, env.db, "ITM-TR", "PRT-TR-1", "Test Gasket", "NOS", "40169320", 10.0, "10", "10", "18")

	gmailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "transient-token",
				"refresh_token": "transient-refresh",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "transient@company.com"})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]string{{"id": "msg-transient-1", "threadId": "thr-tr1"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/v1/users/me/messages/msg-transient-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "msg-transient-1",
				"threadId": "thr-tr1",
				"payload": map[string]any{
					"mimeType": "text/plain",
					"headers": []map[string]string{
						{"name": "From", "value": "ops@company.com"},
						{"name": "Subject", "value": "Pre-alert INV-TR-01"},
					},
					"body": map[string]any{"data": b64url([]byte("Supplier Transient Test Supplier, Invoice INV-TR-01, Part PRT-TR-1 x 5 @ 10.00 USD"))},
				},
			})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	}))
	defer gmailSrv.Close()

	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload := `{
			"docCategory": "PRE_ALERT",
			"supplierName": "Transient Test Supplier",
			"goodsCategory": "Spares",
			"incoterm": "CIF",
			"shipmentMode": "AIR",
			"shipmentType": "AIR",
			"invoiceNumber": "INV-TR-01",
			"invoiceDate": "2026-12-03",
			"currency": "USD",
			"totalValue": 50.0,
			"blAwbNumber": "17611223344",
			"lines": [{"partNumber":"PRT-TR-1","description":"Test Gasket","unit":"NOS","quantity":5,"unitPrice":10.0}]
		}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "openrouter/free",
			"choices": []map[string]any{{"message": map[string]any{"content": payload}}},
		})
	}))
	defer aiSrv.Close()

	seedConnectedGmailAccount(t, env, gmailSrv)

	// Wire real *ai.Service while AI is disabled (default) and no API key is saved.
	aiSvc := ai.NewService(env.db, env.sec, env.aud, env.secrets)
	aiSvc.BaseURL = aiSrv.URL
	env.svc.SetAIExtractor(aiSvc)

	// 1. Sync with NewEmailsCount=1 and AI disabled -> must report SUCCESS (not PARTIAL/FAILED) and keep PENDING_AI.
	res1, err := env.svc.SyncNow()
	if err != nil {
		t.Fatalf("SyncNow with disabled AI failed: %v", err)
	}
	if res1.NewEmailsCount != 1 || res1.ProcessedCount != 0 || res1.ErrorCount != 0 || len(res1.Errors) != 0 {
		t.Fatalf("expected NewEmailsCount=1 ProcessedCount=0 ErrorCount=0 when AI disabled, got %+v", res1)
	}
	cfg1, err := env.svc.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig failed: %v", err)
	}
	if cfg1.LastSyncStatus != "SUCCESS" || cfg1.LastSyncError != "" {
		t.Fatalf("expected LastSyncStatus=SUCCESS with empty LastSyncError, got status=%q err=%q", cfg1.LastSyncStatus, cfg1.LastSyncError)
	}
	var procStatus1 string
	if err := env.db.QueryRow(`SELECT processing_status FROM gmail_agent_emails WHERE gmail_message_id = 'msg-transient-1'`).Scan(&procStatus1); err != nil {
		t.Fatalf("query email status: %v", err)
	}
	if procStatus1 != "PENDING_AI" {
		t.Fatalf("expected email to remain PENDING_AI, got %q", procStatus1)
	}

	// 2. Subsequent sync with NewEmailsCount=0 and AI still disabled -> must still report SUCCESS (not FAILED).
	res2, err := env.svc.SyncNow()
	if err != nil {
		t.Fatalf("second SyncNow with disabled AI failed: %v", err)
	}
	if res2.NewEmailsCount != 0 || res2.ProcessedCount != 0 || res2.ErrorCount != 0 {
		t.Fatalf("expected 0 errors on idle sync with disabled AI, got %+v", res2)
	}
	cfg2, _ := env.svc.GetConfig()
	if cfg2.LastSyncStatus != "SUCCESS" {
		t.Fatalf("expected LastSyncStatus=SUCCESS when NewEmailsCount=0 and AI disabled, got %q (err=%q)", cfg2.LastSyncStatus, cfg2.LastSyncError)
	}

	// 3. Enable AI + API key, but exhaust daily quota -> must still remain PENDING_AI with LastSyncStatus=SUCCESS.
	if _, err := aiSvc.SaveAPIKey("sk-or-v1-transienttestkey123456"); err != nil {
		t.Fatalf("SaveAPIKey failed: %v", err)
	}
	if _, err := aiSvc.SaveSettings(models.SaveAISettingsInput{
		Enabled:             true,
		PrimaryModel:        "openrouter/free",
		DailyCallLimit:      1,
		RedactSensitiveData: true,
	}); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	todayUTC := time.Now().UTC().Format("2006-01-02")
	if _, err := env.db.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES ('ai_openrouter_usage', ?, datetime('now'))
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		fmt.Sprintf(`{"dateUtc":%q,"count":1}`, todayUTC),
	); err != nil {
		t.Fatalf("seed daily quota exhaustion: %v", err)
	}

	res3, err := env.svc.SyncNow()
	if err != nil {
		t.Fatalf("SyncNow at daily quota failed: %v", err)
	}
	if res3.ErrorCount != 0 || res3.ProcessedCount != 0 {
		t.Fatalf("expected ErrorCount=0 ProcessedCount=0 at daily quota, got %+v", res3)
	}
	cfg3, _ := env.svc.GetConfig()
	if cfg3.LastSyncStatus != "SUCCESS" {
		t.Fatalf("expected LastSyncStatus=SUCCESS at daily quota, got %q (err=%q)", cfg3.LastSyncStatus, cfg3.LastSyncError)
	}

	// 4. Raise daily quota -> next SyncNow processes the staged PENDING_AI email into a proposal.
	if _, err := aiSvc.SaveSettings(models.SaveAISettingsInput{
		Enabled:             true,
		PrimaryModel:        "openrouter/free",
		DailyCallLimit:      25,
		RedactSensitiveData: true,
	}); err != nil {
		t.Fatalf("SaveSettings raise quota failed: %v", err)
	}
	res4, err := env.svc.SyncNow()
	if err != nil {
		t.Fatalf("SyncNow after quota increase failed: %v", err)
	}
	if res4.ProcessedCount != 1 || res4.ErrorCount != 0 {
		t.Fatalf("expected ProcessedCount=1 ErrorCount=0 after quota increase, got %+v", res4)
	}
	var procStatus4 string
	if err := env.db.QueryRow(`SELECT processing_status FROM gmail_agent_emails WHERE gmail_message_id = 'msg-transient-1'`).Scan(&procStatus4); err != nil {
		t.Fatalf("query email status after recovery: %v", err)
	}
	if procStatus4 != "PROCESSED" {
		t.Fatalf("expected PROCESSED after recovery, got %q", procStatus4)
	}
}

func seedStagedAttachmentPayload(t *testing.T, db *sql.DB, attID, dbKey string, raw []byte) {
	t.Helper()
	enc, err := crypto.EncryptBytesAESGCM(raw, []byte(dbKey))
	if err != nil {
		t.Fatalf("encrypt attachment payload %s: %v", attID, err)
	}
	if _, err := db.Exec(`UPDATE gmail_agent_attachments SET encrypted_payload = ? WHERE id = ?`, enc, attID); err != nil {
		t.Fatalf("seed encrypted_payload %s: %v", attID, err)
	}
}

func TestApproveProposal_CreateShipmentAndDraftInvoice(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-CR-1", "Tokyo Precision Co Ltd")
	seedTestItem(t, env.db, "ITM-CR-1", "PRT-CR-1", "Servo Motor", "PCS", "85015110", 120.0, "7.5", "10", "18")
	seedTestItem(t, env.db, "ITM-CR-2", "PRT-CR-2", "Encoder Cable", "NOS", "85444290", 25.0, "10.0", "10", "18")

	seedTestStagedEmail(t, env.db, "EML-CR-1", "gm-cr-1", "Pre-Alert INV-CR-2026-01", "Please see invoice and BL.", "PENDING_PREP", "ATT-CR-1", "invoice.pdf")
	seedStagedAttachmentPayload(t, env.db, "ATT-CR-1", env.dbKey, []byte("%PDF-1.4\nsecret-pdf-bytes"))

	var eventsMu sync.Mutex
	propEvents := 0
	env.svc.SetEventEmitter(func(name string, _ any) {
		if name == "gmail:proposals_updated" {
			eventsMu.Lock()
			propEvents++
			eventsMu.Unlock()
		}
	})

	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "MIXED",
				SupplierName:  "Tokyo Precision Co Ltd",
				GoodsCategory: "Automation",
				Incoterm:      "CIF",
				ShipmentMode:  "SEA",
				ShipmentType:  "FCL",
				InvoiceNumber: "INV-CR-2026-01",
				InvoiceDate:   "01-12-2026",
				Currency:      "USD",
				TotalValue:    1450.0,
				BLAWBNumber:   "ONEY-998811",
				BLAWBDate:     "2026-12-01",
				VesselName:    "MV ONE HARMONY",
				ForwarderName: "Nippon Express",
				CHAName:       "Alpha CHA",
				DONumber:      "DO-771",
				DOReleaseDate: "2026-12-03",
				DOStatus:      "RELEASED",
				ETD:           "2026-12-01",
				ETA:           "2026-12-18",
				GrossWeightKg: 620.5,
				Containers: []models.AIExtractedContainer{
					{ContainerNumber: "ONEU1234567", ContainerSizeType: "40HC"},
				},
				Lines: []models.AIExtractedLogisticsLine{
					{PartNumber: "PRT-CR-1", Description: "Servo Motor", Unit: "PCS", Quantity: 10, UnitPrice: 120.0},
					{PartNumber: "PRT-CR-2", Description: "Encoder Cable", Unit: "NOS", Quantity: 10, UnitPrice: 25.0},
				},
				ModelUsed: "openrouter/free",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	staged, err := env.svc.SubmitPreparedEmail("EML-CR-1", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-CR-1", ExtractedText: "INV-CR-2026-01 ONEY-998811", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail failed: %v", err)
	}

	// Verify ListProposals & GetPendingCount & GetProposalDetail before approval.
	countsBefore, err := env.svc.GetPendingCount()
	if err != nil {
		t.Fatalf("GetPendingCount failed: %v", err)
	}
	if countsBefore.PendingReview != 1 || countsBefore.NeedsActionTotal != 1 || countsBefore.ApprovedCount != 0 {
		t.Fatalf("unexpected counts before approval: %+v", countsBefore)
	}
	needsActionList, err := env.svc.ListProposals("NEEDS_ACTION")
	if err != nil || len(needsActionList) != 1 || needsActionList[0].ID != staged.Summary.ID {
		t.Fatalf("expected 1 proposal in NEEDS_ACTION list, got len=%d err=%v", len(needsActionList), err)
	}
	fetchedDetail, err := env.svc.GetProposalDetail(staged.Summary.ID)
	if err != nil || fetchedDetail.Summary.ID != staged.Summary.ID {
		t.Fatalf("GetProposalDetail failed: %v", err)
	}

	// Viewer must NOT be able to approve.
	switchSessionRole(t, env, "viewer")
	if _, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID: staged.Summary.ID,
		SupplierID: "SUP-CR-1",
	}); err == nil {
		t.Fatalf("expected viewer ApproveProposal to be denied")
	}

	switchSessionRole(t, env, "operator")
	approved, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         staged.Summary.ID,
		SupplierID:         "SUP-CR-1",
		CreateDraftInvoice: true,
		GoodsCategory:      "Automation",
		Incoterm:           "CIF",
		ShipmentMode:       "SEA",
		ShipmentType:       "FCL",
		InvoiceNumber:      "INV-CR-2026-01",
		InvoiceDate:        "01-12-2026",
		Currency:           "USD",
		InvoiceValue:       1450.0,
		BLAWBNumber:        "ONEY-998811",
		BLAWBDate:          "2026-12-01",
		VesselName:         "MV ONE HARMONY",
		ForwarderName:      "Nippon Express",
		CHAName:            "Alpha CHA",
		DONumber:           "DO-771",
		DOReleaseDate:      "2026-12-03",
		DOStatus:           "RELEASED",
		ETD:                "2026-12-01",
		ETA:                "2026-12-18",
		GrossWeightKg:      620.5,
		Containers: []models.GmailExtractedContainer{
			{ContainerNumber: "ONEU1234567", ContainerSizeType: "40HC"},
		},
		InvoiceLines: []models.ApproveGmailInvoiceLineInput{
			{ItemID: "ITM-CR-1", PartNumber: "PRT-CR-1", Description: "Servo Motor", Unit: "PCS", Quantity: 10, UnitPrice: 120.0, ContainerNumber: "ONEU1234567"},
			{ItemID: "ITM-CR-2", PartNumber: "PRT-CR-2", Description: "Encoder Cable", Unit: "NOS", Quantity: 10, UnitPrice: 25.0, ContainerNumber: "ONEU1234567"},
		},
	})
	if err != nil {
		t.Fatalf("ApproveProposal failed: %v", err)
	}
	if approved.Summary.ApprovalStatus != "APPROVED" || approved.ApprovedShipmentID == "" || approved.ApprovedInvoiceID == "" {
		t.Fatalf("expected APPROVED with shipment & invoice IDs, got status=%s shp=%q inv=%q", approved.Summary.ApprovalStatus, approved.ApprovedShipmentID, approved.ApprovedInvoiceID)
	}
	if approved.ReviewedBy == "" || approved.ReviewedAt == "" {
		t.Fatalf("expected ReviewedBy and ReviewedAt populated, got by=%q at=%q", approved.ReviewedBy, approved.ReviewedAt)
	}

	// Verify shipment row created with normalized date & default in-transit status (since BL present).
	var supID, invNo, invDate, shStatus, contSummary string
	var invVal float64
	if err := env.db.QueryRow(`
		SELECT supplier_id, invoice_number, invoice_date, invoice_value, status, COALESCE(container_number, '')
		FROM shipments WHERE id = ? AND deleted_at IS NULL`, approved.ApprovedShipmentID,
	).Scan(&supID, &invNo, &invDate, &invVal, &shStatus, &contSummary); err != nil {
		t.Fatalf("query created shipment: %v", err)
	}
	if supID != "SUP-CR-1" || invNo != "INV-CR-2026-01" || invDate != "2026-12-01" || invVal != 1450.0 || shStatus != "in-transit" || contSummary != "ONEU1234567" {
		t.Fatalf("unexpected shipment row: sup=%s inv=%s date=%s val=%v status=%s cont=%s", supID, invNo, invDate, invVal, shStatus, contSummary)
	}

	// Verify shipment_containers created.
	var contID, contSize string
	if err := env.db.QueryRow(`
		SELECT id, container_size_type
		FROM shipment_containers
		WHERE shipment_id = ? AND container_number = 'ONEU1234567' AND deleted_at IS NULL`, approved.ApprovedShipmentID,
	).Scan(&contID, &contSize); err != nil {
		t.Fatalf("query created container: %v", err)
	}
	if contSize != "40HC" {
		t.Fatalf("expected container size 40HC, got %q", contSize)
	}

	// Verify invoice created with status = 'Draft' and 2 invoice_line_items linked to container_id.
	var invStatus string
	if err := env.db.QueryRow(`SELECT status FROM invoices WHERE id = ? AND shipment_id = ? AND deleted_at IS NULL`,
		approved.ApprovedInvoiceID, approved.ApprovedShipmentID,
	).Scan(&invStatus); err != nil {
		t.Fatalf("query created invoice: %v", err)
	}
	if invStatus != "Draft" {
		t.Fatalf("expected invoice status 'Draft', got %q", invStatus)
	}

	var lineCount int
	var linkedContCount int
	if err := env.db.QueryRow(`
		SELECT COUNT(*), SUM(CASE WHEN container_id = ? THEN 1 ELSE 0 END)
		FROM invoice_line_items
		WHERE invoice_id = ? AND deleted_at IS NULL`, contID, approved.ApprovedInvoiceID,
	).Scan(&lineCount, &linkedContCount); err != nil {
		t.Fatalf("query invoice_line_items: %v", err)
	}
	if lineCount != 2 || linkedContCount != 2 {
		t.Fatalf("expected 2 invoice lines linked to container %s, got count=%d linked=%d", contID, lineCount, linkedContCount)
	}

	// Verify encrypted_payload cleared on terminal APPROVED status.
	var payloadLen sql.NullInt64
	if err := env.db.QueryRow(`SELECT LENGTH(encrypted_payload) FROM gmail_agent_attachments WHERE id = 'ATT-CR-1'`).Scan(&payloadLen); err != nil {
		t.Fatalf("query attachment payload length: %v", err)
	}
	if payloadLen.Valid && payloadLen.Int64 > 0 {
		t.Fatalf("expected encrypted_payload cleared (NULL) on approval, got len=%d", payloadLen.Int64)
	}

	// Verify audit entries recorded for shipments, invoices, and gmail_agent_proposals.
	var auditCount int
	if err := env.db.QueryRow(`
		SELECT COUNT(*) FROM audit_logs
		WHERE row_id IN (?, ?, ?)`,
		approved.ApprovedShipmentID, approved.ApprovedInvoiceID, staged.Summary.ID,
	).Scan(&auditCount); err != nil {
		t.Fatalf("query audit_logs: %v", err)
	}
	if auditCount < 3 {
		t.Fatalf("expected at least 3 audit_logs entries (shipment, invoice, proposal), got %d", auditCount)
	}

	countsAfter, err := env.svc.GetPendingCount()
	if err != nil {
		t.Fatalf("GetPendingCount after approval failed: %v", err)
	}
	if countsAfter.PendingReview != 0 || countsAfter.NeedsActionTotal != 0 || countsAfter.ApprovedCount != 1 {
		t.Fatalf("unexpected counts after approval: %+v", countsAfter)
	}

	eventsMu.Lock()
	if propEvents < 2 {
		eventsMu.Unlock()
		t.Fatalf("expected at least 2 gmail:proposals_updated events (stage + approve), got %d", propEvents)
	}
	eventsMu.Unlock()
}

func TestApproveProposal_IgnoresInvoiceHSNAndUsesItemMaster(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-HSN", "Berlin Optics GmbH")
	// Master HSN is 90021100, BCD=10, SWS=10, IGST=18, Master UnitPrice=100.0
	seedTestItem(t, env.db, "ITM-HSN-1", "PRT-OPT-1", "Optical Lens", "NOS", "90021100", 100.0, "10.0", "10.0", "18.0")

	seedTestStagedEmail(t, env.db, "EML-HSN", "gm-hsn", "Invoice INV-HSN-01", "Invoice with supplier HSN 99999999", "PENDING_AI", "", "")
	// Poison extracted_json in DB with bogus HSN/rates to prove ApproveProposal re-fetches strictly from items table.
	poisonExtracted, _ := json.Marshal(models.GmailExtractedPayload{
		DocCategory:   "COMMERCIAL_INVOICE",
		SupplierName:  "Berlin Optics GmbH",
		InvoiceNumber: "INV-HSN-01",
		InvoiceDate:   "2026-12-01",
		Currency:      "EUR",
		TotalValue:    550.0,
		Lines: []models.GmailExtractedLine{
			{
				PartNumber:  "PRT-OPT-1",
				Description: "Optical Lens",
				Unit:        "NOS",
				Quantity:    5,
				UnitPrice:   110.0,
				ItemID:      "ITM-HSN-1",
				HSNCode:     "99999999",
				DutyPercent: 99.0,
				SWSPercent:  99.0,
				IGSTPercent: 99.0,
				Matched:     true,
			},
		},
	})
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := env.db.Exec(`
		INSERT INTO gmail_agent_proposals (
			id, email_id, proposal_action, doc_category, resolved_supplier_id,
			extracted_json, diff_json, missing_masters_json, approval_status, created_at, updated_at
		) VALUES ('PRP-HSN-1', 'EML-HSN', 'CREATE_SHIPMENT', 'COMMERCIAL_INVOICE', 'SUP-HSN', ?, '{}', '{}', 'PENDING_REVIEW', ?, ?)`,
		string(poisonExtracted), now, now,
	); err != nil {
		t.Fatalf("seed proposal PRP-HSN-1: %v", err)
	}

	// Verify invalid/inactive ItemID or SupplierID is rejected cleanly before mutating DB.
	if _, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         "PRP-HSN-1",
		SupplierID:         "SUP-NONEXISTENT",
		CreateDraftInvoice: true,
		InvoiceNumber:      "INV-HSN-01",
		InvoiceDate:        "2026-12-01",
		InvoiceLines: []models.ApproveGmailInvoiceLineInput{
			{ItemID: "ITM-HSN-1", PartNumber: "PRT-OPT-1", Quantity: 5, UnitPrice: 110.0},
		},
	}); err == nil {
		t.Fatalf("expected invalid supplierId to fail ApproveProposal")
	}
	if _, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         "PRP-HSN-1",
		SupplierID:         "SUP-HSN",
		CreateDraftInvoice: true,
		InvoiceNumber:      "INV-HSN-01",
		InvoiceDate:        "2026-12-01",
		InvoiceLines: []models.ApproveGmailInvoiceLineInput{
			{ItemID: "ITM-MISSING", PartNumber: "PRT-MISSING", Quantity: 5, UnitPrice: 110.0},
		},
	}); err == nil {
		t.Fatalf("expected invalid itemId to fail ApproveProposal")
	}

	approved, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         "PRP-HSN-1",
		SupplierID:         "SUP-HSN",
		CreateDraftInvoice: true,
		InvoiceNumber:      "INV-HSN-01",
		InvoiceDate:        "2026-12-01",
		Currency:           "EUR",
		InvoiceValue:       550.0,
		InvoiceLines: []models.ApproveGmailInvoiceLineInput{
			{ItemID: "ITM-HSN-1", PartNumber: "PRT-OPT-1", Description: "Optical Lens", Unit: "NOS", Quantity: 5, UnitPrice: 110.0},
		},
	})
	if err != nil {
		t.Fatalf("ApproveProposal failed: %v", err)
	}

	var storedDuty, storedSWS, storedIGST, masterPrice, linePrice float64
	var masterHSN string
	if err := env.db.QueryRow(`
		SELECT ili.duty_percent, ili.sws_percent, ili.igst_percent, ili.unit_price, i.hsn_code, i.unit_price
		FROM invoice_line_items ili
		JOIN items i ON i.id = ili.item_id
		WHERE ili.invoice_id = ? AND ili.deleted_at IS NULL`, approved.ApprovedInvoiceID,
	).Scan(&storedDuty, &storedSWS, &storedIGST, &linePrice, &masterHSN, &masterPrice); err != nil {
		t.Fatalf("query invoice line item + item master: %v", err)
	}
	if masterHSN != "90021100" || storedDuty != 10.0 || storedSWS != 10.0 || storedIGST != 18.0 || masterPrice != 100.0 || linePrice != 110.0 {
		t.Fatalf("expected strictly item_master HSN/rates (90021100, 10/10/18, masterPrice=100), got hsn=%s bcd=%v sws=%v igst=%v master=%v line=%v",
			masterHSN, storedDuty, storedSWS, storedIGST, masterPrice, linePrice)
	}
	if len(approved.Extracted.Lines) != 1 || approved.Extracted.Lines[0].HSNCode != "90021100" || approved.Extracted.Lines[0].DutyPercent != 10.0 || !approved.Extracted.Lines[0].PriceDiverged {
		t.Fatalf("expected approved detail extracted line refreshed from item_master with PriceDiverged=true, got %+v", approved.Extracted.Lines)
	}
}

func TestApproveProposal_UpdateShipmentDiffAndContainers(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-UPD", "Rotterdam Valves BV")
	seedTestItem(t, env.db, "ITM-UPD-1", "PRT-UPD-1", "Check Valve", "NOS", "84813000", 75.0, "7.5", "10", "18")

	// Existing shipment with an existing IN_WAREHOUSE container that must NOT be clobbered.
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
			bl_awb_number, vessel_name, container_number, eta, revised_eta, status, is_frozen
		) VALUES (
			'SHP-UPD-1', 'SUP-UPD', 'INV-UPD-100', '2026-11-20', 'Valves',
			1500.0, 'EUR', 'FOB', 'SEA', 'FCL',
			'MAEU-UPD-1', 'MV ORIGINAL', 'CONT-ORIG-1', '2026-12-05', '2026-12-05', 'in-warehouse', 0
		)`); err != nil {
		t.Fatalf("insert SHP-UPD-1: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipment_containers (
			id, shipment_id, container_number, container_size_type,
			route_type, warehouse_name, gate_in_date, delivery_status
		) VALUES (
			'CONT-WH-1', 'SHP-UPD-1', 'CONT-ORIG-1', '40HC',
			'WAREHOUSE', 'Chennai CFS', '2026-11-28', 'IN_WAREHOUSE'
		)`); err != nil {
		t.Fatalf("insert CONT-WH-1: %v", err)
	}

	seedTestStagedEmail(t, env.db, "EML-UPD-1", "gm-upd-1", "Revised ETA & Container MAEU-UPD-1", "Update", "PENDING_PREP", "ATT-UPD-1", "notice.pdf")
	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "MIXED",
				SupplierName:  "Rotterdam Valves BV",
				InvoiceNumber: "INV-UPD-100",
				InvoiceDate:   "2026-11-20",
				Currency:      "EUR",
				TotalValue:    1500.0,
				BLAWBNumber:   "MAEU-UPD-1",
				VesselName:    "MV UPDATED VESSEL",
				RevisedETA:    "2026-12-12",
				ForwarderName: "DSV Air & Sea",
				Containers: []models.AIExtractedContainer{
					{ContainerNumber: "CONT-ORIG-1", ContainerSizeType: "20GP"}, // existing in warehouse; must preserve 40HC + IN_WAREHOUSE
					{ContainerNumber: "CONT-NEW-2", ContainerSizeType: "40HC"},  // new container to upsert
				},
				Lines: []models.AIExtractedLogisticsLine{
					{PartNumber: "PRT-UPD-1", Description: "Check Valve", Unit: "NOS", Quantity: 20, UnitPrice: 75.0},
				},
				ModelUsed: "openrouter/free",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	staged, err := env.svc.SubmitPreparedEmail("EML-UPD-1", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-UPD-1", ExtractedText: "MAEU-UPD-1 CONT-NEW-2", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail failed: %v", err)
	}

	// User selects ONLY revisedEta and forwarderName (deselects vesselName -> MV ORIGINAL must stay untouched!).
	approved, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         staged.Summary.ID,
		SupplierID:         "SUP-UPD",
		SelectedDiffFields: []string{"revisedEta", "forwarderName"},
		CreateDraftInvoice: true,
		InvoiceNumber:      "INV-UPD-100",
		InvoiceDate:        "2026-11-20",
		Currency:           "EUR",
		InvoiceValue:       1500.0,
		VesselName:         "MV UPDATED VESSEL",
		RevisedETA:         "2026-12-12",
		ForwarderName:      "DSV Air & Sea",
		Containers: []models.GmailExtractedContainer{
			{ContainerNumber: "CONT-ORIG-1", ContainerSizeType: "20GP"},
			{ContainerNumber: "CONT-NEW-2", ContainerSizeType: "40HC"},
		},
		InvoiceLines: []models.ApproveGmailInvoiceLineInput{
			{ItemID: "ITM-UPD-1", PartNumber: "PRT-UPD-1", Description: "Check Valve", Unit: "NOS", Quantity: 20, UnitPrice: 75.0, ContainerNumber: "CONT-NEW-2"},
		},
	})
	if err != nil {
		t.Fatalf("ApproveProposal UPDATE_SHIPMENT failed: %v", err)
	}
	if approved.ApprovedShipmentID != "SHP-UPD-1" || approved.ApprovedInvoiceID == "" {
		t.Fatalf("expected SHP-UPD-1 and new Draft invoice ID, got shp=%q inv=%q", approved.ApprovedShipmentID, approved.ApprovedInvoiceID)
	}

	var vessel, revETA, fwd, contSummary string
	if err := env.db.QueryRow(`
		SELECT COALESCE(vessel_name,''), COALESCE(revised_eta,''), COALESCE(forwarder_name,''), COALESCE(container_number,'')
		FROM shipments WHERE id = 'SHP-UPD-1'`,
	).Scan(&vessel, &revETA, &fwd, &contSummary); err != nil {
		t.Fatalf("query SHP-UPD-1: %v", err)
	}
	if vessel != "MV ORIGINAL" {
		t.Fatalf("expected unselected vesselName to stay 'MV ORIGINAL', got %q", vessel)
	}
	if revETA != "2026-12-12" || fwd != "DSV Air & Sea" {
		t.Fatalf("expected selected revisedEta='2026-12-12' and forwarderName='DSV Air & Sea', got revETA=%q fwd=%q", revETA, fwd)
	}
	if !strings.Contains(contSummary, "CONT-ORIG-1") || !strings.Contains(contSummary, "CONT-NEW-2") {
		t.Fatalf("expected container summary to contain both containers, got %q", contSummary)
	}

	// Verify existing container CONT-WH-1 warehouse/delivery state was NOT wiped.
	var routeType, whName, gateIn, delStatus, sizeType string
	if err := env.db.QueryRow(`
		SELECT route_type, COALESCE(warehouse_name,''), COALESCE(gate_in_date,''), delivery_status, container_size_type
		FROM shipment_containers WHERE id = 'CONT-WH-1' AND deleted_at IS NULL`,
	).Scan(&routeType, &whName, &gateIn, &delStatus, &sizeType); err != nil {
		t.Fatalf("query CONT-WH-1: %v", err)
	}
	if routeType != "WAREHOUSE" || whName != "Chennai CFS" || gateIn != "2026-11-28" || delStatus != "IN_WAREHOUSE" || sizeType != "40HC" {
		t.Fatalf("existing container warehouse state was clobbered: route=%s wh=%s gateIn=%s status=%s size=%s",
			routeType, whName, gateIn, delStatus, sizeType)
	}

	// Verify Draft invoice created on SHP-UPD-1 and second proposal cannot duplicate it.
	var invCount int
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM invoices WHERE shipment_id = 'SHP-UPD-1' AND deleted_at IS NULL`).Scan(&invCount)
	if invCount != 1 {
		t.Fatalf("expected exactly 1 invoice on SHP-UPD-1, got %d", invCount)
	}

	seedTestStagedEmail(t, env.db, "EML-UPD-2", "gm-upd-2", "Second update MAEU-UPD-1", "Second update", "PENDING_PREP", "ATT-UPD-2", "notice2.pdf")
	staged2, err := env.svc.SubmitPreparedEmail("EML-UPD-2", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-UPD-2", ExtractedText: "MAEU-UPD-1", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail EML-UPD-2 failed: %v", err)
	}
	approved2, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         staged2.Summary.ID,
		SupplierID:         "SUP-UPD",
		SelectedDiffFields: []string{"revisedEta"},
		CreateDraftInvoice: true,
		RevisedETA:         "2026-12-15",
		InvoiceLines: []models.ApproveGmailInvoiceLineInput{
			{ItemID: "ITM-UPD-1", PartNumber: "PRT-UPD-1", Description: "Check Valve", Unit: "NOS", Quantity: 20, UnitPrice: 75.0},
		},
	})
	if err != nil {
		t.Fatalf("second ApproveProposal UPDATE_SHIPMENT failed: %v", err)
	}
	if approved2.ApprovedInvoiceID != "" {
		t.Fatalf("expected no duplicate invoice created when active invoice already exists, got %q", approved2.ApprovedInvoiceID)
	}
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM invoices WHERE shipment_id = 'SHP-UPD-1' AND deleted_at IS NULL`).Scan(&invCount)
	if invCount != 1 {
		t.Fatalf("expected still 1 invoice on SHP-UPD-1, got %d", invCount)
	}
}

func TestApproveProposal_RejectsFrozenShipment(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-FRZ", "Frozen Partner GmbH")

	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, bl_awb_number, vessel_name, status, is_frozen
		) VALUES (
			'SHP-FRZ-1', 'SUP-FRZ', 'INV-FRZ-1', '2026-10-01', 'Machinery',
			5000.0, 'USD', 'CIF', 'BL-FRZ-1', 'MV FROZEN', 'delivered', 1
		)`); err != nil {
		t.Fatalf("insert SHP-FRZ-1: %v", err)
	}

	seedTestStagedEmail(t, env.db, "EML-FRZ-1", "gm-frz-1", "Update BL-FRZ-1", "Late update", "PENDING_PREP", "ATT-FRZ-1", "late.pdf")
	seedStagedAttachmentPayload(t, env.db, "ATT-FRZ-1", env.dbKey, []byte("keep-payload"))

	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory: "BL_DETAILS",
				BLAWBNumber: "BL-FRZ-1",
				VesselName:  "MV SHOULD NOT APPLY",
				ModelUsed:   "openrouter/free",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	staged, err := env.svc.SubmitPreparedEmail("EML-FRZ-1", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-FRZ-1", ExtractedText: "BL-FRZ-1", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail failed: %v", err)
	}

	if _, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         staged.Summary.ID,
		SupplierID:         "SUP-FRZ",
		SelectedDiffFields: []string{"vesselName"},
		VesselName:         "MV SHOULD NOT APPLY",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen shipment error, got %v", err)
	}

	// Verify DB unchanged: vessel_name, approval_status, and encrypted_payload untouched.
	var vessel, approvalStatus string
	var payloadLen int
	_ = env.db.QueryRow(`SELECT vessel_name FROM shipments WHERE id = 'SHP-FRZ-1'`).Scan(&vessel)
	_ = env.db.QueryRow(`SELECT approval_status FROM gmail_agent_proposals WHERE id = ?`, staged.Summary.ID).Scan(&approvalStatus)
	_ = env.db.QueryRow(`SELECT COALESCE(LENGTH(encrypted_payload), 0) FROM gmail_agent_attachments WHERE id = 'ATT-FRZ-1'`).Scan(&payloadLen)
	if vessel != "MV FROZEN" || approvalStatus != "PENDING_REVIEW" || payloadLen == 0 {
		t.Fatalf("expected frozen shipment DB unchanged, got vessel=%q status=%q payloadLen=%d", vessel, approvalStatus, payloadLen)
	}

	// Reconciled / FINAL_COPY BOE shipment must also be rejected and leave DB unchanged.
	if _, err := env.db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid, boe_stage)
		VALUES ('BOE-LOCK-1', 'BE-LOCK-1', '2026-10-05', 'INMAA4', 400000, 75000, 75000, 'FINAL_COPY')`); err != nil {
		t.Fatalf("insert BOE-LOCK-1: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, bl_awb_number, vessel_name, boe_id, status, is_frozen
		) VALUES (
			'SHP-BOE-LOCK', 'SUP-FRZ', 'INV-BOE-LOCK', '2026-10-02', 'Machinery',
			5000.0, 'USD', 'CIF', 'BL-BOE-LOCK', 'MV BOE LOCKED', 'BOE-LOCK-1', 'ready-dly', 0
		)`); err != nil {
		t.Fatalf("insert SHP-BOE-LOCK: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-LOCK-1', 'SHP-BOE-LOCK', 'BOE-LOCK-1', 'Frozen Partner GmbH', 'INV-BOE-LOCK', 'Reconciled', '{}', '[]', '{}')`); err != nil {
		t.Fatalf("insert BOEC-LOCK-1: %v", err)
	}
	seedTestStagedEmail(t, env.db, "EML-BOE-LOCK", "gm-boe-lock", "Update BL-BOE-LOCK", "Late update", "PENDING_PREP", "ATT-BOE-LOCK", "boe.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory: "BL_DETAILS",
			BLAWBNumber: "BL-BOE-LOCK",
			VesselName:  "MV SHOULD NOT APPLY",
			ModelUsed:   "openrouter/free",
		}, nil
	}
	stagedBoe, err := env.svc.SubmitPreparedEmail("EML-BOE-LOCK", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-BOE-LOCK", ExtractedText: "BL-BOE-LOCK", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail EML-BOE-LOCK failed: %v", err)
	}
	if _, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         stagedBoe.Summary.ID,
		SupplierID:         "SUP-FRZ",
		SelectedDiffFields: []string{"vesselName"},
		VesselName:         "MV SHOULD NOT APPLY",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "boe") {
		t.Fatalf("expected reconciled/final BOE shipment error, got %v", err)
	}
	_ = env.db.QueryRow(`SELECT vessel_name FROM shipments WHERE id = 'SHP-BOE-LOCK'`).Scan(&vessel)
	if vessel != "MV BOE LOCKED" {
		t.Fatalf("expected BOE-locked shipment vessel unchanged, got %q", vessel)
	}
}

func TestApproveProposal_RejectsMissingInvoiceDateOrNumberOnCreate(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-INC", "Incomplete PreAlert Ltd")

	seedTestStagedEmail(t, env.db, "EML-INC-1", "gm-inc-1", "Upcoming Shipment", "Pre-alert without invoice number/date", "PENDING_PREP", "ATT-INC-1", "pre.pdf")
	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "PRE_ALERT",
				SupplierName:  "Incomplete PreAlert Ltd",
				BLAWBNumber:   "BL-INC-001",
				VesselName:    "MV EARLY",
				ETD:           "2026-12-10",
				ETA:           "2026-12-25",
				InvoiceNumber: "",
				InvoiceDate:   "",
				ModelUsed:     "openrouter/free",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	staged, err := env.svc.SubmitPreparedEmail("EML-INC-1", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-INC-1", ExtractedText: "BL-INC-001", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail failed: %v", err)
	}

	// 1. Missing InvoiceNumber
	if _, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:    staged.Summary.ID,
		SupplierID:    "SUP-INC",
		InvoiceNumber: "",
		InvoiceDate:   "2026-12-10",
		BLAWBNumber:   "BL-INC-001",
	}); err == nil {
		t.Fatalf("expected error when InvoiceNumber is missing on CREATE_SHIPMENT")
	}

	// 2. Missing or invalid InvoiceDate
	if _, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:    staged.Summary.ID,
		SupplierID:    "SUP-INC",
		InvoiceNumber: "INV-INC-001",
		InvoiceDate:   "",
		BLAWBNumber:   "BL-INC-001",
	}); err == nil {
		t.Fatalf("expected error when InvoiceDate is missing on CREATE_SHIPMENT")
	}
	if _, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:    staged.Summary.ID,
		SupplierID:    "SUP-INC",
		InvoiceNumber: "INV-INC-001",
		InvoiceDate:   "not-a-date",
		BLAWBNumber:   "BL-INC-001",
	}); err == nil {
		t.Fatalf("expected error when InvoiceDate is invalid on CREATE_SHIPMENT")
	}

	// Verify zero shipments created and proposal still PENDING_REVIEW.
	var shipCount int
	var propStatus string
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM shipments WHERE deleted_at IS NULL`).Scan(&shipCount)
	_ = env.db.QueryRow(`SELECT approval_status FROM gmail_agent_proposals WHERE id = ?`, staged.Summary.ID).Scan(&propStatus)
	if shipCount != 0 || propStatus != "PENDING_REVIEW" {
		t.Fatalf("expected 0 shipments and PENDING_REVIEW after validation failures, got ships=%d status=%q", shipCount, propStatus)
	}

	// 3. Once user supplies InvoiceNumber + valid InvoiceDate, creation succeeds.
	approved, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:    staged.Summary.ID,
		SupplierID:    "SUP-INC",
		InvoiceNumber: "INV-INC-001",
		InvoiceDate:   "10/12/2026",
		BLAWBNumber:   "BL-INC-001",
		VesselName:    "MV EARLY",
		ETD:           "2026-12-10",
		ETA:           "2026-12-25",
	})
	if err != nil {
		t.Fatalf("expected CREATE_SHIPMENT to succeed once InvoiceNumber & InvoiceDate supplied, got %v", err)
	}
	if approved.Summary.ApprovalStatus != "APPROVED" || approved.ApprovedShipmentID == "" {
		t.Fatalf("expected APPROVED, got %+v", approved.Summary)
	}
}

func TestRejectAndIgnoreProposals(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestStagedEmail(t, env.db, "EML-REJ-1", "gm-rej-1", "Bad Proposal", "Body", "PROCESSED", "ATT-REJ-1", "bad.pdf")
	seedStagedAttachmentPayload(t, env.db, "ATT-REJ-1", env.dbKey, []byte("rej-bytes"))
	seedTestStagedEmail(t, env.db, "EML-IGN-1", "gm-ign-1", "Newsletter", "Promo", "PROCESSED", "ATT-IGN-1", "promo.pdf")
	seedStagedAttachmentPayload(t, env.db, "ATT-IGN-1", env.dbKey, []byte("ign-bytes"))

	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := env.db.Exec(`
		INSERT INTO gmail_agent_proposals (id, email_id, proposal_action, doc_category, extracted_json, approval_status, created_at, updated_at)
		VALUES
		('PRP-REJ-1', 'EML-REJ-1', 'CREATE_SHIPMENT', 'PRE_ALERT', '{}', 'PENDING_REVIEW', ?, ?),
		('PRP-IGN-1', 'EML-IGN-1', 'NO_ACTION', 'UNRELATED', '{}', 'PENDING_REVIEW', ?, ?)`,
		now, now, now, now,
	); err != nil {
		t.Fatalf("seed proposals: %v", err)
	}

	rej, err := env.svc.RejectProposal("PRP-REJ-1", "Duplicate forward")
	if err != nil {
		t.Fatalf("RejectProposal failed: %v", err)
	}
	if rej.Summary.ApprovalStatus != "REJECTED" || rej.RejectionReason != "Duplicate forward" || rej.ReviewedBy == "" {
		t.Fatalf("unexpected rejected detail: status=%s reason=%q by=%q", rej.Summary.ApprovalStatus, rej.RejectionReason, rej.ReviewedBy)
	}

	ign, err := env.svc.IgnoreProposal("PRP-IGN-1")
	if err != nil {
		t.Fatalf("IgnoreProposal failed: %v", err)
	}
	if ign.Summary.ApprovalStatus != "IGNORED" || ign.ProcessingStatus != "IGNORED" {
		t.Fatalf("unexpected ignored detail: approval=%s proc=%s", ign.Summary.ApprovalStatus, ign.ProcessingStatus)
	}

	// Both encrypted payloads must be cleared.
	var nonEmptyPayloads int
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM gmail_agent_attachments WHERE encrypted_payload IS NOT NULL AND LENGTH(encrypted_payload) > 0`).Scan(&nonEmptyPayloads)
	if nonEmptyPayloads != 0 {
		t.Fatalf("expected all terminal proposal payloads cleared, got %d", nonEmptyPayloads)
	}

	counts, err := env.svc.GetPendingCount()
	if err != nil {
		t.Fatalf("GetPendingCount failed: %v", err)
	}
	if counts.RejectedCount != 1 || counts.IgnoredCount != 1 || counts.NeedsActionTotal != 0 {
		t.Fatalf("unexpected counts: %+v", counts)
	}

	rejIgnList, err := env.svc.ListProposals("REJECTED_IGNORED")
	if err != nil || len(rejIgnList) != 2 {
		t.Fatalf("expected 2 items in REJECTED_IGNORED filter, got %d err=%v", len(rejIgnList), err)
	}
}

func TestAIExtractionNormalizesModeTypeStatusContainerAndApprovesCleanly(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-NORM", "Seoul Electronics Corp")
	seedTestItem(t, env.db, "ITM-NORM", "PRT-NORM-1", "Display Driver", "PCS", "85423900", 50.0, "7.5", "10", "18")

	seedTestStagedEmail(t, env.db, "EML-NORM-1", "gm-norm-1", "Air Shipment INV-NORM-1", "Pre-alert", "PENDING_PREP", "ATT-NORM-1", "invoice.pdf")
	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "MIXED",
				SupplierName:  "Seoul Electronics Corp",
				GoodsCategory: "Electronics",
				Incoterm:      "CIF",
				ShipmentMode:  "AIR",
				ShipmentType:  "AIR",
				Status:        "In Transit",
				InvoiceNumber: "INV-NORM-1",
				InvoiceDate:   "2026-12-03",
				Currency:      "USD",
				TotalValue:    500.0,
				BLAWBNumber:   "176-55443322",
				Containers: []models.AIExtractedContainer{
					{ContainerNumber: "CONT-HC-1", ContainerSizeType: "40HC"},
					{ContainerNumber: "CONT-GP-2", ContainerSizeType: "20GP"},
				},
				Lines: []models.AIExtractedLogisticsLine{
					{PartNumber: "PRT-NORM-1", Description: "Display Driver", Unit: "PCS", Quantity: 10, UnitPrice: 50.0},
				},
				ModelUsed: "openrouter/free",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	staged, err := env.svc.SubmitPreparedEmail("EML-NORM-1", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-NORM-1", ExtractedText: "INV-NORM-1 176-55443322", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail failed: %v", err)
	}

	if staged.Extracted.Status != "in-transit" {
		t.Fatalf("expected normalized status 'in-transit', got %q", staged.Extracted.Status)
	}
	if staged.Extracted.ShipmentMode != "Air" {
		t.Fatalf("expected normalized shipmentMode 'Air', got %q", staged.Extracted.ShipmentMode)
	}
	if staged.Extracted.ShipmentType != "Air Cargo" {
		t.Fatalf("expected normalized shipmentType 'Air Cargo', got %q", staged.Extracted.ShipmentType)
	}
	if len(staged.Extracted.Containers) != 2 ||
		staged.Extracted.Containers[0].ContainerSizeType != "40FT_HC" ||
		staged.Extracted.Containers[1].ContainerSizeType != "20FT" {
		t.Fatalf("expected normalized container sizes 40FT_HC and 20FT, got %+v", staged.Extracted.Containers)
	}

	approved, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         staged.Summary.ID,
		SupplierID:         "SUP-NORM",
		CreateDraftInvoice: true,
		GoodsCategory:      staged.Extracted.GoodsCategory,
		Incoterm:           staged.Extracted.Incoterm,
		ShipmentMode:       staged.Extracted.ShipmentMode,
		ShipmentType:       staged.Extracted.ShipmentType,
		Status:             "In Transit", // also verify ApproveProposal accepts un-normalized human-readable status
		InvoiceNumber:      staged.Extracted.InvoiceNumber,
		InvoiceDate:        staged.Extracted.InvoiceDate,
		Currency:           staged.Extracted.Currency,
		InvoiceValue:       staged.Extracted.TotalValue,
		BLAWBNumber:        staged.Extracted.BLAWBNumber,
		Containers:         staged.Extracted.Containers,
		InvoiceLines: []models.ApproveGmailInvoiceLineInput{
			{ItemID: "ITM-NORM", PartNumber: "PRT-NORM-1", Description: "Display Driver", Unit: "PCS", Quantity: 10, UnitPrice: 50.0, ContainerNumber: "CONT-HC-1"},
		},
	})
	if err != nil {
		t.Fatalf("ApproveProposal failed: %v", err)
	}
	if approved.Summary.ApprovalStatus != "APPROVED" || approved.ApprovedShipmentID == "" {
		t.Fatalf("expected APPROVED with shipment ID, got %+v", approved.Summary)
	}

	var mode, shipType, status string
	if err := env.db.QueryRow(`SELECT shipment_mode, shipment_type, status FROM shipments WHERE id = ?`, approved.ApprovedShipmentID).Scan(&mode, &shipType, &status); err != nil {
		t.Fatalf("query created shipment: %v", err)
	}
	if mode != "Air" || shipType != "Air Cargo" || status != "in-transit" {
		t.Fatalf("expected mode='Air' type='Air Cargo' status='in-transit', got mode=%q type=%q status=%q", mode, shipType, status)
	}
}

func TestSubmitPreparedEmail_ConcurrentProcessPendingAIEmails_NoCorruption(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-CONC", "Osaka Motors Ltd")
	seedTestStagedEmail(t, env.db, "EML-CONC-1", "gm-conc-1", "Pre-Alert INV-CONC-1", "Body", "PENDING_PREP", "ATT-CONC-1", "doc.pdf")

	started := make(chan struct{})
	release := make(chan struct{})
	var callCount int32

	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			n := atomic.AddInt32(&callCount, 1)
			if n == 1 {
				close(started)
				<-release
			}
			return models.AIExtractedLogisticsResult{
				DocCategory:   "COMMERCIAL_INVOICE",
				SupplierName:  "Osaka Motors Ltd",
				InvoiceNumber: "INV-CONC-1",
				InvoiceDate:   "2026-12-03",
				Currency:      "USD",
				TotalValue:    1000.0,
				ModelUsed:     "openrouter/free",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	type submitRes struct {
		detail models.GmailProposalDetail
		err    error
	}
	subCh := make(chan submitRes, 1)
	go func() {
		d, err := env.svc.SubmitPreparedEmail("EML-CONC-1", []models.GmailPreparedAttachmentInput{
			{AttachmentID: "ATT-CONC-1", ExtractedText: "INV-CONC-1", PrepStatus: "READY"},
		}, nil)
		subCh <- submitRes{detail: d, err: err}
	}()

	// Wait until SubmitPreparedEmail has already set PENDING_AI and entered AI extraction.
	<-started

	// Run ProcessPendingAIEmails concurrently while SubmitPreparedEmail is in flight.
	if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
		t.Fatalf("concurrent ProcessPendingAIEmails returned unexpected error: %v", err)
	}

	close(release)
	res := <-subCh
	if res.err != nil {
		t.Fatalf("SubmitPreparedEmail failed: %v", res.err)
	}

	// Run ProcessPendingAIEmails once more after completion to ensure idempotency.
	if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
		t.Fatalf("post-completion ProcessPendingAIEmails failed: %v", err)
	}

	if got := atomic.LoadInt32(&callCount); got != 1 {
		t.Fatalf("expected exactly 1 AI extraction call (no duplicate extraction), got %d", got)
	}

	var procStatus string
	var propCount int
	if err := env.db.QueryRow(`SELECT processing_status FROM gmail_agent_emails WHERE id = 'EML-CONC-1'`).Scan(&procStatus); err != nil {
		t.Fatalf("query email status: %v", err)
	}
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM gmail_agent_proposals WHERE email_id = 'EML-CONC-1'`).Scan(&propCount); err != nil {
		t.Fatalf("count proposals: %v", err)
	}
	if procStatus != "PROCESSED" || propCount != 1 {
		t.Fatalf("expected PROCESSED and 1 proposal, got status=%q propCount=%d", procStatus, propCount)
	}
}

func TestProcessPendingAIEmails_KeepsPendingAIOnTransientGatewayAndTimeoutErrors(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-RET", "Hamburg Steel GmbH")
	seedTestStagedEmail(t, env.db, "EML-RET-1", "gm-ret-1", "Pre-Alert INV-RET-1", "Body", "PENDING_AI", "", "")

	transientErrs := []error{
		errors.New("openrouter API error (502): Bad Gateway"),
		errors.New("openrouter API error (503): Service Unavailable"),
		errors.New("openrouter API error (504): Gateway Timeout"),
		errors.New("openrouter API error (500): Internal Server Error"),
		context.DeadlineExceeded,
		errors.New("dial tcp 1.2.3.4:443: connect: connection refused"),
		errors.New("read tcp: unexpected EOF"),
	}

	var currentErr error
	var shouldSucceed bool
	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			if !shouldSucceed {
				return models.AIExtractedLogisticsResult{}, currentErr
			}
			return models.AIExtractedLogisticsResult{
				DocCategory:   "PRE_ALERT",
				SupplierName:  "Hamburg Steel GmbH",
				InvoiceNumber: "INV-RET-1",
				InvoiceDate:   "2026-12-03",
				ModelUsed:     "openrouter/free",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	for _, tErr := range transientErrs {
		currentErr = tErr
		if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
			t.Fatalf("expected transient error %v not to fail ProcessPendingAIEmails, got %v", tErr, err)
		}
		var procStatus string
		if err := env.db.QueryRow(`SELECT processing_status FROM gmail_agent_emails WHERE id = 'EML-RET-1'`).Scan(&procStatus); err != nil {
			t.Fatalf("query status after %v: %v", tErr, err)
		}
		if procStatus != "PENDING_AI" {
			t.Fatalf("expected PENDING_AI after transient error %v, got %q", tErr, procStatus)
		}
	}

	// Once AI recovers, the next retry processes EML-RET-1 into a proposal.
	shouldSucceed = true
	if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
		t.Fatalf("expected recovery ProcessPendingAIEmails to succeed, got %v", err)
	}
	var finalStatus string
	if err := env.db.QueryRow(`SELECT processing_status FROM gmail_agent_emails WHERE id = 'EML-RET-1'`).Scan(&finalStatus); err != nil {
		t.Fatalf("query final status: %v", err)
	}
	if finalStatus != "PROCESSED" {
		t.Fatalf("expected PROCESSED after recovery, got %q", finalStatus)
	}
}

func TestResolveSupplierMaster_CorporatePunctuationAndNBSPVariants(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-INZI", "INZI Controls Co Ltd")
	seedTestSupplier(t, env.db, "SUP-INZI-ELEC", "INZI Electronics Co Ltd")

	variants := []string{
		"INZI Controls Co., Ltd.",
		"INZI Controls Co.,\u00a0Ltd.",
		"INZI Controls Co,. Ltd.",
		"INZI Controls Co.,Ltd.",
		"M/s. INZI Controls Co., Ltd.",
		"INZI Controls Co., Ltd. (Korea)",
		"INZI Controls Ltd.",
	}

	for i, name := range variants {
		emailID := fmt.Sprintf("EML-SUP-VAR-%d", i)
		msgID := fmt.Sprintf("gm-sup-var-%d", i)
		invNo := fmt.Sprintf("INV-VAR-%d", i)
		seedTestStagedEmail(t, env.db, emailID, msgID, "Pre-Alert "+invNo, "Body", "PENDING_AI", "", "")
		extractedSupplier := name
		env.svc.SetAIExtractor(&mockAIExtractor{
			handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
				return models.AIExtractedLogisticsResult{
					DocCategory:   "PRE_ALERT",
					SupplierName:  extractedSupplier,
					InvoiceNumber: invNo,
					InvoiceDate:   "2026-12-03",
					Currency:      "USD",
					ModelUsed:     "openrouter/free",
				}, nil
			},
		})
		if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
			t.Fatalf("variant %q ProcessPendingAIEmails: %v", name, err)
		}
		var propID string
		if err := env.db.QueryRow(`SELECT id FROM gmail_agent_proposals WHERE email_id = ?`, emailID).Scan(&propID); err != nil {
			t.Fatalf("query proposal %q: %v", name, err)
		}
		detail, err := env.svc.GetProposalDetail(propID)
		if err != nil {
			t.Fatalf("GetProposalDetail(%q): %v", name, err)
		}
		if detail.Summary.ResolvedSupplierID != "SUP-INZI" || detail.MissingMasters.MissingSupplier {
			t.Fatalf("variant %q failed to match SUP-INZI: resolved=%q missing=%+v", name, detail.Summary.ResolvedSupplierID, detail.MissingMasters)
		}
	}
}

func TestRecheckMastersWithSupplier_ResolvesManualSelection(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-INZI", "INZI Controls Co Ltd")
	seedTestItem(t, env.db, "ITM-INZI-1", "INZI-PART-01", "Control Valve", "PCS", "85365090", 12.5, "7.5", "10", "18")
	seedTestStagedEmail(t, env.db, "EML-INZI-1", "gm-inzi-1", "Pre-Alert INV-INZI-1", "Body", "PENDING_AI", "", "")

	env.svc.SetAIExtractor(&mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "COMMERCIAL_INVOICE",
				SupplierName:  "INZI Alias Trading Intl",
				InvoiceNumber: "INV-INZI-1",
				InvoiceDate:   "2026-12-03",
				Currency:      "USD",
				Lines: []models.AIExtractedLogisticsLine{
					{PartNumber: "INZI-PART-01", Description: "Control Valve", Unit: "PCS", Quantity: 10, UnitPrice: 12.5},
				},
				ModelUsed: "openrouter/free",
			}, nil
		},
	})

	if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
		t.Fatalf("ProcessPendingAIEmails: %v", err)
	}

	var propID string
	if err := env.db.QueryRow(`SELECT id FROM gmail_agent_proposals WHERE email_id = 'EML-INZI-1'`).Scan(&propID); err != nil {
		t.Fatalf("query proposal: %v", err)
	}

	detail, err := env.svc.GetProposalDetail(propID)
	if err != nil {
		t.Fatalf("GetProposalDetail: %v", err)
	}
	if !detail.MissingMasters.MissingSupplier || detail.Summary.ApprovalStatus != "NEEDS_MASTER_DATA" {
		t.Fatalf("expected MissingSupplier & NEEDS_MASTER_DATA initially, got %+v / %s", detail.MissingMasters, detail.Summary.ApprovalStatus)
	}

	rechecked, err := env.svc.RecheckMastersWithSupplier(propID, "SUP-INZI")
	if err != nil {
		t.Fatalf("RecheckMastersWithSupplier: %v", err)
	}
	if rechecked.MissingMasters.HasMissing || rechecked.MissingMasters.MissingSupplier {
		t.Fatalf("expected MissingMasters cleared after manual supplier link, got %+v", rechecked.MissingMasters)
	}
	if rechecked.Summary.ResolvedSupplierID != "SUP-INZI" || rechecked.Summary.ApprovalStatus != "PENDING_REVIEW" {
		t.Fatalf("expected SUP-INZI & PENDING_REVIEW, got %s / %s", rechecked.Summary.ResolvedSupplierID, rechecked.Summary.ApprovalStatus)
	}
}

func TestReAnalyzeProposal_ReExtractsUpdatedValuesAndRequeuesBinaryAttachments(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-INZI", "INZI Controls Co Ltd")
	seedTestItem(t, env.db, "ITM-INZI-562", "56275361", "WTCA(Kappa 1.0 JD,2pin;25630-04650)", "PCS", "84818090", 18.178, "7.5", "10", "18")

	// Case 1: Text-only email re-runs AI synchronously and overwrites old Part No / 0 total.
	seedTestStagedEmail(t, env.db, "EML-REAN-1", "gm-rean-1", "Fwd: INV ICKK-CHEN261203", "Body", "PENDING_AI", "", "")
	pass := 0
	env.svc.SetAIExtractor(&mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			pass++
			if pass == 1 {
				return models.AIExtractedLogisticsResult{
					DocCategory:   "BL_DETAILS",
					SupplierName:  "INZI CONTROLS CO.,LTD.",
					InvoiceNumber: "ICKK-CHEN261203",
					InvoiceDate:   "2026-12-03",
					Currency:      "USD",
					TotalValue:    0,
					Lines: []models.AIExtractedLogisticsLine{
						{PartNumber: "25630-04650", Description: "WTCA", Unit: "NOS", Quantity: 0, UnitPrice: 0},
					},
					ModelUsed: "openrouter/free",
				}, nil
			}
			return models.AIExtractedLogisticsResult{
				DocCategory:   "MIXED",
				SupplierName:  "INZI CONTROLS CO.,LTD.",
				InvoiceNumber: "ICKK-CHEN261203",
				InvoiceDate:   "2026-12-03",
				Currency:      "USD",
				TotalValue:    47117.38,
				Lines: []models.AIExtractedLogisticsLine{
					{PartNumber: "56275361", Description: "WTCA(Kappa 1.0 JD,2pin;25630-04650)", Unit: "PCS", Quantity: 2592, UnitPrice: 18.178},
				},
				ModelUsed: "openrouter/free",
			}, nil
		},
	})
	if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
		t.Fatalf("ProcessPendingAIEmails: %v", err)
	}
	var propID string
	if err := env.db.QueryRow(`SELECT id FROM gmail_agent_proposals WHERE email_id = 'EML-REAN-1'`).Scan(&propID); err != nil {
		t.Fatalf("query proposal: %v", err)
	}

	reanalyzed, err := env.svc.ReAnalyzeProposal(propID)
	if err != nil {
		t.Fatalf("ReAnalyzeProposal: %v", err)
	}
	if reanalyzed.Summary.ID != propID {
		t.Fatalf("expected same proposal ID %s, got %s", propID, reanalyzed.Summary.ID)
	}
	if reanalyzed.Extracted.TotalValue != 47117.38 || len(reanalyzed.Extracted.Lines) != 1 || reanalyzed.Extracted.Lines[0].PartNumber != "56275361" {
		t.Fatalf("expected refreshed Part 56275361 and total 47117.38, got %+v", reanalyzed.Extracted)
	}
	if reanalyzed.Summary.ApprovalStatus != "PENDING_REVIEW" || reanalyzed.MissingMasters.HasMissing {
		t.Fatalf("expected PENDING_REVIEW after re-analyze, got %s / %+v", reanalyzed.Summary.ApprovalStatus, reanalyzed.MissingMasters)
	}

	// Case 2: Email with encrypted binary PDF resets attachment to PENDING and email to PENDING_PREP.
	seedTestStagedEmail(t, env.db, "EML-REAN-2", "gm-rean-2", "Fwd: PDF Invoice", "Body", "PROCESSED", "ATT-PDF-1", "Commercial_Invoice.pdf")
	if _, err := env.db.Exec(`UPDATE gmail_agent_attachments SET encrypted_payload = X'010203', prep_status = 'READY' WHERE id = 'ATT-PDF-1'`); err != nil {
		t.Fatalf("seed encrypted payload: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO gmail_agent_proposals (
			id, email_id, proposal_action, doc_category, extracted_json, diff_json, missing_masters_json, approval_status, created_at, updated_at
		) VALUES ('PRP-REAN-2', 'EML-REAN-2', 'CREATE_SHIPMENT', 'BL_DETAILS', '{}', '{}', '{}', 'NEEDS_MASTER_DATA', '2026-12-03T00:00:00Z', '2026-12-03T00:00:00Z')`); err != nil {
		t.Fatalf("seed proposal 2: %v", err)
	}
	if _, err := env.svc.ReAnalyzeProposal("PRP-REAN-2"); err != nil {
		t.Fatalf("ReAnalyzeProposal(PRP-REAN-2): %v", err)
	}
	var emailSt, attSt string
	_ = env.db.QueryRow(`SELECT processing_status FROM gmail_agent_emails WHERE id = 'EML-REAN-2'`).Scan(&emailSt)
	_ = env.db.QueryRow(`SELECT prep_status FROM gmail_agent_attachments WHERE id = 'ATT-PDF-1'`).Scan(&attSt)
	if emailSt != "PENDING_PREP" || attSt != "PENDING" {
		t.Fatalf("expected PENDING_PREP & PENDING after re-queue, got email=%q att=%q", emailSt, attSt)
	}
}

func TestExtractAndStage_ResolvesAlternatePartNumberFromExcelTable(t *testing.T) {
	env := setupGmailEnv(t)
	if _, err := env.db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-ALT', 'INZI Controls Co Limited', 'Korea', 'inzi@example.com', 1)`); err != nil {
		t.Fatalf("seed supplier: %v", err)
	}
	// Item Master stores the 6-digit Customer Part No. (561327), while invoice primary column had 8-digit INZI PN (56132711).
	if _, err := env.db.Exec(`INSERT INTO items (id, part_number, item_description, unit, currency, unit_price, hsn_code, is_active) VALUES ('ITM-ALT', '561327', 'ACTUATOR ASSY(CCV; KAPPA EU7)', 'PCS', 'USD', 15.21, '85011010', 1)`); err != nil {
		t.Fatalf("seed item: %v", err)
	}

	seedTestStagedEmail(t, env.db, "EML-ALT-1", "gm-alt-1", "Invoice ICK-ALT", "Attached Excel", "PENDING_AI", "ATT-ALT-1", "invoice.xlsx")
	markdownAtt := `[Sheet: Invoice - COMMERCIAL INVOICE]
| No. | Part No. | Alt Part No. | Description | Unit | Qty | Unit Price (USD) | Amount (USD) |
|---|---|---|---|---|---|---|---|
| 1 | 56132711 | 561327 | ACTUATOR ASSY(CCV; KAPPA EU7) | PCS | 3240 | 15.21 | 49280.4 |`

	if _, err := env.db.Exec(`UPDATE gmail_agent_attachments SET extracted_text = ?, prep_status = 'READY' WHERE id = 'ATT-ALT-1'`, markdownAtt); err != nil {
		t.Fatalf("seed attachment text: %v", err)
	}

	env.svc.SetAIExtractor(&mockAIExtractor{
		handler: func(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "COMMERCIAL_INVOICE",
				SupplierName:  "INZI CONTROLS CO., LTD.",
				InvoiceNumber: "ICK-ALT",
				InvoiceDate:   "2026-09-15",
				Currency:      "USD",
				TotalValue:    49280.4,
				Lines: []models.AIExtractedLogisticsLine{
					{PartNumber: "56132711", Description: "ACTUATOR ASSY(CCV; KAPPA EU7)", Unit: "PCS", Quantity: 3240, UnitPrice: 15.21},
				},
				ModelUsed: "openrouter/free",
			}, nil
		},
	})

	if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
		t.Fatalf("ProcessPendingAIEmails: %v", err)
	}
	var propID string
	if err := env.db.QueryRow(`SELECT id FROM gmail_agent_proposals WHERE email_id = 'EML-ALT-1'`).Scan(&propID); err != nil {
		t.Fatalf("query proposal: %v", err)
	}
	detail, err := env.svc.GetProposalDetail(propID)
	if err != nil {
		t.Fatalf("GetProposalDetail: %v", err)
	}
	if detail.Summary.ApprovalStatus != "PENDING_REVIEW" || detail.MissingMasters.HasMissing {
		t.Fatalf("expected PENDING_REVIEW via Alt Part No resolution, got %s / %+v", detail.Summary.ApprovalStatus, detail.MissingMasters)
	}
	if len(detail.Extracted.Lines) != 1 || !detail.Extracted.Lines[0].Matched || detail.Extracted.Lines[0].PartNumber != "561327" {
		t.Fatalf("expected line matched via alternate part 561327, got %+v", detail.Extracted.Lines)
	}
}

func TestRecheckMastersWithOverrides_UpdatesEditedPartNumberAndResolvesMaster(t *testing.T) {
	env := setupGmailEnv(t)
	if _, err := env.db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-OVR', 'INZI Controls Co Limited', 'Korea', 'inzi@example.com', 1)`); err != nil {
		t.Fatalf("seed supplier: %v", err)
	}
	if _, err := env.db.Exec(`INSERT INTO items (id, part_number, item_description, unit, currency, unit_price, hsn_code, is_active) VALUES ('ITM-OVR-1', '56275361', 'WTCA(Kappa 1.0 JD)', 'PCS', 'USD', 18.178, '84818090', 1)`); err != nil {
		t.Fatalf("seed item: %v", err)
	}

	seedTestStagedEmail(t, env.db, "EML-OVR-1", "gm-ovr-1", "Invoice ICK-OVR", "Body", "PENDING_AI", "ATT-OVR-1", "inv.xlsx")
	env.svc.SetAIExtractor(&mockAIExtractor{
		handler: func(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "COMMERCIAL_INVOICE",
				SupplierName:  "INZI CONTROLS CO., LTD.",
				InvoiceNumber: "ICK-OVR",
				InvoiceDate:   "2026-09-15",
				Currency:      "USD",
				TotalValue:    1817.8,
				Lines: []models.AIExtractedLogisticsLine{
					{PartNumber: "WRONG-PN-99", Description: "WTCA", Unit: "PCS", Quantity: 100, UnitPrice: 18.178},
				},
				ModelUsed: "openrouter/free",
			}, nil
		},
	})

	if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
		t.Fatalf("ProcessPendingAIEmails: %v", err)
	}
	var propID string
	if err := env.db.QueryRow(`SELECT id FROM gmail_agent_proposals WHERE email_id = 'EML-OVR-1'`).Scan(&propID); err != nil {
		t.Fatalf("query proposal: %v", err)
	}

	initial, err := env.svc.GetProposalDetail(propID)
	if err != nil {
		t.Fatalf("GetProposalDetail: %v", err)
	}
	if initial.Summary.ApprovalStatus != "NEEDS_MASTER_DATA" || !initial.MissingMasters.HasMissing {
		t.Fatalf("expected NEEDS_MASTER_DATA initially, got %s / %+v", initial.Summary.ApprovalStatus, initial.MissingMasters)
	}

	updated, err := env.svc.RecheckMastersWithOverrides(propID, "SUP-OVR", []models.ApproveGmailInvoiceLineInput{
		{
			ItemID:     "",
			PartNumber: "56275361",
			Quantity:   100,
			UnitPrice:  18.178,
		},
	})
	if err != nil {
		t.Fatalf("RecheckMastersWithOverrides: %v", err)
	}
	if updated.Summary.ApprovalStatus != "PENDING_REVIEW" || updated.MissingMasters.HasMissing {
		t.Fatalf("expected PENDING_REVIEW after override, got %s / %+v", updated.Summary.ApprovalStatus, updated.MissingMasters)
	}
	if len(updated.Extracted.Lines) != 1 || !updated.Extracted.Lines[0].Matched || updated.Extracted.Lines[0].ItemID != "ITM-OVR-1" || updated.Extracted.Lines[0].PartNumber != "56275361" {
		t.Fatalf("expected line matched to ITM-OVR-1 / 56275361, got %+v", updated.Extracted.Lines)
	}
}

func TestReAnalyzeProposalWithInstruction_PersistsAndForwardsInstructionThroughPrep(t *testing.T) {
	env := setupGmailEnv(t)
	if _, err := env.db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-INS', 'INZI Controls Co Limited', 'Korea', 'inzi@example.com', 1)`); err != nil {
		t.Fatalf("seed supplier: %v", err)
	}
	seedTestStagedEmail(t, env.db, "EML-INS-1", "gm-ins-1", "Fwd: Excel Invoice", "Body", "PROCESSED", "ATT-INS-1", "invoice.xlsx")
	if _, err := env.db.Exec(`UPDATE gmail_agent_attachments SET encrypted_payload = X'010203', prep_status = 'READY' WHERE id = 'ATT-INS-1'`); err != nil {
		t.Fatalf("seed encrypted payload: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO gmail_agent_proposals (
			id, email_id, proposal_action, doc_category, extracted_json, diff_json, missing_masters_json, approval_status, created_at, updated_at
		) VALUES ('PRP-INS-1', 'EML-INS-1', 'CREATE_SHIPMENT', 'COMMERCIAL_INVOICE', '{}', '{}', '{}', 'NEEDS_MASTER_DATA', '2026-12-03T00:00:00Z', '2026-12-03T00:00:00Z')`); err != nil {
		t.Fatalf("seed proposal: %v", err)
	}

	var capturedInstruction string
	env.svc.SetAIExtractor(&mockAIExtractor{
		handler: func(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			capturedInstruction = in.CustomInstructions
			return models.AIExtractedLogisticsResult{
				DocCategory:   "COMMERCIAL_INVOICE",
				SupplierName:  "INZI Controls Co Limited",
				InvoiceNumber: "INV-INS-OK",
				InvoiceDate:   "2026-12-03",
				Currency:      "USD",
				TotalValue:    1500,
				ModelUsed:     "openrouter/free",
			}, nil
		},
	})

	if _, err := env.svc.ReAnalyzeProposalWithInstruction("PRP-INS-1", "Currency is USD not KRW; ignore packing list totals"); err != nil {
		t.Fatalf("ReAnalyzeProposalWithInstruction: %v", err)
	}

	detail, err := env.svc.SubmitPreparedEmail("EML-INS-1", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-INS-1", ExtractedText: "Invoice No: INV-INS-OK"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail: %v", err)
	}
	if capturedInstruction != "Currency is USD not KRW; ignore packing list totals" {
		t.Fatalf("expected persisted instruction forwarded to AI extractor, got %q", capturedInstruction)
	}
	if detail.Extracted.InvoiceNumber != "INV-INS-OK" || detail.Extracted.Currency != "USD" {
		t.Fatalf("unexpected extracted payload after instructed re-analyze: %+v", detail.Extracted)
	}
}

func TestApproveProposal_ResolvesItemByEditedPartNumberWhenItemIDEmpty(t *testing.T) {
	env := setupGmailEnv(t)
	if _, err := env.db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-AP-PN', 'Acme Logistics', 'Korea', 'acme@example.com', 1)`); err != nil {
		t.Fatalf("seed supplier: %v", err)
	}
	if _, err := env.db.Exec(`INSERT INTO items (id, part_number, item_description, unit, currency, unit_price, hsn_code, is_active) VALUES ('ITM-AP-PN', 'FIXED-PN-100', 'Valve Assembly', 'PCS', 'USD', 25.0, '84818090', 1)`); err != nil {
		t.Fatalf("seed item: %v", err)
	}
	seedTestStagedEmail(t, env.db, "EML-AP-PN", "gm-ap-pn", "Invoice", "Body", "PENDING_AI", "ATT-AP-PN", "inv.pdf")
	env.svc.SetAIExtractor(&mockAIExtractor{
		handler: func(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:   "COMMERCIAL_INVOICE",
				SupplierName:  "Acme Logistics",
				InvoiceNumber: "INV-AP-PN-1",
				InvoiceDate:   "2026-12-03",
				Currency:      "USD",
				TotalValue:    250,
				ShipmentMode:  "SEA",
				ShipmentType:  "LCL",
				Incoterm:      "CIF",
				ModelUsed:     "openrouter/free",
			}, nil
		},
	})
	if err := env.svc.ProcessPendingAIEmails(context.Background()); err != nil {
		t.Fatalf("ProcessPendingAIEmails: %v", err)
	}
	var propID string
	if err := env.db.QueryRow(`SELECT id FROM gmail_agent_proposals WHERE email_id = 'EML-AP-PN'`).Scan(&propID); err != nil {
		t.Fatalf("query proposal: %v", err)
	}

	switchSessionRole(t, env, "operator")
	approved, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:         propID,
		SupplierID:         "SUP-AP-PN",
		CreateDraftInvoice: true,
		GoodsCategory:      "Components",
		Incoterm:           "CIF",
		ShipmentMode:       "SEA",
		ShipmentType:       "LCL",
		InvoiceNumber:      "INV-AP-PN-1",
		InvoiceDate:        "2026-12-03",
		Currency:           "USD",
		InvoiceValue:       250,
		InvoiceLines: []models.ApproveGmailInvoiceLineInput{
			{
				ItemID:     "", // intentionally blank after operator edited PartNumber directly before approve
				PartNumber: "fixed-pn-100",
				Quantity:   10,
				UnitPrice:  25,
			},
		},
	})
	if err != nil {
		t.Fatalf("ApproveProposal with empty ItemID + valid PartNumber failed: %v", err)
	}
	if approved.Summary.ApprovalStatus != "APPROVED" || approved.ApprovedInvoiceID == "" {
		t.Fatalf("expected APPROVED with invoice ID, got status=%s inv=%q", approved.Summary.ApprovalStatus, approved.ApprovedInvoiceID)
	}
}

func TestSaveAndGetConfig_AIProviderAndForwardsToExtractor(t *testing.T) {
	env := setupGmailEnv(t)
	switchSessionRole(t, env, "manager")

	saved, err := env.svc.SaveConfig(models.SaveGmailAgentConfigInput{
		Enabled:                true,
		ReuseDriveOAuthClient:  true,
		PollingIntervalMinutes: 15,
		LookbackDays:           7,
		AIProvider:             "gemini",
		AIModel:                "gemini-2.5-pro",
	})
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	if saved.AIProvider != "google" || saved.AIModel != "gemini-2.5-pro" {
		t.Fatalf("expected normalized AIProvider=google and AIModel=gemini-2.5-pro, got %+v", saved)
	}

	loaded, err := env.svc.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig failed: %v", err)
	}
	if loaded.AIProvider != "google" || loaded.AIModel != "gemini-2.5-pro" {
		t.Fatalf("expected persisted AIProvider=google and AIModel=gemini-2.5-pro, got %+v", loaded)
	}

	seedTestStagedEmail(t, env.db, "EML-AI-PROV", "gm-ai-prov", "Invoice", "Body", "PENDING_AI", "ATT-AI-PROV", "inv.pdf")
	var capturedProvider, capturedModel string
	env.svc.SetAIExtractor(&mockAIExtractor{
		handler: func(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			capturedProvider = in.ProviderOverride
			capturedModel = in.ModelOverride
			return models.AIExtractedLogisticsResult{
				DocCategory:   "COMMERCIAL_INVOICE",
				SupplierName:  "Acme",
				InvoiceNumber: "INV-PROV-1",
				Currency:      "USD",
				TotalValue:    10,
				ModelUsed:     "gemini-2.5-pro",
			}, nil
		},
	})

	switchSessionRole(t, env, "operator")
	if _, err := env.svc.SubmitPreparedEmail("EML-AI-PROV", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-AI-PROV", ExtractedText: "Invoice INV-PROV-1", PrepStatus: "READY"},
	}, nil); err != nil {
		t.Fatalf("SubmitPreparedEmail failed: %v", err)
	}
	if capturedProvider != "google" || capturedModel != "gemini-2.5-pro" {
		t.Fatalf("expected provider=google model=gemini-2.5-pro forwarded to extractor, got provider=%q model=%q", capturedProvider, capturedModel)
	}
}

func TestMatchShipment_ContainerDoesNotMatchTerminalFrozenOrConflictingShipments(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-INZI", "INZI Controls Co Limited")
	seedTestSupplier(t, env.db, "SUP-OTHER", "Other Supplier Ltd")
	seedTestItem(t, env.db, "ITM-INZI-1", "2003-1011", "Valve Body", "EA", "84818090", 5.0, "7.5", "10", "18")

	// 1. Delivered & frozen shipment SHP-073 with container FYCU7097830, invoice ICKK-CHEN261008, BL LOGIBIN2610001
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
			bl_awb_number, bl_awb_date, vessel_name, container_number, status, is_frozen
		) VALUES (
			'SHP-073', 'SUP-INZI', 'ICKK-CHEN261008', '2026-10-10', 'AUTOMOTIVE PARTS',
			74441.38, 'USD', 'CIF', 'Sea', 'FCL',
			'LOGIBIN2610001', '2026-10-22', 'WAN HAI 522', 'FYCU7097830', 'delivered', 1
		)`); err != nil {
		t.Fatalf("insert SHP-073: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type)
		VALUES ('CONT-073-1', 'SHP-073', 'FYCU7097830', '20FT')`); err != nil {
		t.Fatalf("insert CONT-073-1: %v", err)
	}

	// 2. Open in-transit shipment SHP-OPEN with container CONT-SHARED-1, invoice INV-OPEN-1, BL BL-OPEN-1
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
			bl_awb_number, status, is_frozen
		) VALUES (
			'SHP-OPEN', 'SUP-INZI', 'INV-OPEN-1', '2026-11-18', 'AUTOMOTIVE PARTS',
			12000.0, 'USD', 'CIF', 'Sea', 'LCL',
			'BL-OPEN-1', 'in-transit', 0
		)`); err != nil {
		t.Fatalf("insert SHP-OPEN: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type)
		VALUES ('CONT-OPEN-1', 'SHP-OPEN', 'CONT-SHARED-1', '40FT')`); err != nil {
		t.Fatalf("insert CONT-OPEN-1: %v", err)
	}

	// 3. Reused container CONT-REUSED-1 appears on both an older delivered shipment and a newer in-transit shipment
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
			bl_awb_number, status, is_frozen, created_at
		) VALUES (
			'SHP-REUSED-OLD', 'SUP-INZI', 'INV-REUSED-OLD', '2026-09-01', 'AUTOMOTIVE PARTS',
			5000.0, 'USD', 'CIF', 'Sea', 'FCL',
			'BL-REUSED-OLD', 'delivered', 0, '2026-09-01T00:00:00Z'
		)`); err != nil {
		t.Fatalf("insert SHP-REUSED-OLD: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type)
		VALUES ('CONT-RO-1', 'SHP-REUSED-OLD', 'CONT-REUSED-1', '20FT')`); err != nil {
		t.Fatalf("insert CONT-RO-1: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
			bl_awb_number, status, is_frozen, created_at
		) VALUES (
			'SHP-REUSED-NEW', 'SUP-INZI', 'INV-REUSED-NEW', '2026-11-25', 'AUTOMOTIVE PARTS',
			8000.0, 'USD', 'CIF', 'Sea', 'FCL',
			'', 'in-transit', 0, '2026-11-25T00:00:00Z'
		)`); err != nil {
		t.Fatalf("insert SHP-REUSED-NEW: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type)
		VALUES ('CONT-RN-1', 'SHP-REUSED-NEW', 'CONT-REUSED-1', '20FT')`); err != nil {
		t.Fatalf("insert CONT-RN-1: %v", err)
	}

	aiMock := &mockAIExtractor{}
	env.svc.SetAIExtractor(aiMock)

	// Case A: New shipment email mentions FYCU7097830, but has a different Invoice & BL than delivered/frozen SHP-073 -> must CREATE_SHIPMENT
	seedTestStagedEmail(t, env.db, "EML-NEW-SHIP", "gm-new-ship", "New Shipment LOGIBIN2611005", "Pre-alert", "PENDING_PREP", "ATT-NS", "bl.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory:   "MIXED",
			SupplierName:  "INZI CONTROLS CO.,LTD.",
			InvoiceNumber: "ICKK-CHEN261117",
			InvoiceDate:   "2026-11-20",
			Currency:      "USD",
			TotalValue:    67718.38,
			BLAWBNumber:   "LOGIBIN2611005",
			BLAWBDate:     "2026-11-20",
			VesselName:    "INTERASIA INSPIRATION / W076",
			Containers: []models.AIExtractedContainer{
				{ContainerNumber: "FYCU7097830", ContainerSizeType: "20FT"},
			},
			Lines: []models.AIExtractedLogisticsLine{
				{PartNumber: "2003-1011", Description: "Valve Body", Unit: "EA", Quantity: 100, UnitPrice: 5.0},
			},
			ModelUsed: "gemini-2.5-flash",
		}, nil
	}
	dNew, err := env.svc.SubmitPreparedEmail("EML-NEW-SHIP", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-NS", ExtractedText: "Invoice ICKK-CHEN261117 BL LOGIBIN2611005", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail EML-NEW-SHIP failed: %v", err)
	}
	if dNew.Summary.ProposalAction != "CREATE_SHIPMENT" || dNew.Summary.MatchedShipmentID != "" {
		t.Fatalf("expected CREATE_SHIPMENT with no matched shipment for FYCU7097830 on new BL/Invoice, got action=%s matched=%q reason=%q", dNew.Summary.ProposalAction, dNew.Summary.MatchedShipmentID, dNew.Summary.MatchReason)
	}

	// Case B: Open shipment sharing container CONT-SHARED-1, but email has conflicting BL & Invoice -> must CREATE_SHIPMENT
	seedTestStagedEmail(t, env.db, "EML-CONFLICT-OPEN", "gm-conf-open", "LCL HBL BL-OTHER-2", "LCL", "PENDING_PREP", "ATT-CO", "bl2.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory:   "MIXED",
			SupplierName:  "INZI CONTROLS CO.,LTD.",
			InvoiceNumber: "INV-OTHER-2",
			BLAWBNumber:   "BL-OTHER-2",
			Containers: []models.AIExtractedContainer{
				{ContainerNumber: "CONT-SHARED-1", ContainerSizeType: "40FT"},
			},
			ModelUsed: "gemini-2.5-flash",
		}, nil
	}
	dConflict, err := env.svc.SubmitPreparedEmail("EML-CONFLICT-OPEN", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-CO", ExtractedText: "BL-OTHER-2 INV-OTHER-2", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail EML-CONFLICT-OPEN failed: %v", err)
	}
	if dConflict.Summary.ProposalAction != "CREATE_SHIPMENT" || dConflict.Summary.MatchedShipmentID != "" {
		t.Fatalf("expected CREATE_SHIPMENT when BL & Invoice conflict on open container match, got action=%s matched=%q", dConflict.Summary.ProposalAction, dConflict.Summary.MatchedShipmentID)
	}

	// Case C: Container CONT-REUSED-1 exists on delivered SHP-REUSED-OLD and active SHP-REUSED-NEW (with empty BL);
	// an arrival notice with only Container + matching/new BL must skip SHP-REUSED-OLD and match SHP-REUSED-NEW.
	seedTestStagedEmail(t, env.db, "EML-REUSED-NEW", "gm-reused-new", "BL for CONT-REUSED-1", "Update", "PENDING_PREP", "ATT-RN", "an.pdf")
	aiMock.handler = func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
		return models.AIExtractedLogisticsResult{
			DocCategory: "BL_DETAILS",
			BLAWBNumber: "BL-REUSED-NEW",
			Containers: []models.AIExtractedContainer{
				{ContainerNumber: "CONT-REUSED-1", ContainerSizeType: "20FT"},
			},
			ModelUsed: "gemini-2.5-flash",
		}, nil
	}
	dReused, err := env.svc.SubmitPreparedEmail("EML-REUSED-NEW", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-RN", ExtractedText: "BL-REUSED-NEW CONT-REUSED-1", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail EML-REUSED-NEW failed: %v", err)
	}
	if dReused.Summary.ProposalAction != "UPDATE_SHIPMENT" || dReused.Summary.MatchedShipmentID != "SHP-REUSED-NEW" {
		t.Fatalf("expected Container match to skip delivered SHP-REUSED-OLD and match SHP-REUSED-NEW, got action=%s matched=%q", dReused.Summary.ProposalAction, dReused.Summary.MatchedShipmentID)
	}

	// Case D: Stale pre-existing proposal falsely matched by Container to SHP-073 must be cleared on RecheckMasters.
	seedTestStagedEmail(t, env.db, "EML-STALE-CONT", "gm-stale-cont", "Stale Container Match", "Body", "PROCESSED", "ATT-SC", "inv.pdf")
	staleExtracted, _ := json.Marshal(models.GmailExtractedPayload{
		DocCategory:   "MIXED",
		SupplierName:  "INZI CONTROLS CO.,LTD.",
		InvoiceNumber: "ICKK-CHEN261199",
		BLAWBNumber:   "LOGIBIN2611099",
		Containers:    []models.GmailExtractedContainer{{ContainerNumber: "FYCU7097830", ContainerSizeType: "20FT"}},
		Lines:         []models.GmailExtractedLine{{PartNumber: "2003-1011", Description: "Valve Body", Unit: "EA", Quantity: 10, UnitPrice: 5.0}},
	})
	if _, err := env.db.Exec(`
		INSERT INTO gmail_agent_proposals (
			id, email_id, proposal_action, doc_category,
			matched_shipment_id, match_reason, resolved_supplier_id,
			extracted_json, diff_json, missing_masters_json,
			approval_status, model_used, created_at, updated_at
		) VALUES (
			'PRP-STALE-CONT', 'EML-STALE-CONT', 'UPDATE_SHIPMENT', 'MIXED',
			'SHP-073', 'Matched by Container FYCU7097830', 'SUP-INZI',
			?, '{"matchedShipmentId":"SHP-073","blockedReason":"Shipment SHP-073 is frozen and locked against automated updates.","fields":[],"addContainers":[]}', '{}',
			'PENDING_REVIEW', 'gemini-2.5-flash', '2026-12-14T12:00:00Z', '2026-12-14T12:00:00Z'
		)`, string(staleExtracted)); err != nil {
		t.Fatalf("insert stale proposal: %v", err)
	}
	rechecked, err := env.svc.RecheckMasters("PRP-STALE-CONT")
	if err != nil {
		t.Fatalf("RecheckMasters PRP-STALE-CONT failed: %v", err)
	}
	if rechecked.Summary.ProposalAction != "CREATE_SHIPMENT" || rechecked.Summary.MatchedShipmentID != "" || rechecked.Summary.MatchReason != "" || rechecked.Diff.BlockedReason != "" {
		t.Fatalf("expected stale container match cleared to CREATE_SHIPMENT, got action=%s matched=%q reason=%q blocked=%q",
			rechecked.Summary.ProposalAction, rechecked.Summary.MatchedShipmentID, rechecked.Summary.MatchReason, rechecked.Diff.BlockedReason)
	}
}

func TestApproveProposal_SyncsEditedHeaderFieldsAndBackfillsListSummary(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-HDR", "INZI Controls Co Limited")

	seedTestStagedEmail(t, env.db, "EML-HDR-1", "gm-hdr-1", "Fwd: Sea Import FESMAA2610163", "Body", "PENDING_PREP", "ATT-HDR-1", "bl.pdf")
	aiMock := &mockAIExtractor{
		handler: func(_ context.Context, _ models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
			return models.AIExtractedLogisticsResult{
				DocCategory:  "BL_DETAILS",
				SupplierName: "INZI Controls Co Limited",
				BLAWBNumber:  "FESMAA2610163",
				ModelUsed:    "gemini-2.5-flash",
			}, nil
		},
	}
	env.svc.SetAIExtractor(aiMock)

	staged, err := env.svc.SubmitPreparedEmail("EML-HDR-1", []models.GmailPreparedAttachmentInput{
		{AttachmentID: "ATT-HDR-1", ExtractedText: "BL FESMAA2610163", PrepStatus: "READY"},
	}, nil)
	if err != nil {
		t.Fatalf("SubmitPreparedEmail failed: %v", err)
	}
	if staged.Summary.InvoiceNumber != "" {
		t.Fatalf("expected empty extracted invoiceNumber initially, got %q", staged.Summary.InvoiceNumber)
	}

	approved, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:    staged.Summary.ID,
		SupplierID:    "SUP-HDR",
		InvoiceNumber: "ICKK-CHEN261099",
		InvoiceDate:   "2026-10-20",
		Currency:      "USD",
		InvoiceValue:  12500.50,
		BLAWBNumber:   "FESMAA2610163",
		VesselName:    "MV VERIFIED",
	})
	if err != nil {
		t.Fatalf("ApproveProposal failed: %v", err)
	}
	if approved.Summary.InvoiceNumber != "ICKK-CHEN261099" || approved.Extracted.InvoiceNumber != "ICKK-CHEN261099" {
		t.Fatalf("expected approved summary and extracted invoiceNumber synced to 'ICKK-CHEN261099', got summary=%q extracted=%q",
			approved.Summary.InvoiceNumber, approved.Extracted.InvoiceNumber)
	}
	if approved.Extracted.VesselName != "MV VERIFIED" || approved.Summary.ApprovedShipmentID == "" {
		t.Fatalf("expected vesselName synced and approvedShipmentId populated, got vessel=%q shp=%q",
			approved.Extracted.VesselName, approved.Summary.ApprovedShipmentID)
	}

	// Legacy approved proposal whose extracted_json lacked invoiceNumber must backfill from approved_shipment_id.
	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, bl_awb_number, status, is_frozen
		) VALUES (
			'SHP-LEGACY-INV', 'SUP-HDR', 'LEGACY-INV-99', '2026-10-01', 'General',
			5000.0, 'USD', 'CIF', 'BL-LEGACY-99', 'in-transit', 0
		)`); err != nil {
		t.Fatalf("insert SHP-LEGACY-INV: %v", err)
	}
	seedTestStagedEmail(t, env.db, "EML-LEGACY-1", "gm-legacy-1", "Legacy BL", "Body", "PROCESSED", "ATT-LEG-1", "bl.pdf")
	if _, err := env.db.Exec(`
		INSERT INTO gmail_agent_proposals (
			id, email_id, proposal_action, doc_category, resolved_supplier_id,
			extracted_json, diff_json, missing_masters_json,
			approval_status, approved_shipment_id, created_at, updated_at
		) VALUES (
			'PRP-LEGACY-1', 'EML-LEGACY-1', 'CREATE_SHIPMENT', 'BL_DETAILS', 'SUP-HDR',
			'{"docCategory":"BL_DETAILS","supplierName":"INZI Controls Co Limited","blAwbNumber":"BL-LEGACY-99"}', '{}', '{}',
			'APPROVED', 'SHP-LEGACY-INV', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z'
		)`); err != nil {
		t.Fatalf("insert PRP-LEGACY-1: %v", err)
	}

	list, err := env.svc.ListProposals("APPROVED")
	if err != nil {
		t.Fatalf("ListProposals APPROVED failed: %v", err)
	}
	byID := make(map[string]models.GmailProposalSummary, len(list))
	for _, p := range list {
		byID[p.ID] = p
	}
	if byID[staged.Summary.ID].InvoiceNumber != "ICKK-CHEN261099" {
		t.Fatalf("expected ListProposals to show synced invoiceNumber 'ICKK-CHEN261099', got %q", byID[staged.Summary.ID].InvoiceNumber)
	}
	if byID["PRP-LEGACY-1"].InvoiceNumber != "LEGACY-INV-99" {
		t.Fatalf("expected ListProposals to backfill legacy invoiceNumber 'LEGACY-INV-99', got %q", byID["PRP-LEGACY-1"].InvoiceNumber)
	}
}

func TestListProposals_AnnotatesDuplicateProposalsAndRefreshesPendingOnApproval(t *testing.T) {
	env := setupGmailEnv(t)
	seedTestSupplier(t, env.db, "SUP-DUP", "INZI Controls Co Limited")

	if _, err := env.db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, bl_awb_number, status, is_frozen
		) VALUES (
			'SHP-DUP-1', 'SUP-DUP', 'ICKK-CHEN261117', '2026-11-17', 'AUTOMOTIVE PARTS',
			67000.0, 'USD', 'CIF', 'LOGIBIN2611005', 'in-transit', 0
		)`); err != nil {
		t.Fatalf("insert SHP-DUP-1: %v", err)
	}

	dupExt, _ := json.Marshal(models.GmailExtractedPayload{
		DocCategory:   "MIXED",
		SupplierName:  "INZI Controls Co Limited",
		InvoiceNumber: "ICKK-CHEN261117",
		BLAWBNumber:   "LOGIBIN2611005",
	})
	for i, id := range []string{"PRP-DUP-1", "PRP-DUP-2"} {
		emlID := fmt.Sprintf("EML-DUP-%d", i+1)
		seedTestStagedEmail(t, env.db, emlID, fmt.Sprintf("gm-dup-%d", i+1), "Fwd: INZI ICKK-CHEN261117", "Body", "PROCESSED", fmt.Sprintf("ATT-DUP-%d", i+1), "doc.pdf")
		if _, err := env.db.Exec(`
			INSERT INTO gmail_agent_proposals (
				id, email_id, proposal_action, doc_category, matched_shipment_id, resolved_supplier_id,
				extracted_json, diff_json, missing_masters_json,
				approval_status, approved_shipment_id, created_at, updated_at
			) VALUES (?, ?, 'UPDATE_SHIPMENT', 'MIXED', 'SHP-DUP-1', 'SUP-DUP', ?, '{}', '{}', 'APPROVED', 'SHP-DUP-1', '2026-12-15T10:00:00Z', '2026-12-15T10:00:00Z')`,
			id, emlID, string(dupExt),
		); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}

	// Rejected proposal with the same reference must NOT cause a duplicate warning on a unique active proposal.
	seedTestStagedEmail(t, env.db, "EML-UNIQ-1", "gm-uniq-1", "Unique Active", "Body", "PROCESSED", "ATT-U1", "u1.pdf")
	seedTestStagedEmail(t, env.db, "EML-REJ-DUP", "gm-rej-dup", "Rejected Duplicate", "Body", "PROCESSED", "ATT-R1", "r1.pdf")
	uniqExt, _ := json.Marshal(models.GmailExtractedPayload{
		DocCategory:   "MIXED",
		SupplierName:  "INZI Controls Co Limited",
		InvoiceNumber: "ICKK-UNIQUE-1",
		BLAWBNumber:   "BL-UNIQUE-1",
	})
	if _, err := env.db.Exec(`
		INSERT INTO gmail_agent_proposals (
			id, email_id, proposal_action, doc_category, resolved_supplier_id,
			extracted_json, diff_json, missing_masters_json, approval_status, created_at, updated_at
		) VALUES
		('PRP-UNIQ-1', 'EML-UNIQ-1', 'CREATE_SHIPMENT', 'MIXED', 'SUP-DUP', ?, '{}', '{}', 'PENDING_REVIEW', '2026-12-15T10:00:00Z', '2026-12-15T10:00:00Z'),
		('PRP-REJ-DUP', 'EML-REJ-DUP', 'CREATE_SHIPMENT', 'MIXED', 'SUP-DUP', ?, '{}', '{}', 'REJECTED', '2026-12-15T10:00:00Z', '2026-12-15T10:00:00Z')`,
		string(uniqExt), string(uniqExt),
	); err != nil {
		t.Fatalf("insert unique/rejected proposals: %v", err)
	}

	list, err := env.svc.ListProposals("ALL")
	if err != nil {
		t.Fatalf("ListProposals failed: %v", err)
	}
	byID := make(map[string]models.GmailProposalSummary, len(list))
	for _, p := range list {
		byID[p.ID] = p
	}
	if byID["PRP-DUP-1"].DuplicateWarning == "" || byID["PRP-DUP-2"].DuplicateWarning == "" {
		t.Fatalf("expected DuplicateWarning on both duplicate UPDATE_SHIPMENT proposals, got p1=%q p2=%q",
			byID["PRP-DUP-1"].DuplicateWarning, byID["PRP-DUP-2"].DuplicateWarning)
	}
	if byID["PRP-UNIQ-1"].DuplicateWarning != "" {
		t.Fatalf("expected no DuplicateWarning when peer is REJECTED, got %q", byID["PRP-UNIQ-1"].DuplicateWarning)
	}

	detail, err := env.svc.GetProposalDetail("PRP-DUP-1")
	if err != nil {
		t.Fatalf("GetProposalDetail failed: %v", err)
	}
	if detail.Summary.DuplicateWarning == "" {
		t.Fatalf("expected GetProposalDetail Summary.DuplicateWarning to be populated")
	}

	// Two pending CREATE_SHIPMENT proposals for the same new shipment: approving the first refreshes the second to UPDATE_SHIPMENT.
	pendingExt, _ := json.Marshal(models.GmailExtractedPayload{
		DocCategory:   "MIXED",
		SupplierName:  "INZI Controls Co Limited",
		InvoiceNumber: "ICKK-NEW-777",
		InvoiceDate:   "2026-12-10",
		BLAWBNumber:   "BL-NEW-777",
		VesselName:    "MV NEW 777",
	})
	for i, id := range []string{"PRP-CR-1", "PRP-CR-2"} {
		emlID := fmt.Sprintf("EML-CR-%d", i+1)
		seedTestStagedEmail(t, env.db, emlID, fmt.Sprintf("gm-cr-%d", i+1), "Fwd: ICKK-NEW-777", "Body", "PROCESSED", fmt.Sprintf("ATT-CR-%d", i+1), "inv.pdf")
		if _, err := env.db.Exec(`
			INSERT INTO gmail_agent_proposals (
				id, email_id, proposal_action, doc_category, resolved_supplier_id,
				extracted_json, diff_json, missing_masters_json, approval_status, created_at, updated_at
			) VALUES (?, ?, 'CREATE_SHIPMENT', 'MIXED', 'SUP-DUP', ?, '{}', '{}', 'PENDING_REVIEW', '2026-12-15T11:00:00Z', '2026-12-15T11:00:00Z')`,
			id, emlID, string(pendingExt),
		); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}

	approvedCR1, err := env.svc.ApproveProposal(models.ApproveGmailProposalInput{
		ProposalID:    "PRP-CR-1",
		SupplierID:    "SUP-DUP",
		InvoiceNumber: "ICKK-NEW-777",
		InvoiceDate:   "2026-12-10",
		BLAWBNumber:   "BL-NEW-777",
		VesselName:    "MV NEW 777",
	})
	if err != nil {
		t.Fatalf("ApproveProposal PRP-CR-1 failed: %v", err)
	}

	refreshedCR2, err := env.svc.GetProposalDetail("PRP-CR-2")
	if err != nil {
		t.Fatalf("GetProposalDetail PRP-CR-2 failed: %v", err)
	}
	if refreshedCR2.Summary.ProposalAction != "UPDATE_SHIPMENT" || refreshedCR2.Summary.MatchedShipmentID != approvedCR1.ApprovedShipmentID {
		t.Fatalf("expected sibling pending proposal refreshed to UPDATE_SHIPMENT on %s, got action=%s matched=%q",
			approvedCR1.ApprovedShipmentID, refreshedCR2.Summary.ProposalAction, refreshedCR2.Summary.MatchedShipmentID)
	}
}
