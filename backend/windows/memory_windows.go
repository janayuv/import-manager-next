//go:build windows

package windows

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modKernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procSetProcessWorkingSetSize = modKernel32.NewProc("SetProcessWorkingSetSize")

	modPsapi                 = windows.NewLazySystemDLL("psapi.dll")
	procEmptyWorkingSet      = modPsapi.NewProc("EmptyWorkingSet")
	procGetProcessMemoryInfo = modPsapi.NewProc("GetProcessMemoryInfo")
)

// ProcessMemoryCountersEx mirrors PROCESS_MEMORY_COUNTERS_EX in winapi.
type ProcessMemoryCountersEx struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

// processMemoryCountersEx2 mirrors PROCESS_MEMORY_COUNTERS_EX2 (Windows 10/11).
type processMemoryCountersEx2 struct {
	ProcessMemoryCountersEx
	PrivateWorkingSetSize uintptr
	SharedCommitUsage     uint64
}

// OSMemoryStats captures operating-system level physical and commit memory metrics.
type OSMemoryStats struct {
	WorkingSetBytes     uint64 `json:"workingSetBytes"`
	PeakWorkingSetBytes uint64 `json:"peakWorkingSetBytes"`
	PagefileUsageBytes  uint64 `json:"pagefileUsageBytes"`
	PrivateUsageBytes   uint64 `json:"privateUsageBytes"`
	PageFaultCount      uint32 `json:"pageFaultCount"`
}

// ProcessTreeMemory aggregates memory usage across the host process and all descendant processes (e.g., WebView2).
type ProcessTreeMemory struct {
	ProcessCount                  int    `json:"processCount"`
	UnreadableCount               int    `json:"unreadableCount"`
	WebViewProcessCount           int    `json:"webViewProcessCount"`
	TotalWorkingSetBytes          uint64 `json:"totalWorkingSetBytes"`
	TotalPrivateBytes             uint64 `json:"totalPrivateBytes"`
	TotalPrivateWorkingSetBytes   uint64 `json:"totalPrivateWorkingSetBytes"`
	WebViewPrivateWorkingSetBytes uint64 `json:"webViewPrivateWorkingSetBytes"`
	WebViewPrivateBytes           uint64 `json:"webViewPrivateBytes"`
}

// GetOSMemoryStats retrieves live physical and commit memory consumption via psapi.dll.
func GetOSMemoryStats() (OSMemoryStats, error) {
	hProcess := windows.CurrentProcess()

	var pmc ProcessMemoryCountersEx
	pmc.Cb = uint32(unsafe.Sizeof(pmc))

	ret, _, err := procGetProcessMemoryInfo.Call(
		uintptr(hProcess),
		uintptr(unsafe.Pointer(&pmc)),
		uintptr(pmc.Cb),
	)
	if ret == 0 {
		return OSMemoryStats{}, fmt.Errorf("GetProcessMemoryInfo failed: %w", err)
	}

	return OSMemoryStats{
		WorkingSetBytes:     uint64(pmc.WorkingSetSize),
		PeakWorkingSetBytes: uint64(pmc.PeakWorkingSetSize),
		PagefileUsageBytes:  uint64(pmc.PagefileUsage),
		PrivateUsageBytes:   uint64(pmc.PrivateUsage),
		PageFaultCount:      pmc.PageFaultCount,
	}, nil
}

// GetProcessTreeMemory walks the process tree rooted at the current process and aggregates
// working set, commit, and private working set bytes across the host and WebView2 children.
func GetProcessTreeMemory() (ProcessTreeMemory, error) {
	var out ProcessTreeMemory
	root := uint32(os.Getpid())

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out, fmt.Errorf("CreateToolhelp32Snapshot failed: %w", err)
	}
	defer windows.CloseHandle(snap)

	children := make(map[uint32][]uint32)
	names := make(map[uint32]string)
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
			// PID-reuse guard: a real descendant cannot have started before the root process.
			if ct := processCreationTime(c); !rootCreated.IsZero() && !ct.IsZero() && ct.Before(rootCreated) {
				continue
			}
			visited[c] = true
			queue = append(queue, c)
		}
	}

	for _, pid := range queue {
		ws, priv, privWS, qErr := queryProcessMemory(pid)
		if qErr != nil {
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
		// Sandboxed WebView2 helper processes may deny PROCESS_VM_READ; fall back to limited query.
		h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			return 0, 0, 0, err
		}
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

// TrimProcessWorkingSet requests the Windows Virtual Memory Manager to trim unreferenced
// physical pages from the process working set back to the OS pool.
func TrimProcessWorkingSet() error {
	hProcess := windows.CurrentProcess()

	// 1. Try EmptyWorkingSet from psapi.dll
	if procEmptyWorkingSet.Find() == nil {
		ret, _, _ := procEmptyWorkingSet.Call(uintptr(hProcess))
		if ret != 0 {
			return nil
		}
	}

	// 2. Fall back to SetProcessWorkingSetSize with (-1, -1) which orders VMM to trim working set
	minusOne := ^uintptr(0)
	ret, _, err := procSetProcessWorkingSetSize.Call(uintptr(hProcess), minusOne, minusOne)
	if ret == 0 {
		return fmt.Errorf("SetProcessWorkingSetSize trim failed: %w", err)
	}
	return nil
}
