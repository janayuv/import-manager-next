package bootstrap_test

import (
	"path/filepath"
	"testing"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/app/lifecycle"
	"github.com/janayuv/import-manager-next/backend/models"
)

func TestFullBootstrapAndShutdownWithSQLCipher(t *testing.T) {
	t.Setenv("IMPORT_MANAGER_DB_KEY", "bootstrap-test-secret-0123456789abcdef")
	dataDir := filepath.Join(t.TempDir(), "appdata")

	rt, err := bootstrap.Initialize(nil, dataDir)
	if err != nil {
		t.Fatalf("bootstrap.Initialize failed: %v", err)
	}
	coord := lifecycle.NewCoordinator(rt)
	defer coord.Close()

	if rt.MigrationResult.CurrentVersion != 46 || rt.MigrationResult.AppliedCount != 46 {
		t.Fatalf("unexpected migration result: %+v", rt.MigrationResult)
	}
	if rt.ShipmentWizard == nil {
		t.Fatalf("expected rt.ShipmentWizard to be initialized")
	}
	if rt.Tally == nil {
		t.Fatalf("expected rt.Tally to be initialized")
	}
	if !rt.Integrity.IntegrityOK || rt.Integrity.ForeignKeyErrors != 0 {
		t.Fatalf("unexpected integrity report: %+v", rt.Integrity)
	}
	if rt.Integrity.TableCount < 155 || rt.Integrity.ViewCount != 1 {
		t.Fatalf("unexpected schema counts: tables=%d views=%d", rt.Integrity.TableCount, rt.Integrity.ViewCount)
	}
	if !rt.Health.Encrypted || rt.Health.JournalMode != "wal" || !rt.Health.ForeignKeysOn {
		t.Fatalf("unexpected DB health: %+v", rt.Health)
	}

	if err := coord.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	// Second close must be idempotent.
	if err := coord.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}

func TestDisableSchedulerAndMobileSyncFlags(t *testing.T) {
	t.Setenv("IMPORT_MANAGER_DB_KEY", "bootstrap-test-secret-0123456789abcdef")
	t.Setenv("IMPORT_MANAGER_DISABLE_SCHEDULER", "1")
	t.Setenv("IMPORT_MANAGER_DISABLE_MOBILE_SYNC", "1")
	dataDir := filepath.Join(t.TempDir(), "appdata")

	// Seed mobile_sync.enabled = 'true' before Initialize to prove the flag suppresses Start().
	rt0, err := bootstrap.Initialize(nil, dataDir)
	if err != nil {
		t.Fatalf("initial bootstrap.Initialize failed: %v", err)
	}
	if _, err := rt0.DB.DB().Exec(`INSERT INTO app_settings (key, value, updated_at) VALUES ('mobile_sync.enabled', 'true', datetime('now', 'utc')) ON CONFLICT(key) DO UPDATE SET value = 'true'`); err != nil {
		t.Fatalf("seed mobile_sync.enabled: %v", err)
	}
	_ = lifecycle.NewCoordinator(rt0).Close()

	rt, err := bootstrap.Initialize(nil, dataDir)
	if err != nil {
		t.Fatalf("bootstrap.Initialize failed: %v", err)
	}
	coord := lifecycle.NewCoordinator(rt)
	defer coord.Close()

	if !rt.Config.DisableScheduler || !rt.Config.DisableMobileSync {
		t.Fatalf("expected Config.DisableScheduler=true and Config.DisableMobileSync=true, got %+v", rt.Config)
	}
	if rt.Scheduler.IsRunning() {
		t.Fatalf("expected Scheduler.IsRunning()=false when IMPORT_MANAGER_DISABLE_SCHEDULER=1")
	}
	info, err := rt.MobileSync.GetServerInfo()
	if err != nil {
		t.Fatalf("MobileSync.GetServerInfo failed: %v", err)
	}
	if info.IsRunning {
		t.Fatalf("expected MobileSync.IsRunning=false when IMPORT_MANAGER_DISABLE_MOBILE_SYNC=1")
	}
}

func TestBootstrapMountsPersistedActiveCompanyOnRestart(t *testing.T) {
	t.Setenv("IMPORT_MANAGER_DB_KEY", "bootstrap-company-secret-0123456789ab")
	t.Setenv("IMPORT_MANAGER_DISABLE_SCHEDULER", "1")
	t.Setenv("IMPORT_MANAGER_DISABLE_MOBILE_SYNC", "1")
	dataDir := filepath.Join(t.TempDir(), "appdata")

	rt1, err := bootstrap.Initialize(nil, dataDir)
	if err != nil {
		t.Fatalf("initial bootstrap.Initialize failed: %v", err)
	}
	if _, err := rt1.Security.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		_ = lifecycle.NewCoordinator(rt1).Close()
		t.Fatalf("admin setup failed: %v", err)
	}
	acme, err := rt1.Company.CreateCompany(models.CreateCompanyInput{
		Name:              "Acme Restart Co",
		ShortCode:         "ACME",
		SwitchImmediately: true,
	})
	if err != nil {
		_ = lifecycle.NewCoordinator(rt1).Close()
		t.Fatalf("CreateCompany ACME failed: %v", err)
	}
	acmeSup, err := rt1.Suppliers.Create(models.SupplierInput{
		SupplierName: "Acme Restart Supplier",
		Country:      "India",
		Email:        "restart@acme.in",
		IsActive:     true,
	})
	if err != nil {
		_ = lifecycle.NewCoordinator(rt1).Close()
		t.Fatalf("create supplier in ACME failed: %v", err)
	}
	if err := lifecycle.NewCoordinator(rt1).Close(); err != nil {
		t.Fatalf("close rt1 failed: %v", err)
	}

	// Restart bootstrap against the same dataDir
	rt2, err := bootstrap.Initialize(nil, dataDir)
	if err != nil {
		t.Fatalf("restart bootstrap.Initialize failed: %v", err)
	}
	defer func() { _ = lifecycle.NewCoordinator(rt2).Close() }()

	if filepath.Clean(rt2.Config.Paths.DatabasePath) != filepath.Clean(acme.DatabasePath) {
		t.Fatalf("expected DatabasePath=%s on restart, got %s", acme.DatabasePath, rt2.Config.Paths.DatabasePath)
	}
	active, err := rt2.Company.GetActiveCompany()
	if err != nil || active.ID != acme.ID || active.ShortCode != "ACME" {
		t.Fatalf("expected active company ACME (%s) on restart, got %+v (err=%v)", acme.ID, active, err)
	}
	if _, err := rt2.Security.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("authenticate on restarted ACME db failed: %v", err)
	}
	list, err := rt2.Suppliers.List(models.SupplierPageRequest{Page: 1, PageSize: 50})
	if err != nil || list.TotalCount != 1 || list.Items[0].ID != acmeSup.ID {
		t.Fatalf("expected ACME supplier %s on restart, got %+v (err=%v)", acmeSup.ID, list, err)
	}
}
