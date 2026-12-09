package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/janayuv/import-manager-next/backend/services/security"
)

func TestMarshalWailsErrorUnwrapsWrappedAuthError(t *testing.T) {
	wrapped := fmt.Errorf("wrap: %w", &security.AuthError{
		Code:    security.AuthErrorCode,
		Reason:  security.ReasonIdleTimeout,
		Message: "idle timeout exceeded",
	})

	raw := marshalWailsError(wrapped)
	if len(raw) == 0 {
		t.Fatalf("expected non-empty JSON bytes for wrapped AuthError")
	}

	var decoded struct {
		Code    string `json:"code"`
		Reason  string `json:"reason"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal marshaled error JSON: %v (raw=%s)", err, string(raw))
	}
	if decoded.Code != "UNAUTHENTICATED" || decoded.Reason != "IDLE_TIMEOUT" || decoded.Message != "idle timeout exceeded" {
		t.Fatalf("unexpected decoded payload: %+v", decoded)
	}

	if got := marshalWailsError(errors.New("plain error")); got != nil {
		t.Fatalf("expected nil for non-auth error, got %s", string(got))
	}
	if got := marshalWailsError(nil); got != nil {
		t.Fatalf("expected nil for nil error, got %s", string(got))
	}
}
