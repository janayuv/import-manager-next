package ai

import (
	"regexp"
	"strings"
)

var (
	emailRegex = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
	gstinRegex = regexp.MustCompile(`\b[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]\b`)
	panRegex   = regexp.MustCompile(`\b[A-Z]{5}[0-9]{4}[A-Z]\b`)
	iecRegex   = regexp.MustCompile(`(?i)\b(IEC(?:\s*(?:NO|CODE|NUMBER|#|:))*\s*[:#\-]?\s*)([A-Z0-9]{10})\b`)
	phoneRegex = regexp.MustCompile(`(?:\+?\d{1,3}[\s\-]?)?(?:\(?\d{3,5}\)?[\s\-]?)?\d{6,10}`)
)

// RedactSensitiveText masks common Indian tax IDs, IEC codes, emails, and long phone/account numbers
// before sending text to external free-tier LLM providers.
func RedactSensitiveText(input string) string {
	out := strings.TrimSpace(input)
	if out == "" {
		return ""
	}
	out = emailRegex.ReplaceAllString(out, "[REDACTED_EMAIL]")
	out = gstinRegex.ReplaceAllString(out, "[REDACTED_GSTIN]")
	out = panRegex.ReplaceAllString(out, "[REDACTED_PAN]")
	out = iecRegex.ReplaceAllString(out, "${1}[REDACTED_IEC]")
	// Mask standalone long numeric sequences (10+ digits such as phone/bank account numbers)
	// while avoiding short invoice amounts, HSN codes (4-8 digits), or dates.
	out = phoneRegex.ReplaceAllStringFunc(out, func(match string) string {
		digits := 0
		for _, r := range match {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits >= 10 {
			return "[REDACTED_NUMBER]"
		}
		return match
	})
	return out
}

// MaskAPIKeyHint returns a non-secret display hint (e.g. "sk-or-••••1234") for UI status display.
func MaskAPIKeyHint(key string) string {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 8 {
		return "••••" + trimmed[max(0, len(trimmed)-2):]
	}
	prefix := ""
	if strings.HasPrefix(trimmed, "sk-or-") {
		prefix = "sk-or-"
	} else if len(trimmed) > 4 {
		prefix = trimmed[:3]
	}
	return prefix + "••••" + trimmed[len(trimmed)-4:]
}
