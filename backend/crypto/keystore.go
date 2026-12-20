package crypto

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/danieljoos/wincred"
)

const (
	CredentialServiceName         = "ImportManager"
	dbKeyAccountName              = "ImportManager_DatabaseKey_v1"
	BackupPassphraseAccount       = "ImportManager_BackupPassphrase_v1"
	GoogleDriveTokensAccount      = "ImportManager_GoogleDriveTokens_v1"
	GoogleDriveOAuthClientAccount = "ImportManager_GoogleDriveOAuthClient_v1"
	GmailOAuthClientAccountPrefix = "ImportManager_GmailOAuthClient_v1_"
	GmailOAuthTokensAccountPrefix = "ImportManager_GmailOAuthTokens_v1_"
	OpenRouterAPIKeyAccount       = "ImportManager_OpenRouterApiKey_v1"
	OpenAIAPIKeyAccount           = "ImportManager_OpenAIApiKey_v1"
	GoogleGeminiAPIKeyAccount     = "ImportManager_GoogleGeminiApiKey_v1"
	DeepSeekAPIKeyAccount         = "ImportManager_DeepSeekApiKey_v1"
	AnthropicAPIKeyAccount        = "ImportManager_AnthropicApiKey_v1"
	LocalAIAPIKeyAccount          = "ImportManager_LocalAIApiKey_v1"
)

// ErrSecretNotFound is returned when a named secret is not present in the credential store.
var ErrSecretNotFound = errors.New("secret not found")

// ErrDatabaseKeyMissing is returned when an existing database is found on disk without a stored key.
var ErrDatabaseKeyMissing = errors.New("database encryption key missing or empty")

// KeyStore abstracts retrieval and persistence of the local database encryption key.
type KeyStore interface {
	GetOrCreateDatabaseKey() (string, error)
}

// SecretStore abstracts named secret persistence (Windows Credential Manager in production,
// or an isolated JSON keyring file during tests when IMPORT_MANAGER_KEYRING_FILE is set).
type SecretStore interface {
	GetSecret(account string) (string, error)
	SetSecret(account, secret string) error
	DeleteSecret(account string) error
}

// WinCredKeyStore uses Windows Credential Manager to protect keys and OAuth tokens.
type WinCredKeyStore struct {
	Service      string
	Account      string
	DatabasePath string
	mu           sync.Mutex
}

// NewWinCredKeyStore returns the default Windows Credential Manager store.
func NewWinCredKeyStore() *WinCredKeyStore {
	return &WinCredKeyStore{
		Service: CredentialServiceName,
		Account: dbKeyAccountName,
	}
}

// NewWinCredKeyStoreForDatabase returns a Credential Manager store bound to databasePath
// so GetOrCreateDatabaseKey never generates a fresh key when an encrypted database already exists.
func NewWinCredKeyStoreForDatabase(databasePath string) *WinCredKeyStore {
	return &WinCredKeyStore{
		Service:      CredentialServiceName,
		Account:      dbKeyAccountName,
		DatabasePath: strings.TrimSpace(databasePath),
	}
}

func targetName(service, account string) string {
	return service + "/" + account
}

// GetSecret reads a named secret from the credential store.
func (s *WinCredKeyStore) GetSecret(account string) (string, error) {
	account = strings.TrimSpace(account)
	if account == "" {
		return "", errors.New("credential account name is required")
	}
	if keyringFile := getTestKeyringFile(); keyringFile != "" {
		return s.getSecretFile(keyringFile, account)
	}
	target := targetName(s.Service, account)
	cred, err := wincred.GetGenericCredential(target)
	if err != nil {
		if errors.Is(err, wincred.ErrElementNotFound) {
			return "", ErrSecretNotFound
		}
		return "", fmt.Errorf("read credential %s: %w", target, err)
	}
	val := strings.TrimSpace(string(cred.CredentialBlob))
	if val == "" {
		return "", ErrSecretNotFound
	}
	return val, nil
}

// SetSecret writes a named secret into the credential store.
func (s *WinCredKeyStore) SetSecret(account, secret string) error {
	account = strings.TrimSpace(account)
	if account == "" {
		return errors.New("credential account name is required")
	}
	if secret == "" {
		return errors.New("secret value cannot be empty")
	}
	if keyringFile := getTestKeyringFile(); keyringFile != "" {
		return s.setSecretFile(keyringFile, account, secret)
	}
	target := targetName(s.Service, account)
	gen := wincred.NewGenericCredential(target)
	gen.UserName = account
	gen.CredentialBlob = []byte(secret)
	gen.Persist = wincred.PersistLocalMachine
	if err := gen.Write(); err != nil {
		return fmt.Errorf("store credential %s: %w", target, err)
	}
	return nil
}

// DeleteSecret removes a named secret from the credential store (idempotent if absent).
func (s *WinCredKeyStore) DeleteSecret(account string) error {
	account = strings.TrimSpace(account)
	if account == "" {
		return errors.New("credential account name is required")
	}
	if keyringFile := getTestKeyringFile(); keyringFile != "" {
		return s.deleteSecretFile(keyringFile, account)
	}
	target := targetName(s.Service, account)
	cred, err := wincred.GetGenericCredential(target)
	if err != nil {
		if errors.Is(err, wincred.ErrElementNotFound) {
			return nil
		}
		return fmt.Errorf("lookup credential %s: %w", target, err)
	}
	if err := cred.Delete(); err != nil && !errors.Is(err, wincred.ErrElementNotFound) {
		return fmt.Errorf("delete credential %s: %w", target, err)
	}
	return nil
}

// GetOrCreateDatabaseKey reads the persisted 256-bit hex key from Windows Credential Manager,
// creating and storing a new cryptographically random key on first run when no database exists yet.
// If DatabasePath already exists on disk and the stored key is missing or empty, it refuses to
// generate a new key so the caller can restore the key or recover from an encrypted backup.
func (s *WinCredKeyStore) GetOrCreateDatabaseKey() (string, error) {
	if envKey := strings.TrimSpace(os.Getenv("IMPORT_MANAGER_DB_KEY")); envKey != "" {
		return envKey, nil
	}

	if existing, err := s.GetSecret(s.Account); err == nil && existing != "" {
		return existing, nil
	} else if err != nil && !errors.Is(err, ErrSecretNotFound) {
		return "", err
	}

	if dbPath := strings.TrimSpace(s.DatabasePath); dbPath != "" {
		info, statErr := os.Stat(dbPath)
		if statErr == nil && !info.IsDir() {
			return "", fmt.Errorf(
				"%w: existing database %s found without an encryption key in Credential Manager (%s); "+
					"refusing to generate a new key because it cannot decrypt existing data. "+
					"Restore the Windows Credential Manager entry, set IMPORT_MANAGER_DB_KEY, or restore from an encrypted backup using ImportIMKey",
				ErrDatabaseKeyMissing, dbPath, targetName(s.Service, s.Account),
			)
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("inspect database %s before key creation: %w", dbPath, statErr)
		}
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate random database key: %w", err)
	}
	newKey := hex.EncodeToString(raw)

	if err := s.SetSecret(s.Account, newKey); err != nil {
		return "", fmt.Errorf("store database key: %w", err)
	}
	return newKey, nil
}
