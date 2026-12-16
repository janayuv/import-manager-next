package security_test

import (
	"testing"

	"github.com/janayuv/import-manager-next/backend/services/security"
)

func TestPermTallyPushRBAC(t *testing.T) {
	if security.PermTallyPush != "tally.push" {
		t.Fatalf("expected PermTallyPush == %q, got %q", "tally.push", security.PermTallyPush)
	}

	found := false
	for _, p := range security.AllPermissions {
		if p == security.PermTallyPush {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected PermTallyPush (%q) to be present in AllPermissions", security.PermTallyPush)
	}

	if norm, ok := security.NormalizePermission("tally.push"); !ok || norm != security.PermTallyPush {
		t.Fatalf("expected NormalizePermission(\"tally.push\") -> (%q, true), got (%q, %v)", security.PermTallyPush, norm, ok)
	}

	if !security.RoleHasPermission(security.RoleAdministrator, security.PermTallyPush) {
		t.Fatalf("expected RoleAdministrator to have PermTallyPush")
	}
	if !security.RoleHasPermission(security.RoleManager, security.PermTallyPush) {
		t.Fatalf("expected RoleManager to have PermTallyPush")
	}
	if security.RoleHasPermission(security.RoleOperator, security.PermTallyPush) {
		t.Fatalf("expected RoleOperator NOT to have PermTallyPush")
	}
	if security.RoleHasPermission(security.RoleViewer, security.PermTallyPush) {
		t.Fatalf("expected RoleViewer NOT to have PermTallyPush")
	}
}
