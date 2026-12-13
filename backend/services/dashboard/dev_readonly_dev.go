//go:build !production

package dashboard

import "os"

func isReadOnlyCacheDisabled() bool {
	return os.Getenv("IMPORT_MANAGER_READ_ONLY") == "1"
}
