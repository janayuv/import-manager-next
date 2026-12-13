//go:build production

package dashboard

func isReadOnlyCacheDisabled() bool {
	return false
}
