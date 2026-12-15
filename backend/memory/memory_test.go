package memory_test

import (
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/memory"
)

func TestMemoryManagerLifecycleAndTrim(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mem_test.db")
	key := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	dbMgr, err := connection.OpenEncrypted(dbPath, key)
	if err != nil {
		t.Fatalf("OpenEncrypted failed: %v", err)
	}
	defer dbMgr.Close()

	cfg := memory.Config{
		MemoryLimitBytes:  256 * 1024 * 1024,
		AutoTrimEnabled:   false,
		IdleTrimThreshold: 100 * time.Millisecond,
		MinTrimInterval:   10 * time.Millisecond,
	}

	mgr := memory.NewManager(dbMgr, nil, cfg)
	defer mgr.Close()

	stats := mgr.GetStats()
	if stats.MemoryLimitBytes != 256*1024*1024 {
		t.Fatalf("expected MemoryLimitBytes=256MB, got %d", stats.MemoryLimitBytes)
	}

	// Allocate temporary memory to simulate workload
	sink := make([][]byte, 20)
	for i := range sink {
		sink[i] = make([]byte, 1024*1024) // 20 MB total
	}
	sink = nil
	_ = sink

	// Test light trim
	resLight, err := mgr.Trim(false)
	if err != nil {
		t.Fatalf("Trim(false) failed: %v", err)
	}
	if resLight.Aggressive {
		t.Fatalf("expected light trim, got aggressive")
	}

	time.Sleep(15 * time.Millisecond)

	// Test aggressive trim
	resAggressive, err := mgr.Trim(true)
	if err != nil {
		t.Fatalf("Trim(true) failed: %v", err)
	}
	if !resAggressive.Aggressive {
		t.Fatalf("expected aggressive trim")
	}

	mgr.Touch()
	statsAfter := mgr.GetStats()
	if statsAfter.LastTrimTime.IsZero() {
		t.Fatalf("expected LastTrimTime to be set")
	}

	mgr.SetMemoryLimit(512 * 1024 * 1024)
	if mgr.GetStats().MemoryLimitBytes != 512*1024*1024 {
		t.Fatalf("expected updated memory limit")
	}
}

func TestMemoryManagerAutoTrimWatchdog(t *testing.T) {
	cfg := memory.Config{
		MemoryLimitBytes:  128 * 1024 * 1024,
		AutoTrimEnabled:   true,
		IdleTrimThreshold: 50 * time.Millisecond,
		MinTrimInterval:   10 * time.Millisecond,
	}

	mgr := memory.NewManager(nil, nil, cfg)
	defer mgr.Close()

	mgr.Touch()
	stats := mgr.GetStats()
	if !stats.AutoTrimEnabled {
		t.Fatalf("expected AutoTrimEnabled to be true")
	}

	mgr.SetAutoTrim(false)
	if mgr.GetStats().AutoTrimEnabled {
		t.Fatalf("expected AutoTrimEnabled to be false after toggle")
	}
}

func TestSetAutoTrimDoesNotLeakGoroutines(t *testing.T) {
	mgr := memory.NewManager(nil, nil, memory.Config{AutoTrimEnabled: true})
	defer mgr.Close()

	time.Sleep(20 * time.Millisecond)
	base := runtime.NumGoroutine()
	for i := 0; i < 50; i++ {
		mgr.SetAutoTrim(false)
		mgr.SetAutoTrim(true)
	}
	time.Sleep(20 * time.Millisecond)
	if got := runtime.NumGoroutine(); got > base+1 {
		t.Fatalf("goroutines grew from %d to %d", base, got)
	}
}

func TestGetStatsDoesNotResetIdleTimer(t *testing.T) {
	mgr := memory.NewManager(nil, nil, memory.Config{
		AutoTrimEnabled:   false,
		IdleTrimThreshold: 50 * time.Millisecond,
	})
	defer mgr.Close()

	deadline := time.Now().Add(85 * time.Millisecond)
	for time.Now().Before(deadline) {
		_ = mgr.GetStats()
		time.Sleep(15 * time.Millisecond)
	}
	stats := mgr.GetStats()
	if !stats.IsIdle {
		t.Fatalf("expected IsIdle=true after polling GetStats past IdleTrimThreshold")
	}
	if runtime.GOOS == "windows" && stats.App.ProcessCount < 1 {
		t.Fatalf("expected App.ProcessCount >= 1 on Windows, got %+v", stats.App)
	}
}

func TestAutoTrimRateLimitAndReason(t *testing.T) {
	mgr := memory.NewManager(nil, nil, memory.Config{
		AutoTrimEnabled: false,
		MinTrimInterval: time.Hour,
	})
	defer mgr.Close()

	res, ran := mgr.AutoTrim("minimise", true)
	if !ran {
		t.Fatalf("expected first AutoTrim to run")
	}
	if res.Reason != "minimise" {
		t.Fatalf("expected Reason=minimise, got %q", res.Reason)
	}

	if _, ran2 := mgr.AutoTrim("minimise", true); ran2 {
		t.Fatalf("expected second AutoTrim within MinTrimInterval to be skipped")
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	mgr := memory.NewManager(nil, nil, memory.Config{AutoTrimEnabled: true})
	if err := mgr.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}

func TestForceTrimIgnoresMinTrimInterval(t *testing.T) {
	mgr := memory.NewManager(nil, nil, memory.Config{
		AutoTrimEnabled: false,
		MinTrimInterval: time.Hour,
	})
	defer mgr.Close()

	res1, ran := mgr.AutoTrim("minimise", true)
	if !ran || res1.Reason != "minimise" {
		t.Fatalf("expected initial AutoTrim to run with reason=minimise, got ran=%v reason=%q", ran, res1.Reason)
	}

	res2 := mgr.ForceTrim("sleep", true)
	if res2.Reason != "sleep" {
		t.Fatalf("expected ForceTrim to bypass MinTrimInterval and return reason=sleep, got %q", res2.Reason)
	}
	if got := mgr.GetStats().LastTrimReason; got != "sleep" {
		t.Fatalf("expected LastTrimReason=sleep, got %q", got)
	}
}

func TestWatchdogFiresOncePerIdlePeriod(t *testing.T) {
	mgr := memory.NewManager(nil, nil, memory.Config{
		AutoTrimEnabled:   true,
		IdleTrimThreshold: 30 * time.Millisecond,
		WatchdogInterval:  10 * time.Millisecond,
		MinTrimInterval:   1 * time.Millisecond,
	})
	defer mgr.Close()

	// Wait for the first idle trim to fire.
	deadline := time.Now().Add(500 * time.Millisecond)
	var firstTrim time.Time
	for time.Now().Before(deadline) {
		st := mgr.GetStats()
		if !st.LastTrimTime.IsZero() && st.LastTrimReason == "idle" {
			firstTrim = st.LastTrimTime
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if firstTrim.IsZero() {
		t.Fatalf("expected idle watchdog trim to fire within 500ms, got %+v", mgr.GetStats())
	}

	// Sleeping further without activity must NOT re-trigger idle trim.
	time.Sleep(100 * time.Millisecond)
	if got := mgr.GetStats().LastTrimTime; !got.Equal(firstTrim) {
		t.Fatalf("expected idle trim once per idle period (%v), but ran again at %v", firstTrim, got)
	}

	// Simulate real user activity, then wait for a second idle period.
	mgr.Touch()
	deadline2 := time.Now().Add(500 * time.Millisecond)
	var secondTrim time.Time
	for time.Now().Before(deadline2) {
		st := mgr.GetStats()
		if st.LastTrimTime.After(firstTrim) && st.LastTrimReason == "idle" {
			secondTrim = st.LastTrimTime
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if secondTrim.IsZero() {
		t.Fatalf("expected idle trim to fire again after Touch() and new idle period")
	}
}
