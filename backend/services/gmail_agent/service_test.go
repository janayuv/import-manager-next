package gmail_agent_test

import (
	"context"
	"database/sql"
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
