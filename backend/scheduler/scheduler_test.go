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
	sched := scheduler.New(rt.Workflow, rt.Backup, rt.RestoreControl, 50*time.Millisecond)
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
	if err := rt.Workflow.RunDailyOperationsTick("test"); err != nil {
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
