package ai

import (
	"encoding/json"
	"testing"
)

func TestExtractJSONPayloadRepairsControlCharsAndTrailingCommas(t *testing.T) {
	t.Run("escapes raw newlines carriage returns and tabs inside strings", func(t *testing.T) {
		raw := "Here is the digest:\n```json\n{\n  \"title\": \"Daily Brief\",\n  \"summary\": \"Line 1\nLine 2\r\nLine\t3\",\n  \"bullets\": [\n    \"Item A\ncontinued\",\n    \"Item B\",\n  ],\n  \"focusAction\": \"Push 27 BOEs\",\n}\n```\nNote: {ignore this trailing brace}"
		cleaned := extractJSONPayload(raw)

		var out struct {
			Title       string   `json:"title"`
			Summary     string   `json:"summary"`
			Bullets     []string `json:"bullets"`
			FocusAction string   `json:"focusAction"`
		}
		if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
			t.Fatalf("expected repaired JSON to unmarshal, got err=%v\ncleaned=%s", err, cleaned)
		}
		if out.Title != "Daily Brief" || out.Summary != "Line 1\nLine 2\r\nLine\t3" {
			t.Fatalf("unexpected title/summary: %+v", out)
		}
		if len(out.Bullets) != 2 || out.Bullets[0] != "Item A\ncontinued" || out.Bullets[1] != "Item B" {
			t.Fatalf("unexpected bullets: %+v", out.Bullets)
		}
		if out.FocusAction != "Push 27 BOEs" {
			t.Fatalf("unexpected focusAction: %q", out.FocusAction)
		}
	})

	t.Run("ignores trailing prose containing braces after balanced object", func(t *testing.T) {
		raw := `{"title":"OK","summary":"Clean","bullets":["a"],"focusAction":"b"} Extra note {not json}`
		cleaned := extractJSONPayload(raw)
		var out map[string]any
		if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
			t.Fatalf("expected balanced object only, got err=%v cleaned=%s", err, cleaned)
		}
		if out["title"] != "OK" {
			t.Fatalf("unexpected output: %+v", out)
		}
	})

	t.Run("leaves valid RFC 8259 JSON unchanged", func(t *testing.T) {
		valid := "{\n  \"title\": \"Valid\",\n  \"summary\": \"Line 1\\nLine 2\",\n  \"bullets\": [\"a\", \"b\"],\n  \"focusAction\": \"done\"\n}"
		cleaned := extractJSONPayload(valid)
		if cleaned != valid {
			t.Fatalf("expected valid JSON unchanged:\ngot:  %q\nwant: %q", cleaned, valid)
		}
	})
}
