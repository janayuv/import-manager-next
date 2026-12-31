package google_drive_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/models"
)

func setupDriveEnv(t *testing.T) *bootstrap.Runtime {
	t.Helper()
	t.Setenv("IMPORT_MANAGER_DB_KEY", "gdrive-test-key-0123456789abcdef0123")
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring.json"))
	dir := filepath.Join(t.TempDir(), "appdata")
	rt, err := bootstrap.Initialize(nil, dir)
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	t.Cleanup(func() { _ = rt.Shutdown() })

	if _, err := rt.Security.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup failed: %v", err)
	}
	return rt
}

func TestGoogleDriveOAuthUploadListRetentionAndDownload(t *testing.T) {
	rt := setupDriveEnv(t)

	var mu sync.Mutex
	deletedIDs := []string{}
	extraOldFiles := 31

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "mock-access-token",
				"refresh_token": "mock-refresh-token",
				"expires_in":    3600,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "ops@importmanager.local"})
		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/files":
			q := r.URL.Query().Get("q")
			if strings.Contains(q, "application/vnd.google-apps.folder") {
				_ = json.NewEncoder(w).Encode(map[string]any{"files": []any{}})
				return
			}
			var files []map[string]any
			for i := 1; i <= extraOldFiles; i++ {
				files = append(files, map[string]any{
					"id":           fmt.Sprintf("file-%02d", i),
					"name":         fmt.Sprintf("backup_%02d.imbk2", i),
					"size":         "128",
					"createdTime":  fmt.Sprintf("2026-11-01T%02d:00:00Z", i%24),
					"modifiedTime": fmt.Sprintf("2026-11-01T%02d:00:00Z", i%24),
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
		case r.Method == http.MethodPost && r.URL.Path == "/drive/v3/files":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "folder-import-backups"})
		case r.Method == http.MethodPost && r.URL.Path == "/upload/drive/v3/files":
			if !rt.GoogleDrive.IsUploadRunning() {
				t.Errorf("expected IsUploadRunning()=true while Drive upload HTTP request is in flight")
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           "file-new",
				"name":         "nightly.imbk2",
				"size":         fmt.Sprintf("%d", len(raw)),
				"createdTime":  "2026-11-12T10:00:00Z",
				"modifiedTime": "2026-11-12T10:00:00Z",
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/drive/v3/files/"):
			id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
			deletedIDs = append(deletedIDs, id)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/drive/v3/files/") && r.URL.Query().Get("alt") == "media":
			_, _ = w.Write([]byte("IMBK2-MOCK-ENCRYPTED-ARCHIVE"))
		default:
			http.Error(w, "unexpected route: "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt.GoogleDrive.AuthBaseURL = srv.URL + "/auth"
	rt.GoogleDrive.TokenURL = srv.URL + "/token"
	rt.GoogleDrive.APIBaseURL = srv.URL
	rt.GoogleDrive.RedirectURI = "http://127.0.0.1:0/callback"

	if err := rt.GoogleDrive.SaveClientConfig(models.GoogleDriveConfigInput{
		ClientID:     "test-client-id",
		ClientSecret: "test-client-secret",
	}); err != nil {
		t.Fatalf("SaveClientConfig failed: %v", err)
	}

	authURL, err := rt.GoogleDrive.StartOAuthFlow()
	if err != nil || !strings.Contains(authURL, "test-client-id") {
		t.Fatalf("StartOAuthFlow failed: url=%s err=%v", authURL, err)
	}

	status, err := rt.GoogleDrive.CompleteOAuthCode("mock-auth-code", "")
	if err != nil || !status.Connected || status.AccountEmail != "ops@importmanager.local" {
		t.Fatalf("CompleteOAuthCode failed: status=%+v err=%v", status, err)
	}

	localFile := filepath.Join(t.TempDir(), "nightly.imbk2")
	_ = os.WriteFile(localFile, []byte("encrypted-backup-payload"), 0o600)

	remote, err := rt.GoogleDrive.UploadBackup(localFile)
	if err != nil || remote.Locator != "gdrive:file-new" {
		t.Fatalf("UploadBackup failed: remote=%+v err=%v", remote, err)
	}
	if rt.GoogleDrive.IsUploadRunning() {
		t.Fatalf("expected IsUploadRunning()=false after Drive upload completed")
	}
	if len(deletedIDs) != 1 {
		t.Fatalf("expected 1 oldest backup pruned for >30 retention, got %v", deletedIDs)
	}

	list, err := rt.GoogleDrive.ListBackups()
	if err != nil || len(list) != 31 {
		t.Fatalf("ListBackups failed: len=%d err=%v", len(list), err)
	}

	dlPath, err := rt.GoogleDrive.DownloadBackup(remote.Locator, "restored_nightly.imbk2")
	if err != nil {
		t.Fatalf("DownloadBackup failed: %v", err)
	}
	dlRaw, _ := os.ReadFile(dlPath)
	if string(dlRaw) != "IMBK2-MOCK-ENCRYPTED-ARCHIVE" {
		t.Fatalf("unexpected downloaded bytes: %q", string(dlRaw))
	}

	// Test DeleteBackup
	if err := rt.GoogleDrive.DeleteBackup(remote.Locator); err != nil {
		t.Fatalf("DeleteBackup failed: %v", err)
	}
	if len(deletedIDs) != 2 || deletedIDs[1] != "file-new" {
		t.Fatalf("expected 2 deleted IDs with file-new, got %v", deletedIDs)
	}
	if err := rt.GoogleDrive.DeleteBackup(""); err == nil {
		t.Fatalf("expected error for empty locator")
	}

	if err := rt.GoogleDrive.Disconnect(); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	if err := rt.GoogleDrive.DeleteBackup("file-new"); err == nil {
		t.Fatalf("expected error after disconnect")
	}
	if _, err := rt.GoogleDrive.ListBackups(); err == nil || !strings.Contains(err.Error(), "GDRIVE_ERROR:") {
		t.Fatalf("expected GDRIVE_ERROR after disconnect, got %v", err)
	}
}

func TestGoogleDriveTestConnectionAnd401AutoRefresh(t *testing.T) {
	rt := setupDriveEnv(t)

	var mu sync.Mutex
	refreshCalls := 0
	currentValidToken := "initial-access-token"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			grantType := r.FormValue("grant_type")
			if grantType == "refresh_token" {
				refreshCalls++
				currentValidToken = "refreshed-access-token"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  currentValidToken,
				"refresh_token": "mock-refresh-token",
				"expires_in":    3600,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "ops@importmanager.local"})
		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/files":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer refreshed-access-token" {
				// Simulate an early-revoked token that triggers 401 -> refresh -> retry
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":401,"message":"Invalid Credentials"}}`))
				return
			}
			q := r.URL.Query().Get("q")
			if strings.Contains(q, "application/vnd.google-apps.folder") {
				_ = json.NewEncoder(w).Encode(map[string]any{"files": []any{map[string]any{"id": "folder-1", "name": "ImportManagerBackups"}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"files": []any{}})
		default:
			http.Error(w, "unexpected route: "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt.GoogleDrive.AuthBaseURL = srv.URL + "/auth"
	rt.GoogleDrive.TokenURL = srv.URL + "/token"
	rt.GoogleDrive.APIBaseURL = srv.URL
	rt.GoogleDrive.RedirectURI = "http://127.0.0.1:0/callback"

	if err := rt.GoogleDrive.SaveClientConfig(models.GoogleDriveConfigInput{
		ClientID:     "test-client-id",
		ClientSecret: "test-client-secret",
	}); err != nil {
		t.Fatalf("SaveClientConfig failed: %v", err)
	}
	if _, err := rt.GoogleDrive.CompleteOAuthCode("mock-code", ""); err != nil {
		t.Fatalf("CompleteOAuthCode failed: %v", err)
	}

	// TestConnection succeeds
	st, err := rt.GoogleDrive.TestConnection()
	if err != nil || !st.Connected || st.TokenStatus != "valid" {
		t.Fatalf("TestConnection failed: st=%+v err=%v", st, err)
	}

	// ListBackups hits 401 with initial-access-token, refreshes automatically, and succeeds on retry
	list, err := rt.GoogleDrive.ListBackups()
	if err != nil {
		t.Fatalf("expected ListBackups to recover from 401 via refresh, got err=%v", err)
	}
	if len(list) != 0 || refreshCalls != 1 {
		t.Fatalf("expected empty list and 1 refresh call, got len=%d refreshCalls=%d", len(list), refreshCalls)
	}
}

func TestGoogleDrivePerCompanyFolderIsolation(t *testing.T) {
	rt := setupDriveEnv(t)

	var mu sync.Mutex
	folders := map[string]string{}           // "parentID/name" -> folderID
	folderFiles := map[string][]map[string]any{} // folderID -> files
	nextID := 1

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "mock-access-token",
				"refresh_token": "mock-refresh-token",
				"expires_in":    3600,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/oauth2/v2/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "ops@importmanager.local"})
		case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/files":
			q := r.URL.Query().Get("q")
			if strings.Contains(q, "application/vnd.google-apps.folder") {
				// Return any matching folder
				var matched []map[string]any
				for key, id := range folders {
					parts := strings.SplitN(key, "/", 2)
					parent, name := parts[0], parts[1]
					if strings.Contains(q, fmt.Sprintf("name='%s'", name)) &&
						(parent == "" || strings.Contains(q, fmt.Sprintf("'%s' in parents", parent))) {
						matched = append(matched, map[string]any{"id": id, "name": name})
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"files": matched})
				return
			}
			// List files in parent folder
			for folderID, files := range folderFiles {
				if strings.Contains(q, fmt.Sprintf("'%s' in parents", folderID)) {
					_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
					return
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"files": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/drive/v3/files":
			var body struct {
				Name    string   `json:"name"`
				Parents []string `json:"parents"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			parent := ""
			if len(body.Parents) > 0 {
				parent = body.Parents[0]
			}
			id := fmt.Sprintf("folder-%d", nextID)
			nextID++
			folders[parent+"/"+body.Name] = id
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id})
		case r.Method == http.MethodPost && r.URL.Path == "/upload/drive/v3/files":
			raw, _ := io.ReadAll(r.Body)
			rawStr := string(raw)
			targetFolder := ""
			for _, id := range folders {
				if strings.Contains(rawStr, id) {
					targetFolder = id
					break
				}
			}
			fileID := fmt.Sprintf("file-%d", nextID)
			nextID++
			fileName := fmt.Sprintf("backup_%d.imbk2", nextID)
			entry := map[string]any{
				"id":           fileID,
				"name":         fileName,
				"size":         "256",
				"createdTime":  "2026-12-31T12:00:00Z",
				"modifiedTime": "2026-12-31T12:00:00Z",
			}
			folderFiles[targetFolder] = append(folderFiles[targetFolder], entry)
			_ = json.NewEncoder(w).Encode(entry)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/drive/v3/files/") && r.URL.Query().Get("alt") == "media":
			_, _ = w.Write([]byte("IMBK2-COMPANY-SCOPED-DATA"))
		default:
			http.Error(w, "unexpected route: "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt.GoogleDrive.AuthBaseURL = srv.URL + "/auth"
	rt.GoogleDrive.TokenURL = srv.URL + "/token"
	rt.GoogleDrive.APIBaseURL = srv.URL
	rt.GoogleDrive.RedirectURI = "http://127.0.0.1:0/callback"

	_ = rt.GoogleDrive.SaveClientConfig(models.GoogleDriveConfigInput{
		ClientID:     "test-client-id",
		ClientSecret: "test-client-secret",
	})
	if _, err := rt.GoogleDrive.CompleteOAuthCode("mock-code", ""); err != nil {
		t.Fatalf("CompleteOAuthCode failed: %v", err)
	}

	// 1. PRIMARY company upload & status
	stPrimary, err := rt.GoogleDrive.GetStatus()
	if err != nil || stPrimary.FolderName != "ImportManagerBackups/PRIMARY" {
		t.Fatalf("expected ImportManagerBackups/PRIMARY, got %+v (err=%v)", stPrimary, err)
	}
	primaryFile := filepath.Join(t.TempDir(), "PRIMARY_backup_1.imbk2")
	_ = os.WriteFile(primaryFile, []byte("primary-payload"), 0o600)
	upPrimary, err := rt.GoogleDrive.UploadBackup(primaryFile)
	if err != nil {
		t.Fatalf("UploadBackup PRIMARY failed: %v", err)
	}
	listPrimary, err := rt.GoogleDrive.ListBackups()
	if err != nil || len(listPrimary) != 1 || listPrimary[0].ID != upPrimary.ID {
		t.Fatalf("expected 1 PRIMARY backup in Drive, got %+v (err=%v)", listPrimary, err)
	}

	// 2. Create & switch to ACME -> Drive folder & list are isolated
	if _, err := rt.Company.CreateCompany(models.CreateCompanyInput{
		Name:              "Acme Exports",
		ShortCode:         "ACME",
		SwitchImmediately: true,
	}); err != nil {
		t.Fatalf("CreateCompany ACME failed: %v", err)
	}
	stAcme, err := rt.GoogleDrive.GetStatus()
	if err != nil || stAcme.FolderName != "ImportManagerBackups/ACME" {
		t.Fatalf("expected ImportManagerBackups/ACME, got %+v (err=%v)", stAcme, err)
	}
	listAcmeEmpty, err := rt.GoogleDrive.ListBackups()
	if err != nil || len(listAcmeEmpty) != 0 {
		t.Fatalf("expected 0 backups in ACME Drive folder before upload, got %+v (err=%v)", listAcmeEmpty, err)
	}

	acmeFile := filepath.Join(t.TempDir(), "ACME_backup_1.imbk2")
	_ = os.WriteFile(acmeFile, []byte("acme-payload"), 0o600)
	upAcme, err := rt.GoogleDrive.UploadBackup(acmeFile)
	if err != nil {
		t.Fatalf("UploadBackup ACME failed: %v", err)
	}
	dlAcmePath, err := rt.GoogleDrive.DownloadBackup(upAcme.Locator, "ACME_downloaded.imbk2")
	if err != nil {
		t.Fatalf("DownloadBackup ACME failed: %v", err)
	}
	if filepath.Base(filepath.Dir(dlAcmePath)) != "ACME" {
		t.Fatalf("expected ACME Drive download in ACME subfolder, got %s", dlAcmePath)
	}

	// 3. Switch back to PRIMARY -> still sees only PRIMARY's backup
	if _, err := rt.Company.SwitchCompany("comp_default"); err != nil {
		t.Fatalf("SwitchCompany comp_default failed: %v", err)
	}
	listPrimaryAgain, err := rt.GoogleDrive.ListBackups()
	if err != nil || len(listPrimaryAgain) != 1 || listPrimaryAgain[0].ID != upPrimary.ID {
		t.Fatalf("expected only PRIMARY backup after switching back, got %+v (err=%v)", listPrimaryAgain, err)
	}
}
