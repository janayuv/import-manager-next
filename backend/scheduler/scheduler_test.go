package scheduler_test

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/scheduler"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
)

type mockGmailRunner struct {
	calls atomic.Int32
}

func (m *mockGmailRunner) RunScheduledSync(_ context.Context) error {
	m.calls.Add(1)
	return nil
}

func TestSchedulerRestoreLockAndCleanShutdown(t *testing.T) {
	t.Setenv("IMPORT_MANAGER_DB_KEY", "sched-test-key-0123456789abcdef012")
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring.json"))
	t.Setenv("IMPORT_MANAGER_RECOVERY", "1")
	dir := filepath.Join(t.TempDir(), "appdata")

	rt, err := bootstrap.Initialize([]string{"--recovery-mode"}, dir)
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	t.Cleanup(func() { _ = rt.Shutdown() })

	_, _ = rt.DB.DB().Exec(`DELETE FROM workflow_failure_forecast`)

	// Lock RestoreControl -> RunOnce must safely skip without writing forecasts
	rt.RestoreControl.SetRestoring(true, "unit test restore")
	sched := scheduler.New(rt.WorkflowRunner, rt.Backup, rt.RestoreControl, 50*time.Millisecond)
	gmailRunner := &mockGmailRunner{}
	sched.SetGmailRunner(gmailRunner)
	sched.RunOnce(context.Background())

	if gmailRunner.calls.Load() != 0 {
		t.Fatalf("expected GmailSyncRunner to skip under RestoreControl lock, got %d calls", gmailRunner.calls.Load())
	}

	var countLocked int
	_ = rt.DB.DB().QueryRow(`SELECT COUNT(*) FROM workflow_failure_forecast`).Scan(&countLocked)
	if countLocked != 0 {
		t.Fatalf("expected scheduler RunOnce to skip under RestoreControl lock, got %d forecasts", countLocked)
	}

	// Unlock RestoreControl -> RunOnce must run cleanly
	rt.RestoreControl.SetRestoring(false, "")
	if err := rt.WorkflowRunner.RunDailyOperationsTick("test"); err != nil {
		t.Fatalf("RunDailyOperationsTick failed: %v", err)
	}
	sched.RunOnce(context.Background())
	if gmailRunner.calls.Load() != 1 {
		t.Fatalf("expected GmailSyncRunner to execute once when unlocked, got %d calls", gmailRunner.calls.Load())
	}
	var countUnlocked int
	_ = rt.DB.DB().QueryRow(`SELECT COUNT(*) FROM workflow_failure_forecast`).Scan(&countUnlocked)
	if countUnlocked == 0 {
		t.Fatalf("expected scheduler RunOnce to produce forecast when unlocked")
	}

	sched.Start()
	time.Sleep(80 * time.Millisecond)
	sched.Stop()
	// Calling Stop twice must be safe and idempotent
	sched.Stop()
}

type blockingBackupRunner struct {
	started   chan struct{}
	cancelled atomic.Bool
}

func (b *blockingBackupRunner) CheckAndRunDueSchedules(ctx context.Context) ([]models.BackupRecord, error) {
	select {
	case <-b.started:
	default:
		close(b.started)
	}
	<-ctx.Done()
	b.cancelled.Store(true)
	return nil, ctx.Err()
}

func TestSchedulerStopCancelsAndWaitsForCatchupRun(t *testing.T) {
	runner := &blockingBackupRunner{started: make(chan struct{})}
	sched := scheduler.New(nil, runner, nil, time.Hour)

	sched.Start()
	select {
	case <-runner.started:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected startup catch-up RunOnce to start promptly")
	}

	done := make(chan struct{})
	go func() {
		sched.Stop()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected Stop() to cancel catch-up ctx and wait for completion")
	}
	if !runner.cancelled.Load() {
		t.Fatalf("expected catch-up runner context to be cancelled on Stop()")
	}
}

func TestSchedulerRunsExceptionScanAutoResolveEveryTickAndReadyForDeliveryOnceDaily(t *testing.T) {
	t.Setenv("IMPORT_MANAGER_DB_KEY", "sched-5m-test-key-0123456789abcdef")
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring.json"))
	t.Setenv("IMPORT_MANAGER_RECOVERY", "1")
	dir := filepath.Join(t.TempDir(), "appdata")

	rt, err := bootstrap.Initialize([]string{"--recovery-mode"}, dir)
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	t.Cleanup(func() { _ = rt.Shutdown() })
	db := rt.DB.DB()

	// Seed recent execution of daily jobs (5 minutes ago) so automation_cycle is NOT due for ~24h
	recentTS := time.Now().UTC().Add(-5 * time.Minute).Format("2006-01-02 15:04:05")
	for _, jobID := range []string{"maintenance_cleanup", "automation_cycle", "cost_metrics_aggregation", "deployment_safety_checks", "risk_evaluation"} {
		if _, err := db.Exec(
			`INSERT INTO workflow_job_execution_log (execution_id, job_id, started_at, completed_at, status, records_processed, execution_time_ms, retry_count)
			 VALUES (?, ?, ?, ?, 'COMPLETED', 0, 10, 0)`,
			"exec-recent-"+jobID, jobID, recentTS, recentTS,
		); err != nil {
			t.Fatalf("seed recent execution %s: %v", jobID, err)
		}
	}

	// Seed 2 shipments:
	// 1) shp-tick-1: overdue ETA -> should be detected and then auto-resolved on the 5-minute tick once delivered
	// 2) shp-rfd-1: customs-clearance with paid BOE > 7 days old -> should become ready-dly once per day via scheduler
	oldDate := time.Now().UTC().AddDate(0, 0, -10).Format("2006-01-02")
	_, _ = db.Exec(`INSERT INTO suppliers (id, supplier_name, short_name, country, email, is_active) VALUES ('sup-tick-1', 'Tick Sup', 'TS', 'IN', 'tick@example.com', 1)`)
	_, _ = db.Exec(
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, eta, status)
		 VALUES
		   ('shp-tick-1', 'sup-tick-1', 'INV-TICK-1', ?, 'Parts', 1000, 'USD', 'CIF', 'SEA', 'FCL', ?, 'in-transit'),
		   ('shp-rfd-1', 'sup-tick-1', 'INV-RFD-1', ?, 'Parts', 2000, 'USD', 'CIF', 'SEA', 'FCL', '2099-01-01', 'customs-clearance')`,
		oldDate, oldDate, oldDate,
	)
	_, _ = db.Exec(
		`INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid, boe_stage)
		 VALUES ('BOE-RFD-1', 'BE-RFD-1', ?, 'INMAA4', 100000, 15000, 15000, 'FINAL_COPY')`,
		oldDate,
	)
	_, _ = db.Exec(
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		 VALUES ('BOEC-RFD-1', 'shp-rfd-1', 'BOE-RFD-1', 'Tick Sup', 'INV-RFD-1', 'Reconciled', '{}', '[]', '{}')`,
	)

	sched := scheduler.New(rt.WorkflowRunner, rt.Backup, rt.RestoreControl, 5*time.Minute)
	sched.SetLogger(rt.Logger)
	sched.SetReadyForDeliveryRunner(shipment.NewReadyForDeliveryRunner(rt.Shipments, rt.RestoreControl, rt.Logger))

	// Tick 1 (5-minute tick, automation_cycle NOT due): detects OVERDUE_ETA & promotes shp-rfd-1 to ready-dly with audit + updated_at
	sched.RunOnce(context.Background())

	var exStatus string
	if err := db.QueryRow(`SELECT status FROM exception_cases WHERE entity_id = 'shp-tick-1' AND exception_type = 'OVERDUE_ETA'`).Scan(&exStatus); err != nil || exStatus != "OPEN" {
		t.Fatalf("expected 5m tick to create OPEN OVERDUE_ETA even when daily cycle not due, got status=%q err=%v", exStatus, err)
	}

	var rfdStatus, rfdUpdatedAt string
	if err := db.QueryRow(`SELECT status, COALESCE(updated_at, '') FROM shipments WHERE id = 'shp-rfd-1'`).Scan(&rfdStatus, &rfdUpdatedAt); err != nil {
		t.Fatalf("query shp-rfd-1: %v", err)
	}
	if rfdStatus != "ready-dly" || rfdUpdatedAt == "" {
		t.Fatalf("expected scheduler daily sweep to set ready-dly and updated_at, got status=%q updated_at=%q", rfdStatus, rfdUpdatedAt)
	}
	var auditCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'shipments' AND row_id = 'shp-rfd-1' AND action = 'UPDATE' AND user_id = 'scheduler'`).Scan(&auditCount)
	if auditCount != 1 {
		t.Fatalf("expected 1 audit_logs entry for shp-rfd-1 changed by scheduler, got %d", auditCount)
	}

	// Mark shp-tick-1 delivered -> next 5-minute tick MUST auto-resolve OVERDUE_ETA without waiting 24h!
	if _, err := db.Exec(`UPDATE shipments SET status = 'delivered' WHERE id = 'shp-tick-1'`); err != nil {
		t.Fatalf("mark delivered: %v", err)
	}
	// Reset shp-rfd-1 back to customs-clearance artificially: since ready-for-delivery already ran today, second tick MUST NOT re-sweep it today
	if _, err := db.Exec(`UPDATE shipments SET status = 'customs-clearance' WHERE id = 'shp-rfd-1'`); err != nil {
		t.Fatalf("reset shp-rfd-1: %v", err)
	}

	sched.RunOnce(context.Background())

	_ = db.QueryRow(`SELECT status FROM exception_cases WHERE entity_id = 'shp-tick-1' AND exception_type = 'OVERDUE_ETA'`).Scan(&exStatus)
	if exStatus != "RESOLVED" {
		t.Fatalf("expected 5m tick to auto-resolve OVERDUE_ETA on delivered shipment, got %q", exStatus)
	}
	_ = db.QueryRow(`SELECT status FROM shipments WHERE id = 'shp-rfd-1'`).Scan(&rfdStatus)
	if rfdStatus != "customs-clearance" {
		t.Fatalf("expected ready-for-delivery sweep NOT to run twice on the same IST day, got status=%q", rfdStatus)
	}
}
