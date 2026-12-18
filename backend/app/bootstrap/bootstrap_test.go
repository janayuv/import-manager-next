package bootstrap_test

import (
	"path/filepath"
	"testing"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/app/lifecycle"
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

	if rt.MigrationResult.CurrentVersion != 34 || rt.MigrationResult.AppliedCount != 34 {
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
