package crypto_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appcrypto "github.com/janayuv/import-manager-next/backend/crypto"
)

func TestGetOrCreateDatabaseKeySafety(t *testing.T) {
	const dbKeyAccount = "ImportManager_DatabaseKey_v1"

	t.Run("returns existing key when present without overwriting", func(t *testing.T) {
		tmp := t.TempDir()
		keyring := filepath.Join(tmp, "keyring.json")
		dbPath := filepath.Join(tmp, "import_manager.db")
		if err := os.WriteFile(dbPath, []byte("SQLite format 3\x00"), 0o600); err != nil {
			t.Fatalf("write db placeholder: %v", err)
		}

		t.Setenv("IMPORT_MANAGER_DB_KEY", "")
		t.Setenv("IMPORT_MANAGER_KEYRING_FILE", keyring)

		ks := appcrypto.NewWinCredKeyStoreForDatabase(dbPath)
		want := strings.Repeat("ab", 32)
		if err := ks.SetSecret(dbKeyAccount, want); err != nil {
			t.Fatalf("seed key: %v", err)
		}

		got, err := ks.GetOrCreateDatabaseKey()
		if err != nil {
			t.Fatalf("GetOrCreateDatabaseKey failed: %v", err)
		}
		if got != want {
			t.Fatalf("got key %q, want %q", got, want)
		}
	})

	t.Run("creates and persists new key when missing and database does not exist", func(t *testing.T) {
		tmp := t.TempDir()
		keyring := filepath.Join(tmp, "keyring.json")
		dbPath := filepath.Join(tmp, "import_manager.db")

		t.Setenv("IMPORT_MANAGER_DB_KEY", "")
		t.Setenv("IMPORT_MANAGER_KEYRING_FILE", keyring)

		ks := appcrypto.NewWinCredKeyStoreForDatabase(dbPath)
		got, err := ks.GetOrCreateDatabaseKey()
		if err != nil {
			t.Fatalf("GetOrCreateDatabaseKey failed: %v", err)
		}
		if len(got) != 64 {
			t.Fatalf("expected 64-char hex key, got len=%d (%q)", len(got), got)
		}

		stored, err := ks.GetSecret(dbKeyAccount)
		if err != nil || stored != got {
			t.Fatalf("expected persisted key %q, got %q err=%v", got, stored, err)
		}
	})

	t.Run("refuses to create key when missing and database already exists", func(t *testing.T) {
		tmp := t.TempDir()
		keyring := filepath.Join(tmp, "keyring.json")
		dbPath := filepath.Join(tmp, "import_manager.db")
		if err := os.WriteFile(dbPath, []byte("existing-encrypted-db"), 0o600); err != nil {
			t.Fatalf("write db placeholder: %v", err)
		}

		t.Setenv("IMPORT_MANAGER_DB_KEY", "")
		t.Setenv("IMPORT_MANAGER_KEYRING_FILE", keyring)

		ks := appcrypto.NewWinCredKeyStoreForDatabase(dbPath)
		got, err := ks.GetOrCreateDatabaseKey()
		if !errors.Is(err, appcrypto.ErrDatabaseKeyMissing) {
			t.Fatalf("expected ErrDatabaseKeyMissing, got key=%q err=%v", got, err)
		}
		if !strings.Contains(err.Error(), "ImportIMKey") || !strings.Contains(err.Error(), "backup") {
			t.Fatalf("expected error explaining ImportIMKey/backup recovery, got: %v", err)
		}
		if _, secErr := ks.GetSecret(dbKeyAccount); !errors.Is(secErr, appcrypto.ErrSecretNotFound) {
			t.Fatalf("expected no key written on refusal, got err=%v", secErr)
		}
	})

	t.Run("refuses to overwrite empty blob when database already exists", func(t *testing.T) {
		for _, rawJSON := range []string{
			`{"ImportManager_DatabaseKey_v1": ""}`,
			`{"ImportManager_DatabaseKey_v1": "   \n\t  "}`,
		} {
			tmp := t.TempDir()
			keyring := filepath.Join(tmp, "keyring.json")
			dbPath := filepath.Join(tmp, "import_manager.db")
			if err := os.WriteFile(dbPath, []byte("existing-encrypted-db"), 0o600); err != nil {
				t.Fatalf("write db placeholder: %v", err)
			}
			if err := os.WriteFile(keyring, []byte(rawJSON), 0o600); err != nil {
				t.Fatalf("write keyring: %v", err)
			}

			t.Setenv("IMPORT_MANAGER_DB_KEY", "")
			t.Setenv("IMPORT_MANAGER_KEYRING_FILE", keyring)

			ks := appcrypto.NewWinCredKeyStoreForDatabase(dbPath)
			got, err := ks.GetOrCreateDatabaseKey()
			if !errors.Is(err, appcrypto.ErrDatabaseKeyMissing) {
				t.Fatalf("expected ErrDatabaseKeyMissing for %s, got key=%q err=%v", rawJSON, got, err)
			}

			after, err := os.ReadFile(keyring)
			if err != nil {
				t.Fatalf("read keyring: %v", err)
			}
			if string(after) != rawJSON {
				t.Fatalf("expected empty credential entry untouched (%q), got %q", rawJSON, string(after))
			}
		}
	})
}
