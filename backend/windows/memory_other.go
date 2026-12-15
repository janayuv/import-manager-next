//go:build !windows

package windows

// OSMemoryStats captures operating-system level physical and commit memory metrics.
type OSMemoryStats struct {
	WorkingSetBytes     uint64 `json:"workingSetBytes"`
	PeakWorkingSetBytes uint64 `json:"peakWorkingSetBytes"`
	PagefileUsageBytes  uint64 `json:"pagefileUsageBytes"`
	PrivateUsageBytes   uint64 `json:"privateUsageBytes"`
	PageFaultCount      uint32 `json:"pageFaultCount"`
}

// ProcessTreeMemory aggregates memory usage across the host process and all descendant processes.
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

// GetOSMemoryStats retrieves stubbed OS memory stats on non-Windows platforms.
func GetOSMemoryStats() (OSMemoryStats, error) {
	return OSMemoryStats{}, nil
}

// GetProcessTreeMemory retrieves stubbed process-tree memory metrics on non-Windows platforms.
func GetProcessTreeMemory() (ProcessTreeMemory, error) {
	return ProcessTreeMemory{}, nil
}

// TrimProcessWorkingSet is a no-op on non-Windows platforms.
func TrimProcessWorkingSet() error {
	return nil
}
