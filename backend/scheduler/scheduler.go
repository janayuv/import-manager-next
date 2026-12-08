package scheduler

import (
	"context"
	"sync"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/workflow"
)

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

// Scheduler manages periodic background operations (daily exception/incident ticks & scheduled backups) cleanly under RestoreControl.
type Scheduler struct {
	workflowSvc   *workflow.Service
	backupRunner  BackupRunner
	recycleRunner RecycleRunner
	gmailRunner   GmailSyncRunner
	restoreCtrl   *connection.RestoreControl
	interval      time.Duration

	mu      sync.Mutex
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	running bool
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
func New(workflowSvc *workflow.Service, backupRunner BackupRunner, restoreCtrl *connection.RestoreControl, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	return &Scheduler{
		workflowSvc:  workflowSvc,
		backupRunner: backupRunner,
		restoreCtrl:  restoreCtrl,
		interval:     interval,
	}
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
	if s.workflowSvc != nil {
		_ = s.workflowSvc.RunDailyOperationsTick("scheduler")
	}
	if ctx.Err() != nil {
		return
	}
	if s.backupRunner != nil {
		jobCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		_, _ = s.backupRunner.CheckAndRunDueSchedules(jobCtx)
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
		_ = rr.RunScheduledRetentionPurge(jobCtx)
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
		_ = gr.RunScheduledSync(jobCtx)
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
