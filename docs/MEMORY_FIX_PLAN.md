# Memory Manager — Review & Fix Plan

Scope: `backend/memory/memory.go`, `backend/windows/memory_windows.go` (+ `memory_other.go`),
`backend/services/memory/service.go`, `app.go`, `main.go`,
`frontend/src/pages/admin/SystemToolsPage.tsx`, `frontend/src/services/app-service.ts`.

Verified against the code at commit `b119d4a` (v2.13.3).

---

## 0. Verdict on the earlier findings

| # | Finding | Status | Where |
|---|---------|--------|-------|
| F1 | UI shows only Go host process (10.6 MB) while PC Manager shows whole app (212.8 MB) — WebView2 child processes not counted | **Confirmed** | `memory_windows.go:47-72` uses `GetCurrentProcess()` only |
| F2 | 5 s polling calls `Touch()` → 3-min idle auto-trim never fires while System Tools is open | **Confirmed** | `services/memory/service.go:38`, `SystemToolsPage.tsx:29-35` |
| F3 | Data race: `m.lastActivity` read outside lock | **Confirmed** | `memory.go:284` |
| F4 | Duplicate watchdog goroutines when auto-trim toggled off → on | **Confirmed** (and worse: each duplicate calls `Trim(true)`, which bypasses the rate limit, so trims run twice) | `memory.go:252-262` |

## 0.1 Additional issues found

| # | Issue | Where | Impact |
|---|-------|-------|--------|
| N1 | Minimise / LowMemory / SystemWillSleep handlers call `rt.Memory.OptimizeMemory(true)` — the **permission-gated binding** | `main.go:169-185` | Before login, after session idle-timeout, or for a user without `admin.system_tools`/`data.write`, the trim silently fails (error discarded). When it does succeed, **every minimise writes a `memory.optimize` audit row** as that user. |
| N2 | Second data race: `m.db` read without lock in `Trim()` while `SetDB()` writes it under lock (company switch) | `memory.go:181` vs `memory.go:104-108` | Race detector hit during `SwitchDatabase` |
| N3 | No serialisation of trims; `aggressive=true` skips the rate limit | `memory.go:162-171` | Minimise + watchdog + button can run `EmptyWorkingSet` + WAL checkpoint concurrently; rapid minimise/restore repeats it every time |
| N4 | Idle auto-trim is **aggressive** and repeats every 5 min while idle (`time.Since(lastTrim) >= 5*time.Minute`) | `memory.go:282-286` | `EmptyWorkingSet` pages out *live* pages; they fault back when the user returns → sluggish first clicks. The "136 MB → 10.6 MB" drop is mostly cosmetic, not real savings. |
| N5 | `ReclaimedBytes` mixes units (working-set delta, else heap delta) | `memory.go:204-209` | Toast "Reclaimed X MB" is misleading |
| N6 | Auto-Trim tile is always green; minimise handler runs synchronously in the window-event callback | `SystemToolsPage.tsx` tile 4; `main.go:169` | Cosmetic; possible UI hitch on minimise |
| N7 | Polling keeps running when the window is hidden/minimised | `SystemToolsPage.tsx:29-35` | Wakes backend every 5 s for nothing |
| N8 | `GetCurrentProcess` via `NewProc` + `hProcess == 0` check is dead code (pseudo-handle is `-1`, never 0) | `memory_windows.go:48-51, 77-80` | Cleanup only — use `windows.CurrentProcess()` |

Not an issue: `PRAGMA shrink_memory` only hits one pooled connection, but the pool is `SetMaxOpenConns(1)`, so it's fine.

---

## 1. Backend — `backend/memory/memory.go`

### 1.1 Goals
- Exactly **one** watchdog goroutine for the lifetime of the manager.
- All shared fields read/written under `m.mu`.
- Trims are **serialised** (`trimMu`) and system-initiated trims are **rate-limited** even when aggressive.
- Idle trim runs **once per idle period**, non-aggressive.
- Reading stats never counts as user activity.

### 1.2 Struct changes

```go
type Manager struct {
	mu                sync.RWMutex
	trimMu            sync.Mutex // serialises Trim/AutoTrim
	db                *connection.Manager
	logger            *logging.Logger
	cfg               Config
	lastActivity      time.Time
	lastTrim          time.Time
	lastTrimReclaimed uint64
	idleTrimDoneFor   time.Time // lastActivity value for which the idle trim already ran
	stopCh            chan struct{}
	stopOnce          sync.Once
}
```
Remove the `stopped bool` field (replaced by `stopOnce`).

### 1.3 Watchdog: start once, never restart

```go
func NewManager(db *connection.Manager, logger *logging.Logger, cfg Config) *Manager {
	// ...defaults + debug.SetMemoryLimit unchanged...
	mgr := &Manager{db: db, logger: logger, cfg: cfg, lastActivity: time.Now(), stopCh: make(chan struct{})}
	go mgr.watchdog() // ALWAYS started; it checks cfg.AutoTrimEnabled each tick
	return mgr
}

func (m *Manager) SetAutoTrim(enabled bool) {
	m.mu.Lock()
	m.cfg.AutoTrimEnabled = enabled
	m.mu.Unlock()
	// no goroutine spawning here any more
}

func (m *Manager) watchdog() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.mu.RLock()
			enabled := m.cfg.AutoTrimEnabled
			lastAct := m.lastActivity
			threshold := m.cfg.IdleTrimThreshold
			doneFor := m.idleTrimDoneFor
			m.mu.RUnlock()

			if !enabled || time.Since(lastAct) < threshold || doneFor.Equal(lastAct) {
				continue
			}
			// Idle trim: NON-aggressive (GC + FreeOSMemory + SQLite shrink). No EmptyWorkingSet.
			if _, ran := m.AutoTrim("idle", false); ran {
				m.mu.Lock()
				m.idleTrimDoneFor = lastAct // if Touch() happened meanwhile, values differ → next idle period trims again
				m.mu.Unlock()
			}
		}
	}
}

func (m *Manager) Close() error {
	m.stopOnce.Do(func() { close(m.stopCh) })
	return nil
}
```
Delete `startWatchdog()` and the 5-minute repeat rule.

### 1.4 Split manual vs system trims

```go
// Trim is the manual "Optimize Memory Now" path. Not rate-limited, but serialised.
func (m *Manager) Trim(aggressive bool) (TrimResult, error) {
	m.trimMu.Lock()
	defer m.trimMu.Unlock()
	return m.doTrim(aggressive, "manual"), nil
}

// AutoTrim is for system-initiated trims (idle, minimise, low-memory, sleep).
// Rate-limited by MinTrimInterval even when aggressive; skipped if another trim is running.
// Needs no user session and writes no audit entry.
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
	db := m.db // snapshot under lock (fixes N2)
	m.mu.Unlock()

	start := time.Now()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	osBefore, _ := windows.GetOSMemoryStats()

	if db != nil {
		_ = db.ShrinkMemory()
		if aggressive {
			_ = db.CheckpointWAL()
		}
	}
	runtime.GC()
	debug.FreeOSMemory()
	if aggressive {
		_ = windows.TrimProcessWorkingSet()
	}

	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	osAfter, _ := windows.GetOSMemoryStats()

	res := TrimResult{
		Reason:             reason,
		Aggressive:         aggressive,
		WorkingSetBefore:   osBefore.WorkingSetBytes,
		WorkingSetAfter:    osAfter.WorkingSetBytes,
		PrivateBytesBefore: osBefore.PrivateUsageBytes,
		PrivateBytesAfter:  osAfter.PrivateUsageBytes,
		HeapAllocBefore:    before.Alloc,
		HeapAllocAfter:     after.Alloc,
		WorkingSetReclaimed: subOrZero(osBefore.WorkingSetBytes, osAfter.WorkingSetBytes),
		PrivateReclaimed:    subOrZero(osBefore.PrivateUsageBytes, osAfter.PrivateUsageBytes),
		HeapReclaimed:       subOrZero(before.Alloc, after.Alloc),
		DurationMs:          time.Since(start).Milliseconds(),
	}
	res.ReclaimedBytes = res.WorkingSetReclaimed // kept for backward compatibility

	m.mu.Lock()
	m.lastTrimReclaimed = res.ReclaimedBytes
	m.mu.Unlock()

	if m.logger != nil {
		m.logger.Info("memory trim executed", "reason", reason, "aggressive", aggressive,
			"durationMs", res.DurationMs, "wsBefore", res.WorkingSetBefore, "wsAfter", res.WorkingSetAfter,
			"privateBefore", res.PrivateBytesBefore, "privateAfter", res.PrivateBytesAfter)
	}
	return res
}

func subOrZero(a, b uint64) uint64 { if a > b { return a - b }; return 0 }
```

Add to `TrimResult`: `Reason string`, `PrivateBytesBefore/After`, `WorkingSetReclaimed`, `PrivateReclaimed`, `HeapReclaimed` (all with json tags in camelCase).

**Why private bytes matter:** `EmptyWorkingSet` lowers *working set* but not *private bytes (commit)*. Private bytes only drop when memory is really freed (`FreeOSMemory`, SQLite shrink). Show both so the UI is honest.

### 1.5 Stats
- `GetStats()` adds an `App ProcessTreeMemory \`json:"app"\`` field filled from `windows.GetProcessTreeMemory()` (section 2).
- Optionally add `LastTrimReason string`.

---

## 2. Backend — measure the whole app (`backend/windows/memory_windows.go`)

Goal: report Go host + all WebView2 descendant processes (`msedgewebview2.exe` browser, renderer, GPU, utility).

### 2.1 New types / function

```go
type ProcessTreeMemory struct {
	ProcessCount                int    `json:"processCount"`
	UnreadableCount             int    `json:"unreadableCount"`
	WebViewProcessCount         int    `json:"webViewProcessCount"`
	TotalWorkingSetBytes        uint64 `json:"totalWorkingSetBytes"`        // overcounts shared pages
	TotalPrivateBytes           uint64 `json:"totalPrivateBytes"`           // commit charge
	TotalPrivateWorkingSetBytes uint64 `json:"totalPrivateWorkingSetBytes"` // ≈ Task Manager "Memory"; 0 if OS doesn't support EX2
	WebViewPrivateWorkingSetBytes uint64 `json:"webViewPrivateWorkingSetBytes"`
	WebViewPrivateBytes         uint64 `json:"webViewPrivateBytes"`
}

// PROCESS_MEMORY_COUNTERS_EX2 (newer Windows 10/11). Falls back to EX if the call fails.
type processMemoryCountersEx2 struct {
	ProcessMemoryCountersEx
	PrivateWorkingSetSize uintptr
	SharedCommitUsage     uint64
}
```

```go
func GetProcessTreeMemory() (ProcessTreeMemory, error) {
	var out ProcessTreeMemory
	root := uint32(os.Getpid())

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out, err
	}
	defer windows.CloseHandle(snap)

	children := map[uint32][]uint32{}
	names := map[uint32]string{}
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		children[pe.ParentProcessID] = append(children[pe.ParentProcessID], pe.ProcessID)
		names[pe.ProcessID] = strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
	}

	rootCreated := processCreationTime(root)
	visited := map[uint32]bool{root: true}
	queue := []uint32{root}
	for i := 0; i < len(queue); i++ {
		for _, c := range children[queue[i]] {
			if c == 0 || visited[c] {
				continue
			}
			// PID-reuse guard: a real child cannot be older than its ancestor root
			if ct := processCreationTime(c); !rootCreated.IsZero() && !ct.IsZero() && ct.Before(rootCreated) {
				continue
			}
			visited[c] = true
			queue = append(queue, c)
		}
	}

	for _, pid := range queue {
		ws, priv, privWS, err := queryProcessMemory(pid)
		if err != nil {
			out.UnreadableCount++
			continue
		}
		out.ProcessCount++
		out.TotalWorkingSetBytes += ws
		out.TotalPrivateBytes += priv
		out.TotalPrivateWorkingSetBytes += privWS
		if names[pid] == "msedgewebview2.exe" {
			out.WebViewProcessCount++
			out.WebViewPrivateBytes += priv
			out.WebViewPrivateWorkingSetBytes += privWS
		}
	}
	return out, nil
}

func queryProcessMemory(pid uint32) (ws, priv, privWS uint64, err error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, pid)
	if err != nil {
		return 0, 0, 0, err
	}
	defer windows.CloseHandle(h)

	var c2 processMemoryCountersEx2
	c2.Cb = uint32(unsafe.Sizeof(c2))
	if r, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c2)), uintptr(c2.Cb)); r != 0 {
		return uint64(c2.WorkingSetSize), uint64(c2.PrivateUsage), uint64(c2.PrivateWorkingSetSize), nil
	}
	var c ProcessMemoryCountersEx
	c.Cb = uint32(unsafe.Sizeof(c))
	r, _, e := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.Cb))
	if r == 0 {
		return 0, 0, 0, e
	}
	return uint64(c.WorkingSetSize), uint64(c.PrivateUsage), 0, nil
}

func processCreationTime(pid uint32) time.Time {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return time.Time{}
	}
	defer windows.CloseHandle(h)
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return time.Time{}
	}
	return time.Unix(0, c.Nanoseconds())
}
```

### 2.2 Cleanup in the same file (N8)
- Replace `procGetCurrentProcess.Call()` with `windows.CurrentProcess()` in `GetOSMemoryStats` and `TrimProcessWorkingSet`; delete the `hProcess == 0` checks and the `procGetCurrentProcess` var.

### 2.3 `memory_other.go`
Add the same `ProcessTreeMemory` type and a stub `GetProcessTreeMemory()` returning zero values, so non-Windows builds (mobile/CI) still compile.

### 2.4 Validation
- Open Task Manager → Details → add column **"Memory (private working set)"**, sum the app's own exe + its `msedgewebview2.exe` children. `TotalPrivateWorkingSetBytes` should be within a few MB.
- If `TotalPrivateWorkingSetBytes == 0` (old Windows build), UI falls back to `TotalPrivateBytes`.
- PC Manager may use a slightly different metric; Task Manager is the reference.

### 2.5 What NOT to do
- **Do not** call `EmptyWorkingSet` on the WebView2 processes. Pages fault straight back, and it fights Chromium's own memory management.

---

## 3. Backend — bindings and events

### 3.1 `backend/services/memory/service.go`
- `GetMemoryStats`: **remove `s.manager.Touch()`** (fixes F2).
- Add a cheap activity binding (no permission check; it only resets a timer):

```go
// ReportActivity marks real user interaction (called by a throttled frontend heartbeat).
func (s *Service) ReportActivity() { s.manager.Touch() }
```

### 3.2 `app.go`
```go
func (s *AppService) ReportActivity() { s.rt.Memory.ReportActivity() }
```
Then regenerate the Wails bindings the usual way (`wails3 generate bindings` / project task).

### 3.3 `main.go` (fixes N1, N3, N6)
Call the **manager** directly (no permission check, no audit), off the event callback, and treat focus/restore as activity:

```go
window.OnWindowEvent(events.Common.WindowMinimise, func(e *application.WindowEvent) {
	go func() {
		if _, ran := rt.MemoryMgr.AutoTrim("minimise", true); ran {
			rt.Logger.Info("window minimised: memory trimmed")
		}
	}()
})

window.OnWindowEvent(events.Common.WindowFocus, func(e *application.WindowEvent) {
	rt.MemoryMgr.Touch()
})

app.Event.OnApplicationEvent(events.Common.LowMemory, func(e *application.ApplicationEvent) {
	rt.Logger.Warn("system low memory detected")
	go rt.MemoryMgr.AutoTrim("low-memory", true)
})

app.Event.OnApplicationEvent(events.Common.SystemWillSleep, func(e *application.ApplicationEvent) {
	rt.MemoryMgr.AutoTrim("sleep", true) // synchronous: flush WAL before sleep
})
```
> Antigravity: confirm `events.Common.WindowFocus` (or `WindowRestore`/`WindowUnMinimise`) exists in Wails v3.1.0's `events` package and pick the correct name.

The manual "Optimize Memory Now" button keeps using `Service.OptimizeMemory` (permission + audit stays there, which is correct for a user action).

---

## 4. Frontend

### 4.1 `app-service.ts`
- Extend `MemoryStats` with `app: { processCount; unreadableCount; webViewProcessCount; totalWorkingSetBytes; totalPrivateBytes; totalPrivateWorkingSetBytes; webViewPrivateWorkingSetBytes; webViewPrivateBytes }` and add it (zeros) to both fallback objects.
- Extend `TrimResult` with the new fields from 1.4.
- Add `export async function reportActivity(): Promise<void> { return AppBindings.ReportActivity(); }`

### 4.2 New hook `frontend/src/hooks/useActivityHeartbeat.ts`
Mount once in the app shell/root layout (not on System Tools only).

```ts
import * as React from 'react';
import { reportActivity } from '@/services/app-service';

export function useActivityHeartbeat(minIntervalMs = 30_000) {
  React.useEffect(() => {
    let last = 0;
    const ping = () => {
      const now = Date.now();
      if (now - last < minIntervalMs) return;
      last = now;
      void reportActivity().catch(() => {});
    };
    const evts = ['pointerdown', 'keydown', 'wheel'] as const;
    evts.forEach((e) => window.addEventListener(e, ping, { passive: true }));
    return () => evts.forEach((e) => window.removeEventListener(e, ping));
  }, [minIntervalMs]);
}
```

### 4.3 `SystemToolsPage.tsx`
1. **Pause polling when hidden** (N7):
```ts
React.useEffect(() => {
  let id: number | undefined;
  const start = () => { void loadMemory(); id = window.setInterval(() => void loadMemory(), 5000); };
  const stop = () => { if (id !== undefined) window.clearInterval(id); id = undefined; };
  const onVis = () => (document.hidden ? stop() : start());
  if (!document.hidden) start();
  document.addEventListener('visibilitychange', onVis);
  return () => { stop(); document.removeEventListener('visibilitychange', onVis); };
}, [loadMemory]);
```
2. **Tiles:**
   - Tile 1 **"Total App Memory"** = `app.totalPrivateWorkingSetBytes || app.totalPrivateBytes`; sub-line: `Backend X MB · WebView2 Y MB (n processes)`.
   - Tile 2 **"Backend Working Set"** = current `workingSetBytes` + Peak (current tile, renamed).
   - Tile 3 **"Go Heap"** (unchanged) — fold GC cycles into its sub-line.
   - Tile 4 **"Auto-Trim"**: text and colour from `autoTrimEnabled` (green = Enabled, amber = Paused); sub-line `Last: <lastTrimTime> · −X MB` when available.
3. **Description text**: say trimming applies to the Go backend + SQLite; WebView2 (UI) memory is managed by Microsoft Edge and is not trimmed.
4. **Toast** after Optimize: `Backend working set −${ws} MB, private −${priv} MB in ${ms} ms` instead of "Reclaimed".

---

## 5. Reducing the WebView2 share (realistic expectations)

- 150–250 MB total for a WebView2 desktop app is **normal**; most of it is the Edge runtime. The Go backend will stay ~10–40 MB. Do not promise the user PC Manager will show ~10 MB.
- **Supported lever (optional, investigate only):** WebView2 `ICoreWebView2_19.MemoryUsageTargetLevel = LOW` on minimise and `NORMAL` on restore. Only do this if Wails v3.1.0 exposes the underlying `ICoreWebView2`/controller (check `application/webview_window_windows.go` in the module cache). **Do not fork Wails** for it.
- **Frontend levers** (usually the biggest win inside the renderer):
  - Virtualise long tables (shipments, BOE lines, invoices) instead of rendering all rows.
  - Cap query-cache lifetimes (e.g. React Query `gcTime`) so pages you left release their data.
  - Drop large parsed Excel/PDF/JSON payloads from state after import completes.
  - Profile with Edge DevTools → Memory → heap snapshot (dev build) after navigating several pages; look for detached DOM and growing arrays.
- Always measure in a **production build** — React dev mode + source maps inflate renderer memory.

---

## 6. Tests

Add to `backend/memory/memory_test.go`:

1. **No duplicate watchdogs**
```go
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
```
2. **GetStats is not activity**: set `IdleTrimThreshold: 50*time.Millisecond`, sleep 80 ms while calling `GetStats()` repeatedly → `GetStats().IsIdle` must be `true`.
3. **Concurrent trims serialise / AutoTrim rate-limits**: call `AutoTrim("x", true)` twice back-to-back with `MinTrimInterval: time.Hour` → second returns `ran == false`.
4. **Close is idempotent**: call `Close()` twice, no panic.
5. **Race run** (needs CGO/gcc, which SQLCipher already requires):
   `go test -race ./backend/memory/... ./backend/services/memory/...`
6. `backend/windows/memory_test.go`: on Windows, `GetProcessTreeMemory()` returns `ProcessCount >= 1` and `TotalPrivateBytes > 0`.

Update `TestMemoryManagerAutoTrimWatchdog` if it relied on the old 5-minute repeat or on `Trim(false)` being rate-limited (manual `Trim` is no longer rate-limited).

## 7. Manual acceptance checklist
- [ ] System Tools "Total App Memory" ≈ Task Manager private working set sum (±10%).
- [ ] Leave System Tools open, don't touch mouse/keyboard for 3.5 min → log shows one `memory trim executed reason=idle`, and **no further idle trims** until you interact again.
- [ ] Minimise before logging in → log shows `reason=minimise` (previously failed silently); **no** `memory.optimize` audit row created.
- [ ] Minimise/restore 5× quickly → at most one trim per `MinTrimInterval` (30 s).
- [ ] Toggle auto-trim off/on repeatedly → goroutine count stable (pprof or test above).
- [ ] Switch company while idle trim may run → `-race` build shows no race reports.

## 8. Suggested order of work
1. `memory.go` refactor (1.2–1.4) + tests 1–5.
2. `service.go` / `app.go` / `main.go` changes (section 3) + regenerate bindings.
3. Process-tree measurement (section 2) + test 6.
4. Frontend (section 4).
5. Optional WebView2 investigation (section 5).

---

## 9. Follow-up after review of the implementation (2026-12-15)

Sections 1–4 are implemented correctly. Remaining items, in priority order:

### 9.1 Sleep must always flush the WAL (bug in the original plan)
`main.go` sleep handler calls `rt.MemoryMgr.AutoTrim("sleep", true)`. `AutoTrim` is skipped when a trim ran in the last 30 s (e.g. user minimised, then closed the lid) or when another trim holds `trimMu`. In those cases **the WAL is not checkpointed before sleep**.

Fix in `backend/memory/memory.go`:
```go
// ForceTrim runs a trim now: waits for any running trim, ignores MinTrimInterval.
func (m *Manager) ForceTrim(reason string, aggressive bool) TrimResult {
	m.trimMu.Lock()
	defer m.trimMu.Unlock()
	return m.doTrim(aggressive, reason)
}

func (m *Manager) Trim(aggressive bool) (TrimResult, error) {
	return m.ForceTrim("manual", aggressive), nil
}
```
and in `main.go`:
```go
app.Event.OnApplicationEvent(events.Common.SystemWillSleep, func(e *application.ApplicationEvent) {
	rt.Logger.Info("system sleep detected: flushing database WAL and trimming memory")
	rt.MemoryMgr.ForceTrim("sleep", true)
})
```
Add a test: `AutoTrim("minimise", true)` then `ForceTrim("sleep", true)` with `MinTrimInterval: time.Hour` → second result has `Reason == "sleep"`.

### 9.2 Make the watchdog interval configurable and test the idle trim itself
The 20 s ticker is hard-coded, so no test proves the idle trim actually fires once per idle period.
- Add `WatchdogInterval time.Duration` to `Config` (default `20 * time.Second` in `NewManager`), use it for the ticker.
- Test: `IdleTrimThreshold: 30ms, WatchdogInterval: 10ms, MinTrimInterval: 1ms, AutoTrimEnabled: true` → after ~100 ms `GetStats().LastTrimReason == "idle"` and `LastTrimTime` is set; record `LastTrimTime`, sleep another 100 ms → **unchanged** (once per idle period); call `Touch()`, sleep 100 ms → **changed**.

### 9.3 Show unreadable processes instead of silently undercounting
In `SystemToolsPage.tsx`, when `app.unreadableCount > 0`, append ` · ${unreadableCount} unreadable` to the Total App Memory sub-line, so a low total is not mistaken for a real low value.

### 9.4 Cosmetic
- `main.go` LowMemory handler logs "executing aggressive memory trim" even when `AutoTrim` skips. Log inside a goroutine only when `ran == true` (same pattern as minimise).
- `SystemToolsPage.tsx` `backendAppBytes` falls back to `workingSetBytes` (a different metric) when total ≤ WebView2; fall back to `memStats.privateUsageBytes` instead, or show "—".

### 9.5 Still to do by hand (section 7 checklist)
Automated tests can't confirm the numbers match Windows. Run the production build and tick off section 7, especially "Total App Memory ≈ Task Manager private working set".
