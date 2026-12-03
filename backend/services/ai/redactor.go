package ai

import (
	"regexp"
	"strings"
)

var (
	emailRegex          = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
	gstinRegex          = regexp.MustCompile(`\b[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]\b`)
	panRegex            = regexp.MustCompile(`\b[A-Z]{5}[0-9]{4}[A-Z]\b`)
	iecRegex            = regexp.MustCompile(`(?i)\b(IEC(?:\s*(?:NO|CODE|NUMBER|#|:))*\s*[:#\-]?\s*)([A-Z0-9]{10})\b`)
	phoneRegex          = regexp.MustCompile(`(?:\+?\d{1,3}[\s\-]?)?(?:\(?\d{3,5}\)?[\s\-]?)?\d{6,10}`)
	labeledPhoneRegex   = regexp.MustCompile(`(?i)\b((?:tele?phone|phone|ph|tel|mobile|mob|cell|fax|whatsapp|contact(?:[ \t]*(?:no\.?|num|number))?)[ \t]*(?:no\.?|num|number|#|:)?[ \t]*[:\-]?[ \t]*)(\+?\d[\d \t\-().]{5,}\d(?:[ \t]*/[ \t]*\+?\d[\d \t\-().]{5,}\d)?)`)
	labeledAccountRegex = regexp.MustCompile(`(?i)\b((?:bank[ \t]+)?(?:a/c|acct|account)(?:[ \t]*(?:no\.?|num|number|#))?[ \t]*[:#\-]?[ \t]*)([A-Z0-9][A-Z0-9\-]{5,}|\d+(?:[ \t\-]\d+)+)\b`)
	intlPhoneRegex      = regexp.MustCompile(`(?m)(^|[ \t(\[,;:])(\+\d{1,3}[ \t\-]\(?\d[\d \t\-().]{6,}\d)`)
)

func countDigits(s string) int {
	digits := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	return digits
}

func replaceCaptureGroup2(re *regexp.Regexp, input string, minDigits int, placeholder string) string {
	matches := re.FindAllStringSubmatchIndex(input, -1)
	if len(matches) == 0 {
		return input
	}
	var b strings.Builder
	b.Grow(len(input))
	last := 0
	for _, idx := range matches {
		if len(idx) < 6 || idx[4] < 0 || idx[5] < 0 {
			continue
		}
		target := input[idx[4]:idx[5]]
		if countDigits(target) < minDigits {
			continue
		}
		b.WriteString(input[last:idx[4]])
		b.WriteString(placeholder)
		last = idx[5]
	}
	b.WriteString(input[last:])
	return b.String()
}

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
		if countDigits(match) >= 10 {
			return "[REDACTED_NUMBER]"
		}
		return match
	})
	return out
}

// RedactLogisticsPII masks Indian tax IDs (GSTIN/PAN/IEC), emails, and explicitly labeled
// phone/fax/account numbers while preserving shipping references such as BL/AWB numbers,
// ISO container numbers, invoice numbers, and part numbers.
func RedactLogisticsPII(input string) string {
	out := strings.TrimSpace(input)
	if out == "" {
		return ""
	}
	out = emailRegex.ReplaceAllString(out, "[REDACTED_EMAIL]")
	out = gstinRegex.ReplaceAllString(out, "[REDACTED_GSTIN]")
	out = panRegex.ReplaceAllString(out, "[REDACTED_PAN]")
	out = iecRegex.ReplaceAllString(out, "${1}[REDACTED_IEC]")
	out = replaceCaptureGroup2(labeledPhoneRegex, out, 7, "[REDACTED_PHONE]")
	out = replaceCaptureGroup2(labeledAccountRegex, out, 6, "[REDACTED_ACCOUNT]")
	out = replaceCaptureGroup2(intlPhoneRegex, out, 8, "[REDACTED_PHONE]")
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
