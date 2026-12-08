package crypto

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestGenerateAndVerifyTOTP_SkewAndReplay(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret failed: %v", err)
	}
	if len(secret) != 32 {
		t.Fatalf("expected 32-char Base32 secret (160 bits), got %d (%q)", len(secret), secret)
	}

	baseTime := time.Date(2026, 12, 8, 12, 0, 15, 0, time.UTC)
	code, err := GenerateTOTPCode(secret, baseTime)
	if err != nil {
		t.Fatalf("GenerateTOTPCode failed: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", code)
	}

	// Exact window
	matched, step, err := VerifyTOTPCode(secret, code, baseTime, 0)
	if err != nil || !matched {
		t.Fatalf("expected exact step verification to succeed, matched=%v err=%v", matched, err)
	}

	// Replay on same step (lastUsedStep == step) must fail
	matchedReplay, _, err := VerifyTOTPCode(secret, code, baseTime, step)
	if err != nil || matchedReplay {
		t.Fatalf("expected replay on step %d to be rejected, matched=%v err=%v", step, matchedReplay, err)
	}

	// -30s and +30s clock skew (±1 step) must succeed when not previously used
	for _, offset := range []time.Duration{-30 * time.Second, 30 * time.Second} {
		m, _, vErr := VerifyTOTPCode(secret, code, baseTime.Add(offset), 0)
		if vErr != nil || !m {
			t.Fatalf("expected ±1 step skew (%v) to verify, matched=%v err=%v", offset, m, vErr)
		}
	}

	// ±60s (±2 steps) must fail
	for _, offset := range []time.Duration{-60 * time.Second, 60 * time.Second} {
		m, _, vErr := VerifyTOTPCode(secret, code, baseTime.Add(offset), 0)
		if vErr != nil {
			t.Fatalf("unexpected error at offset %v: %v", offset, vErr)
		}
		if m {
			t.Fatalf("expected ±2 step skew (%v) to be rejected", offset)
		}
	}

	// Wrong code must fail
	if m, _, err := VerifyTOTPCode(secret, "000000", baseTime, 0); err == nil && m && code != "000000" {
		t.Fatalf("expected wrong code to fail")
	}
}

func TestBuildOTPAuthURI(t *testing.T) {
	uri := BuildOTPAuthURI("Import Manager", "admin", "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP")
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse otpauth URI: %v", err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" {
		t.Fatalf("unexpected scheme/host: %s", uri)
	}
	if !strings.Contains(u.Path, "Import Manager:admin") {
		t.Fatalf("unexpected label path: %q", u.Path)
	}
	q := u.Query()
	if q.Get("secret") != "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP" ||
		q.Get("issuer") != "Import Manager" ||
		q.Get("algorithm") != "SHA1" ||
		q.Get("digits") != "6" ||
		q.Get("period") != "30" {
		t.Fatalf("unexpected otpauth query params: %v", q)
	}
}

func TestRecoveryCodesGenerationAndOneTimeConsumption(t *testing.T) {
	plain, entries, err := GenerateRecoveryCodes(8)
	if err != nil {
		t.Fatalf("GenerateRecoveryCodes failed: %v", err)
	}
	if len(plain) != 8 || len(entries) != 8 {
		t.Fatalf("expected 8 recovery codes, got plain=%d entries=%d", len(plain), len(entries))
	}
	for i, c := range plain {
		parts := strings.Split(c, "-")
		if len(parts) != 3 || len(parts[0]) != 4 || len(parts[1]) != 4 || len(parts[2]) != 4 {
			t.Fatalf("code[%d] = %q does not match XXXX-XXXX-XXXX format", i, c)
		}
	}

	now := time.Date(2026, 12, 8, 12, 5, 0, 0, time.UTC)
	// Match lowercase and without hyphens
	candidate := strings.ToLower(strings.ReplaceAll(plain[2], "-", ""))
	updated, matched := VerifyAndConsumeRecoveryCode(entries, candidate, now)
	if !matched {
		t.Fatalf("expected recovery code %q to match", candidate)
	}
	if !updated[2].Used || updated[2].UsedAt == "" {
		t.Fatalf("expected matched entry to be marked Used with UsedAt")
	}
	// Original slice must not be mutated in place
	if entries[2].Used {
		t.Fatalf("expected input entries slice not to be mutated in place")
	}

	// Reusing the consumed code must fail
	if _, matchedAgain := VerifyAndConsumeRecoveryCode(updated, plain[2], now.Add(time.Minute)); matchedAgain {
		t.Fatalf("expected consumed recovery code to be rejected on reuse")
	}
}
