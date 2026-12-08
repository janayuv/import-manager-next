package crypto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	TOTPPeriodSeconds = 30
	TOTPDigits        = 6
	TOTPSecretBytes   = 20 // 160-bit standard RFC 6238 secret -> 32 Base32 chars
	TOTPSkewSteps     = 1  // ±1 step (±30s, 90s total window)
	RecoveryCodeCount = 8
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// RecoveryCodeEntry stores a salted SHA-256 hash and one-time usage state for a backup recovery code.
type RecoveryCodeEntry struct {
	ID     string `json:"id"`
	Salt   string `json:"salt"`
	Hash   string `json:"hash"`
	Used   bool   `json:"used"`
	UsedAt string `json:"usedAt,omitempty"`
}

// GenerateTOTPSecret generates a cryptographically random 160-bit Base32 secret (without padding).
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, TOTPSecretBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate TOTP secret: %w", err)
	}
	return base32NoPad.EncodeToString(buf), nil
}

// BuildOTPAuthURI formats an otpauth://totp/... URI compatible with Google Authenticator and standard TOTP apps.
func BuildOTPAuthURI(issuer, account, secret string) string {
	cleanIssuer := strings.TrimSpace(issuer)
	if cleanIssuer == "" {
		cleanIssuer = "Import Manager"
	}
	cleanAccount := strings.TrimSpace(account)
	if cleanAccount == "" {
		cleanAccount = "admin"
	}
	cleanSecret := normalizeBase32(secret)

	label := url.PathEscape(cleanIssuer + ":" + cleanAccount)
	q := url.Values{}
	q.Set("secret", cleanSecret)
	q.Set("issuer", cleanIssuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprintf("%d", TOTPDigits))
	q.Set("period", fmt.Sprintf("%d", TOTPPeriodSeconds))

	return "otpauth://totp/" + label + "?" + q.Encode()
}

// GenerateTOTPCode computes the 6-digit RFC 6238 TOTP code for secret at timestamp at.
func GenerateTOTPCode(secret string, at time.Time) (string, error) {
	key, err := decodeBase32Secret(secret)
	if err != nil {
		return "", err
	}
	step := at.UTC().Unix() / TOTPPeriodSeconds
	return hotpCode(key, step), nil
}

// VerifyTOTPCode validates a 6-digit code against secret within ±TOTPSkewSteps of at,
// rejecting any step <= lastUsedStep to prevent replay within the same time window.
func VerifyTOTPCode(secret, code string, at time.Time, lastUsedStep int64) (bool, int64, error) {
	key, err := decodeBase32Secret(secret)
	if err != nil {
		return false, 0, err
	}
	cleanCode := strings.TrimSpace(code)
	if len(cleanCode) != TOTPDigits {
		return false, 0, nil
	}
	for _, r := range cleanCode {
		if r < '0' || r > '9' {
			return false, 0, nil
		}
	}

	currentStep := at.UTC().Unix() / TOTPPeriodSeconds
	for delta := int64(-TOTPSkewSteps); delta <= TOTPSkewSteps; delta++ {
		candidateStep := currentStep + delta
		if candidateStep < 0 || candidateStep <= lastUsedStep {
			continue
		}
		expected := hotpCode(key, candidateStep)
		if subtle.ConstantTimeCompare([]byte(cleanCode), []byte(expected)) == 1 {
			return true, candidateStep, nil
		}
	}
	return false, 0, nil
}

// GenerateRecoveryCodes creates count 12-character Base32 recovery codes (XXXX-XXXX-XXXX, 60-bit entropy)
// along with salted SHA-256 storage entries.
func GenerateRecoveryCodes(count int) ([]string, []RecoveryCodeEntry, error) {
	if count <= 0 {
		count = RecoveryCodeCount
	}
	plain := make([]string, 0, count)
	entries := make([]RecoveryCodeEntry, 0, count)

	for i := 0; i < count; i++ {
		// 8 bytes = 64 bits -> first 12 Base32 chars = 60 bits of entropy
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, fmt.Errorf("generate recovery code: %w", err)
		}
		encoded := base32NoPad.EncodeToString(raw)[:12]
		formatted := encoded[0:4] + "-" + encoded[4:8] + "-" + encoded[8:12]

		saltBytes := make([]byte, 16)
		if _, err := rand.Read(saltBytes); err != nil {
			return nil, nil, fmt.Errorf("generate recovery salt: %w", err)
		}
		salt := hex.EncodeToString(saltBytes)
		hash := hashRecoveryCode(salt, encoded)

		plain = append(plain, formatted)
		entries = append(entries, RecoveryCodeEntry{
			ID:   fmt.Sprintf("rc_%02d", i+1),
			Salt: salt,
			Hash: hash,
		})
	}
	return plain, entries, nil
}

// VerifyAndConsumeRecoveryCode checks candidate against unused entries using constant-time comparison.
// If matched, returns a copied slice with the matched entry marked Used=true and matched=true.
func VerifyAndConsumeRecoveryCode(entries []RecoveryCodeEntry, candidate string, at time.Time) ([]RecoveryCodeEntry, bool) {
	norm := normalizeRecoveryCode(candidate)
	if len(norm) < 8 {
		return nil, false
	}

	matchedIdx := -1
	for i := range entries {
		if entries[i].Used {
			continue
		}
		expectedBytes, err := hex.DecodeString(entries[i].Hash)
		if err != nil {
			continue
		}
		actualHex := hashRecoveryCode(entries[i].Salt, norm)
		actualBytes, err := hex.DecodeString(actualHex)
		if err != nil {
			continue
		}
		if subtle.ConstantTimeCompare(actualBytes, expectedBytes) == 1 && matchedIdx == -1 {
			matchedIdx = i
		}
	}
	if matchedIdx == -1 {
		return nil, false
	}

	updated := make([]RecoveryCodeEntry, len(entries))
	copy(updated, entries)
	updated[matchedIdx].Used = true
	updated[matchedIdx].UsedAt = at.UTC().Format(time.RFC3339)
	return updated, true
}

func normalizeBase32(secret string) string {
	clean := strings.ToUpper(strings.TrimSpace(secret))
	clean = strings.ReplaceAll(clean, " ", "")
	clean = strings.ReplaceAll(clean, "-", "")
	clean = strings.TrimRight(clean, "=")
	return clean
}

func decodeBase32Secret(secret string) ([]byte, error) {
	clean := normalizeBase32(secret)
	if clean == "" {
		return nil, errors.New("TOTP secret is empty")
	}
	key, err := base32NoPad.DecodeString(clean)
	if err != nil {
		return nil, fmt.Errorf("decode TOTP secret: %w", err)
	}
	return key, nil
}

func hotpCode(key []byte, counter int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter))

	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])

	otp := bin % 1_000_000
	return fmt.Sprintf("%06d", otp)
}

func normalizeRecoveryCode(code string) string {
	clean := strings.ToUpper(strings.TrimSpace(code))
	clean = strings.ReplaceAll(clean, "-", "")
	clean = strings.ReplaceAll(clean, " ", "")
	return clean
}

func hashRecoveryCode(salt, normalizedCode string) string {
	sum := sha256.Sum256([]byte(salt + ":" + normalizedCode))
	return hex.EncodeToString(sum[:])
}
