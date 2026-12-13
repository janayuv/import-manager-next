//go:build !production

package config

import "os"

func loadDevFlags() (disableScheduler, disableMobileSync, readOnlyGuard bool) {
	return os.Getenv("IMPORT_MANAGER_DISABLE_SCHEDULER") == "1",
		os.Getenv("IMPORT_MANAGER_DISABLE_MOBILE_SYNC") == "1",
		os.Getenv("IMPORT_MANAGER_READ_ONLY") == "1"
}
