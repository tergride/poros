//go:build !windows

package sysproxy

import "os"

// Linux desktops keep the proxy in GNOME or KDE settings, and Android sets none; neither is done yet.
func platformBackend() backend { return nil }

func replaceRecoveryFile(from, to string) error { return os.Rename(from, to) }
