//go:build !windows

package engine

func openPlatformProfile(cfg Config, access ProfileAccess) (*profileDB, []byte, error) {
	return openSystemProfile(cfg, access)
}
