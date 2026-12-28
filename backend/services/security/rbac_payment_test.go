package security_test

import (
	"testing"

	"github.com/janayuv/import-manager-next/backend/services/security"
)

func TestPermPaymentApproveRBAC(t *testing.T) {
	if security.PermPaymentApprove != "payment.approve" {
		t.Fatalf("expected PermPaymentApprove == %q, got %q", "payment.approve", security.PermPaymentApprove)
	}

	found := false
	for _, p := range security.AllPermissions {
		if p == security.PermPaymentApprove {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected PermPaymentApprove (%q) to be present in AllPermissions", security.PermPaymentApprove)
	}

	if norm, ok := security.NormalizePermission("payment.approve"); !ok || norm != security.PermPaymentApprove {
		t.Fatalf("expected NormalizePermission(\"payment.approve\") -> (%q, true), got (%q, %v)", security.PermPaymentApprove, norm, ok)
	}

	if !security.RoleHasPermission(security.RoleAdministrator, security.PermPaymentApprove) {
		t.Fatalf("expected RoleAdministrator to have PermPaymentApprove")
	}
	if !security.RoleHasPermission(security.RoleManager, security.PermPaymentApprove) {
		t.Fatalf("expected RoleManager to have PermPaymentApprove")
	}
	if security.RoleHasPermission(security.RoleOperator, security.PermPaymentApprove) {
		t.Fatalf("expected RoleOperator NOT to have PermPaymentApprove")
	}
	if security.RoleHasPermission(security.RoleViewer, security.PermPaymentApprove) {
		t.Fatalf("expected RoleViewer NOT to have PermPaymentApprove")
	}
}
