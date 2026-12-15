package memory

import (
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/logging"
	"github.com/janayuv/import-manager-next/backend/windows"
)

// Default limits and thresholds.
const (
	DefaultMemoryLimitBytes = 512 * 1024 * 1024 // 512 MiB soft memory ceiling for desktop ERP
	DefaultIdleThreshold    = 3 * time.Minute
	DefaultMinTrimInterval  = 30 * time.Second
	DefaultWatchdogInterval = 20 * time.Second
)

// Config configures memory management behavior.
type Config struct {
	MemoryLimitBytes  int64         `json:"memoryLimitBytes"`
	AutoTrimEnabled   bool          `json:"autoTrimEnabled"`
	IdleTrimThreshold time.Duration `json:"idleTrimThreshold"`
	MinTrimInterval   time.Duration `json:"minTrimInterval"`
	WatchdogInterval  time.Duration `json:"watchdogInterval"`
}

// Stats provides comprehensive runtime and OS memory diagnostics.
type Stats struct {
	WorkingSetBytes     uint64                    `json:"workingSetBytes"`
	PeakWorkingSetBytes uint64                    `json:"peakWorkingSetBytes"`
	PrivateUsageBytes   uint64                    `json:"privateUsageBytes"`
	App                 windows.ProcessTreeMemory `json:"app"`
	HeapAlloc           uint64                    `json:"heapAlloc"`
	HeapSys             uint64                    `json:"heapSys"`
	HeapIdle            uint64                    `json:"heapIdle"`
	HeapInuse           uint64                    `json:"heapInuse"`
	HeapReleased        uint64                    `json:"heapReleased"`
	StackInuse          uint64                    `json:"stackInuse"`
	NumGC               uint32                    `json:"numGC"`
	LastGCTime          time.Time                 `json:"lastGCTime"`
	MemoryLimitBytes    int64                     `json:"memoryLimitBytes"`
	LastTrimTime        time.Time                 `json:"lastTrimTime"`
	LastTrimReclaimed   uint64                    `json:"lastTrimReclaimed"`
	LastTrimReason      string                    `json:"lastTrimReason"`
	AutoTrimEnabled     bool                      `json:"autoTrimEnabled"`
	IsIdle              bool                      `json:"isIdle"`
}

// TrimResult reports the memory savings after a trim operation.
type TrimResult struct {
	Reason              string `json:"reason"`
	WorkingSetBefore    uint64 `json:"workingSetBefore"`
	WorkingSetAfter     uint64 `json:"workingSetAfter"`
	PrivateBytesBefore  uint64 `json:"privateBytesBefore"`
	PrivateBytesAfter   uint64 `json:"privateBytesAfter"`
	HeapAllocBefore     uint64 `json:"heapAllocBefore"`
	HeapAllocAfter      uint64 `json:"heapAllocAfter"`
	WorkingSetReclaimed uint64 `json:"workingSetReclaimed"`
	PrivateReclaimed    uint64 `json:"privateReclaimed"`
	HeapReclaimed       uint64 `json:"heapReclaimed"`
	ReclaimedBytes      uint64 `json:"reclaimedBytes"`
	DurationMs          int64  `json:"durationMs"`
	Aggressive          bool   `json:"aggressive"`
}

// Manager orchestrates process, database, and runtime memory optimization.
type Manager struct {
	mu                sync.RWMutex
	trimMu            sync.Mutex // serializes manual and background trims
	db                *connection.Manager
	logger            *logging.Logger
	cfg               Config
	lastActivity      time.Time
	lastTrim          time.Time
	lastTrimReclaimed uint64
	lastTrimReason    string
	idleTrimDoneFor   time.Time
	stopCh            chan struct{}
	stopOnce          sync.Once
}

// NewManager creates an initialized memory manager.
func NewManager(db *connection.Manager, logger *logging.Logger, cfg Config) *Manager {
	if cfg.MemoryLimitBytes <= 0 {
		cfg.MemoryLimitBytes = DefaultMemoryLimitBytes
	}
	if cfg.IdleTrimThreshold <= 0 {
		cfg.IdleTrimThreshold = DefaultIdleThreshold
	}
	if cfg.MinTrimInterval <= 0 {
		cfg.MinTrimInterval = DefaultMinTrimInterval
	}
	if cfg.WatchdogInterval <= 0 {
		cfg.WatchdogInterval = DefaultWatchdogInterval
	}

	// Apply Go runtime soft memory limit
	debug.SetMemoryLimit(cfg.MemoryLimitBytes)

	mgr := &Manager{
		db:           db,
		logger:       logger,
		cfg:          cfg,
		lastActivity: time.Now(),
		stopCh:       make(chan struct{}),
	}

	// Start exactly one watchdog goroutine for the lifetime of the manager.
	go mgr.watchdog()

	return mgr
}

// SetDB rebinds the memory manager to an active database connection manager.
func (m *Manager) SetDB(db *connection.Manager) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.db = db
}

// Touch registers user or API activity, resetting the idle timer.
func (m *Manager) Touch() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastActivity = time.Now()
}

// GetStats compiles current operating system and Go runtime memory metrics.
func (m *Manager) GetStats() Stats {
	m.mu.RLock()
	lastAct := m.lastActivity
	lastTr := m.lastTrim
	lastRec := m.lastTrimReclaimed
	lastReason := m.lastTrimReason
	limit := m.cfg.MemoryLimitBytes
	autoTrim := m.cfg.AutoTrimEnabled
	idleThresh := m.cfg.IdleTrimThreshold
	m.mu.RUnlock()

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	osStats, _ := windows.GetOSMemoryStats()
	appTree, _ := windows.GetProcessTreeMemory()

	var lastGC time.Time
	if mem.LastGC > 0 {
		lastGC = time.Unix(0, int64(mem.LastGC))
	}

	isIdle := time.Since(lastAct) >= idleThresh

	return Stats{
		WorkingSetBytes:     osStats.WorkingSetBytes,
		PeakWorkingSetBytes: osStats.PeakWorkingSetBytes,
		PrivateUsageBytes:   osStats.PrivateUsageBytes,
		App:                 appTree,
		HeapAlloc:           mem.Alloc,
		HeapSys:             mem.HeapSys,
		HeapIdle:            mem.HeapIdle,
		HeapInuse:           mem.HeapInuse,
		HeapReleased:        mem.HeapReleased,
		StackInuse:          mem.StackInuse,
		NumGC:               mem.NumGC,
		LastGCTime:          lastGC,
		MemoryLimitBytes:    limit,
		LastTrimTime:        lastTr,
		LastTrimReclaimed:   lastRec,
		LastTrimReason:      lastReason,
		AutoTrimEnabled:     autoTrim,
		IsIdle:              isIdle,
	}
}

// ForceTrim executes a trim immediately: waits for any active trim and ignores MinTrimInterval.
func (m *Manager) ForceTrim(reason string, aggressive bool) TrimResult {
	m.trimMu.Lock()
	defer m.trimMu.Unlock()
	return m.doTrim(aggressive, reason)
}

// Trim executes manual database cache shrinking, Go runtime garbage collection,
// OS memory de-allocation, and optional Windows process working set trimming.
func (m *Manager) Trim(aggressive bool) (TrimResult, error) {
	return m.ForceTrim("manual", aggressive), nil
}

// AutoTrim executes a system-initiated trim (idle, minimise, low-memory, sleep).
// Rate-limited by MinTrimInterval even when aggressive, and skipped if another trim is running.
func (m *Manager) AutoTrim(reason string, aggressive bool) (TrimResult, bool) {
	m.mu.RLock()
	tooSoon := !m.lastTrim.IsZero() && time.Since(m.lastTrim) < m.cfg.MinTrimInterval
	m.mu.RUnlock()
	if tooSoon || !m.trimMu.TryLock() {
		return TrimResult{}, false
	}
	defer m.trimMu.Unlock()
	return m.doTrim(aggressive, reason), true
}

func (m *Manager) doTrim(aggressive bool, reason string) TrimResult {
	m.mu.Lock()
	m.lastTrim = time.Now()
	db := m.db
	m.mu.Unlock()

	startTime := time.Now()

	// Initial measurements
	var initialMem runtime.MemStats
	runtime.ReadMemStats(&initialMem)
	initialOS, _ := windows.GetOSMemoryStats()

	// 1. Release SQLite in-memory page cache & checkpoint WAL
	if db != nil {
		_ = db.ShrinkMemory()
		if aggressive {
			_ = db.CheckpointWAL()
		}
	}

	// 2. Invoke Go runtime garbage collector
	runtime.GC()

	// 3. Return unmapped physical pages to the OS
	debug.FreeOSMemory()

	// 4. On Windows, empty or trim the process working set
	if aggressive {
		_ = windows.TrimProcessWorkingSet()
	}

	// Post-trim measurements
	var finalMem runtime.MemStats
	runtime.ReadMemStats(&finalMem)
	finalOS, _ := windows.GetOSMemoryStats()

	res := TrimResult{
		Reason:              reason,
		WorkingSetBefore:    initialOS.WorkingSetBytes,
		WorkingSetAfter:     finalOS.WorkingSetBytes,
		PrivateBytesBefore:  initialOS.PrivateUsageBytes,
		PrivateBytesAfter:   finalOS.PrivateUsageBytes,
		HeapAllocBefore:     initialMem.Alloc,
		HeapAllocAfter:      finalMem.Alloc,
		WorkingSetReclaimed: subOrZero(initialOS.WorkingSetBytes, finalOS.WorkingSetBytes),
		PrivateReclaimed:    subOrZero(initialOS.PrivateUsageBytes, finalOS.PrivateUsageBytes),
		HeapReclaimed:       subOrZero(initialMem.Alloc, finalMem.Alloc),
		DurationMs:          time.Since(startTime).Milliseconds(),
		Aggressive:          aggressive,
	}
	res.ReclaimedBytes = res.WorkingSetReclaimed

	m.mu.Lock()
	m.lastTrimReclaimed = res.ReclaimedBytes
	m.lastTrimReason = reason
	m.mu.Unlock()

	if m.logger != nil {
		m.logger.Info("memory trim executed",
			"reason", reason,
			"aggressive", aggressive,
			"durationMs", res.DurationMs,
			"wsBefore", res.WorkingSetBefore,
			"wsAfter", res.WorkingSetAfter,
			"privateBefore", res.PrivateBytesBefore,
			"privateAfter", res.PrivateBytesAfter,
			"heapBefore", res.HeapAllocBefore,
			"heapAfter", res.HeapAllocAfter,
			"reclaimed", res.ReclaimedBytes,
		)
	}

	return res
}

func subOrZero(a, b uint64) uint64 {
	if a > b {
		return a - b
	}
	return 0
}

// SetMemoryLimit adjusts the Go runtime soft memory limit dynamically.
func (m *Manager) SetMemoryLimit(limitBytes int64) {
	if limitBytes <= 0 {
		limitBytes = DefaultMemoryLimitBytes
	}
	m.mu.Lock()
	m.cfg.MemoryLimitBytes = limitBytes
	m.mu.Unlock()
	debug.SetMemoryLimit(limitBytes)
}

// SetAutoTrim enables or disables automatic idle background memory optimization.
func (m *Manager) SetAutoTrim(enabled bool) {
	m.mu.Lock()
	m.cfg.AutoTrimEnabled = enabled
	m.mu.Unlock()
}

// watchdog runs a single background monitor that triggers non-aggressive memory trimming once per idle period.
func (m *Manager) watchdog() {
	m.mu.RLock()
	interval := m.cfg.WatchdogInterval
	m.mu.RUnlock()
	if interval <= 0 {
		interval = DefaultWatchdogInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.mu.RLock()
			enabled := m.cfg.AutoTrimEnabled
			lastAct := m.lastActivity
			idleThreshold := m.cfg.IdleTrimThreshold
			doneFor := m.idleTrimDoneFor
			m.mu.RUnlock()

			if !enabled || time.Since(lastAct) < idleThreshold || doneFor.Equal(lastAct) {
				continue
			}
			// Idle trim is non-aggressive (no EmptyWorkingSet) to avoid page-fault latency on return.
			if _, ran := m.AutoTrim("idle", false); ran {
				m.mu.Lock()
				m.idleTrimDoneFor = lastAct
				m.mu.Unlock()
			}
		}
	}
}

// Close gracefully stops the memory watchdog routine.
func (m *Manager) Close() error {
	m.stopOnce.Do(func() {
		close(m.stopCh)
	})
	return nil
}
