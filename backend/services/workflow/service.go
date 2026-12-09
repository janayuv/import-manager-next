package workflow

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"sync"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

// Service orchestrates ERP exception workflows, automation rule promotion/canary,
// background job telemetry, incident correlation/suppression/forecasts, error memory, and diagnostics.
type Service struct {
	db          *sql.DB
	security    *security.Service
	audit       *audit.Service
	restoreCtrl *connection.RestoreControl
	exportsDir  string
	logsDir     string
	appVersion  string

	runningMu   sync.Mutex
	runningJobs map[string]bool
}

// NewService constructs a Workflow & Observability Service instance.
func NewService(
	db *sql.DB,
	sec *security.Service,
	aud *audit.Service,
	restoreCtrl *connection.RestoreControl,
	exportsDir string,
	logsDir string,
	appVersion string,
) *Service {
	return &Service{
		db:          db,
		security:    sec,
		audit:       aud,
		restoreCtrl: restoreCtrl,
		exportsDir:  exportsDir,
		logsDir:     logsDir,
		appVersion:  appVersion,
		runningJobs: make(map[string]bool),
	}
}

func (s *Service) acquireJobLock(jobID string) (func(), bool) {
	s.runningMu.Lock()
	if s.runningJobs == nil {
		s.runningJobs = make(map[string]bool)
	}
	if s.runningJobs[jobID] {
		s.runningMu.Unlock()
		return nil, false
	}
	s.runningJobs[jobID] = true
	s.runningMu.Unlock()

	return func() {
		s.runningMu.Lock()
		delete(s.runningJobs, jobID)
		s.runningMu.Unlock()
	}, true
}

func (s *Service) setDB(db *sql.DB) {
	s.db = db
}

// InternalRunner exposes internal scheduler, scan, and DB-rebinding operations
// without registering them on the Wails-bound *Service.
type InternalRunner struct {
	svc *Service
}

// NewInternalRunner constructs an InternalRunner backed by svc.
func NewInternalRunner(svc *Service) *InternalRunner {
	return &InternalRunner{svc: svc}
}

// SetDB rebinds the underlying workflow service to an active database handle.
func (r *InternalRunner) SetDB(db *sql.DB) {
	if r != nil && r.svc != nil {
		r.svc.setDB(db)
	}
}

// RunDailyOperationsTick executes timeout recovery, due scheduled jobs, 5-minute exception/auto-resolve pass, and observability.
func (r *InternalRunner) RunDailyOperationsTick(actor string) error {
	if r == nil || r.svc == nil {
		return nil
	}
	return r.svc.runDailyOperationsTick(actor)
}

// RunExceptionScanInternal executes the exception detector + SLA escalation pass without Wails exposure.
func (r *InternalRunner) RunExceptionScanInternal(ctx context.Context, actor string) (models.ExceptionDetectionResult, error) {
	if r == nil || r.svc == nil {
		return models.ExceptionDetectionResult{}, nil
	}
	return r.svc.runExceptionScanInternal(ctx, actor)
}

// RunExceptionScanAndAutoResolve runs the exception scan and evaluates enabled AUTO_RESOLVE rules.
func (r *InternalRunner) RunExceptionScanAndAutoResolve(ctx context.Context, actor string) (models.ExceptionDetectionResult, int, error) {
	if r == nil || r.svc == nil {
		return models.ExceptionDetectionResult{}, 0, nil
	}
	return r.svc.runExceptionScanAndAutoResolve(ctx, actor)
}

func istLocation() *time.Location {
	return time.FixedZone("IST", 19800)
}

func istDateBounds(now time.Time) (string, string) {
	istNow := now.In(istLocation())
	todayStr := istNow.Format("2006-01-02")
	sevenDaysAgoStr := istNow.AddDate(0, 0, -7).Format("2006-01-02")
	return todayStr, sevenDaysAgoStr
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}
