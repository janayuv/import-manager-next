package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/logging"
	"github.com/janayuv/import-manager-next/backend/models"
)

// WorkflowRunner abstracts internal workflow operations ticks (without exposing Wails IPC methods).
type WorkflowRunner interface {
	RunDailyOperationsTick(actor string) error
}

// ReadyForDeliveryRunner abstracts the daily 7-day BOE ready-for-delivery sweep.
type ReadyForDeliveryRunner interface {
	RunDailyReadyForDeliverySweep(ctx context.Context) error
}

// BackupRunner abstracts scheduled backup execution and retention pruning.
type BackupRunner interface {
	CheckAndRunDueSchedules(ctx context.Context) ([]models.BackupRecord, error)
}

// RecycleRunner abstracts automatic soft-delete retention cleanup when opted in.
type RecycleRunner interface {
	RunScheduledRetentionPurge(ctx context.Context) error
}

// GmailSyncRunner abstracts periodic Gmail AI Agent inbox polling.
type GmailSyncRunner interface {
	RunScheduledSync(ctx context.Context) error
}

// Scheduler manages periodic background operations (5-minute workflow/exception ticks, daily ready-for-delivery sweep, & scheduled backups) cleanly under RestoreControl.
type Scheduler struct {
	workflowRunner WorkflowRunner
	readyRunner    ReadyForDeliveryRunner
	backupRunner   BackupRunner
	recycleRunner  RecycleRunner
	gmailRunner    GmailSyncRunner
	restoreCtrl    *connection.RestoreControl
	logger         *logging.Logger
	interval       time.Duration

	mu      sync.Mutex
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	running bool
}

// SetLogger attaches a structured logger so background runner failures are recorded instead of discarded.
func (s *Scheduler) SetLogger(l *logging.Logger) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logger = l
}

// SetReadyForDeliveryRunner attaches the daily shipment ready-for-delivery sweep runner.
func (s *Scheduler) SetReadyForDeliveryRunner(r ReadyForDeliveryRunner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readyRunner = r
}

// SetRecycleRunner attaches an optional Recycle Bin retention runner to the scheduler.
func (s *Scheduler) SetRecycleRunner(r RecycleRunner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recycleRunner = r
}

// SetGmailRunner attaches an optional Gmail AI Agent sync runner to the scheduler.
func (s *Scheduler) SetGmailRunner(r GmailSyncRunner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gmailRunner = r
}

// New constructs a Scheduler with a default 5-minute tick interval when interval <= 0.
func New(workflowRunner WorkflowRunner, backupRunner BackupRunner, restoreCtrl *connection.RestoreControl, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	return &Scheduler{
		workflowRunner: workflowRunner,
		backupRunner:   backupRunner,
		restoreCtrl:    restoreCtrl,
		interval:       interval,
	}
}

func (s *Scheduler) logJobError(job string, err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	l := s.logger
	s.mu.Unlock()
	if l != nil {
		l.Error("scheduler job failed", "job", job, "error", err)
		return
	}
	slog.Error("scheduler job failed", "job", job, "error", err)
}

// Start launches the scheduler goroutine idempotently and catches up on missed schedules immediately.
func (s *Scheduler) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.running = true

	// Immediate startup catch-up execution (e.g. computer was switched off)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.RunOnce(ctx)
	}()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.RunOnce(ctx)
			}
		}
	}()
}

// RunOnce executes one scheduler cycle if RestoreControl is not locked, deriving all job timeouts from ctx.
func (s *Scheduler) RunOnce(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	if s.restoreCtrl != nil && s.restoreCtrl.IsRestoring() {
		return
	}
	if s.workflowRunner != nil {
		if err := s.workflowRunner.RunDailyOperationsTick("scheduler"); err != nil {
			s.logJobError("workflow_daily_operations_tick", err)
		}
	}
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	rfd := s.readyRunner
	s.mu.Unlock()
	if rfd != nil {
		jobCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if err := rfd.RunDailyReadyForDeliverySweep(jobCtx); err != nil {
			s.logJobError("ready_for_delivery_sweep", err)
		}
		cancel()
	}
	if ctx.Err() != nil {
		return
	}
	if s.backupRunner != nil {
		jobCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		if _, err := s.backupRunner.CheckAndRunDueSchedules(jobCtx); err != nil {
			s.logJobError("scheduled_backup", err)
		}
		cancel()
	}
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	rr := s.recycleRunner
	s.mu.Unlock()
	if rr != nil {
		jobCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if err := rr.RunScheduledRetentionPurge(jobCtx); err != nil {
			s.logJobError("recycle_retention_purge", err)
		}
		cancel()
	}
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	gr := s.gmailRunner
	s.mu.Unlock()
	if gr != nil {
		jobCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		if err := gr.RunScheduledSync(jobCtx); err != nil {
			s.logJobError("gmail_scheduled_sync", err)
		}
		cancel()
	}
}

// Stop cancels the scheduler loop and waits for its goroutine to exit cleanly before returning.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	wasRunning := s.running
	s.running = false
	s.cancel = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if wasRunning {
		s.wg.Wait()
	}
}

// IsRunning reports whether the background scheduler goroutine is currently active.
func (s *Scheduler) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}
