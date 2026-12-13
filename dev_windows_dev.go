//go:build !production

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func devWindowsOptions() application.WindowsOptions {
	var opts application.WindowsOptions
	if dataDir := strings.TrimSpace(os.Getenv("IMPORT_MANAGER_DATA_DIR")); dataDir != "" {
		opts.WebviewUserDataPath = filepath.Join(dataDir, "webview2")
	}
	if rawPort := strings.TrimSpace(os.Getenv("IMPORT_MANAGER_CDP_PORT")); rawPort != "" {
		if port, err := strconv.Atoi(rawPort); err == nil && port > 0 && port <= 65535 {
			opts.AdditionalBrowserArgs = []string{
				"--remote-debugging-address=127.0.0.1",
				"--remote-debugging-port=" + strconv.Itoa(port),
			}
		}
	}
	return opts
}
