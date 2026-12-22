//go:build !windows

package sysproxy

import "os"

// WinINet does not exist here. Desktop settings use the session backend.
func platformBackend() backend { return nil }

func replaceRecoveryFile(from, to string) error { return os.Rename(from, to) }
