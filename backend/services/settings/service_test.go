package settings_test

import (
	"path/filepath"
	"testing"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/settings"
)

func TestDefaultProfileIncludesCBICRatesAndReconciledBOE(t *testing.T) {
	p := settings.DefaultProfile()

	expectedModules := []string{
		"shipment",
		"transitTracker",
		"invoice",
		"purchaseOrders",
		"payments",
		"advanceRecon",
		"boe",
		"boeSummary",
		"supplier",
		"itemMaster",
		"expenses",
		"expenseReports",
		"cbicRates",
		"reconciledBoe",
		"landedCost",
		"partPeriodAnalysis",
		"operationsCenter",
	}

	for _, modKey := range expectedModules {
		mod, ok := p.Modules[modKey]
		if !ok {
			t.Fatalf("expected module %q in DefaultProfile, but was missing", modKey)
		}
		if mod.ItemsPerPage != 10 {
			t.Errorf("expected module %q itemsPerPage=10, got %d", modKey, mod.ItemsPerPage)
		}
		if mod.DecimalPrecision != 2 {
			t.Errorf("expected module %q decimalPrecision=2, got %d", modKey, mod.DecimalPrecision)
		}
	}

	if p.Notifications == nil {
		t.Fatalf("expected DefaultProfile().Notifications to be populated")
	}
	if p.Notifications.Position != "top-right" {
		t.Errorf("expected default notification position top-right, got %q", p.Notifications.Position)
	}
	if !p.Notifications.ShowProgressBar {
		t.Errorf("expected default ShowProgressBar=true")
	}
	if p.Notifications.MutedCategories == nil || len(p.Notifications.MutedCategories) != 0 {
		t.Errorf("expected empty non-nil MutedCategories, got %#v", p.Notifications.MutedCategories)
	}
}

func TestEnforceInvariantsPopulatesMissingCBICRatesAndReconciledBOE(t *testing.T) {
	p := settings.DefaultProfile()
	delete(p.Modules, "cbicRates")
	delete(p.Modules, "reconciledBoe")
	delete(p.Modules, "transitTracker")
	delete(p.Modules, "purchaseOrders")
	delete(p.Modules, "payments")
	delete(p.Modules, "advanceRecon")
	delete(p.Modules, "landedCost")
	delete(p.Modules, "partPeriodAnalysis")
	delete(p.Modules, "expenseReports")
	delete(p.Modules, "operationsCenter")
	p.Notifications = &models.NotificationPreferences{
		Position:        "invalid-corner",
		QuietMode:       true,
		SoundEnabled:    true,
		ShowProgressBar: false,
		CompactMode:     true,
		MutedCategories: []string{"tally", "unknown_cat", "tally", "backup"},
	}

	// Verify SaveProfile/GetProfile normalizes via enforceInvariants and preserves nil Notifications
	t.Setenv("IMPORT_MANAGER_DB_KEY", "settings-test-secret-0123456789ab")
	rt, err := bootstrap.Initialize(nil, filepath.Join(t.TempDir(), "appdata"))
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	t.Cleanup(func() { _ = rt.Shutdown() })
	if _, err := rt.Security.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup failed: %v", err)
	}

	saved, err := rt.Settings.SaveProfile(p)
	if err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}
	for _, key := range []string{"cbicRates", "reconciledBoe", "transitTracker", "purchaseOrders", "payments", "advanceRecon", "landedCost", "partPeriodAnalysis", "expenseReports", "operationsCenter"} {
		if _, ok := saved.Modules[key]; !ok {
			t.Errorf("enforceInvariants failed to populate missing %s", key)
		}
	}
	if saved.Notifications == nil {
		t.Fatalf("expected Notifications to be non-nil after SaveProfile")
	}
	if saved.Notifications.Position != "top-right" {
		t.Errorf("expected invalid position to fall back to top-right, got %q", saved.Notifications.Position)
	}
	if len(saved.Notifications.MutedCategories) != 2 || saved.Notifications.MutedCategories[0] != "tally" || saved.Notifications.MutedCategories[1] != "backup" {
		t.Errorf("expected sanitized muted categories [tally backup], got %#v", saved.Notifications.MutedCategories)
	}

	// Subsequent SaveProfile omitting Notifications (nil) must preserve previously saved Notifications
	withoutNotif := saved
	withoutNotif.Notifications = nil
	withoutNotif.Theme = "steel"
	saved2, err := rt.Settings.SaveProfile(withoutNotif)
	if err != nil {
		t.Fatalf("second SaveProfile failed: %v", err)
	}
	if saved2.Notifications == nil || !saved2.Notifications.QuietMode || !saved2.Notifications.SoundEnabled || !saved2.Notifications.CompactMode {
		t.Fatalf("expected existing Notifications to be preserved when omitted, got %+v", saved2.Notifications)
	}
	if len(saved2.Notifications.MutedCategories) != 2 {
		t.Fatalf("expected preserved MutedCategories [tally backup], got %#v", saved2.Notifications.MutedCategories)
	}

	loaded, err := rt.Settings.GetProfile()
	if err != nil {
		t.Fatalf("GetProfile failed: %v", err)
	}
	if loaded.Theme != "steel" || loaded.Notifications == nil || !loaded.Notifications.QuietMode {
		t.Fatalf("unexpected reloaded profile: %+v", loaded)
	}
}
