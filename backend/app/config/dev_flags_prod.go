//go:build production

package config

func loadDevFlags() (disableScheduler, disableMobileSync, readOnlyGuard bool) {
	return false, false, false
}
