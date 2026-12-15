package config

import (
	"os"
	"slices"

	winpaths "github.com/janayuv/import-manager-next/backend/windows"
)

const (
	AppName    = "Import Manager"
	AppVersion = "2.13.4"
)

// Config holds immutable startup configuration derived from CLI args, environment, and Windows AppData paths.
type Config struct {
	AppName           string
	AppVersion        string
	RecoveryMode      bool
	DisableScheduler  bool
	DisableMobileSync bool
	ReadOnlyGuard     bool
	Paths             winpaths.AppPaths
}

// Load resolves application paths and startup flags without mutating state.
func Load(args []string, dataDirOverride string) (Config, error) {
	paths, err := winpaths.ResolveAppPaths(dataDirOverride)
	if err != nil {
		return Config{}, err
	}

	recovery := slices.Contains(args, "--recovery") || slices.Contains(args, "--recovery-mode") || os.Getenv("IMPORT_MANAGER_RECOVERY") == "1"
	disableSched, disableMobileSync, readOnlyGuard := loadDevFlags()

	return Config{
		AppName:           AppName,
		AppVersion:        AppVersion,
		RecoveryMode:      recovery,
		DisableScheduler:  disableSched,
		DisableMobileSync: disableMobileSync,
		ReadOnlyGuard:     readOnlyGuard,
		Paths:             paths,
	}, nil
}
