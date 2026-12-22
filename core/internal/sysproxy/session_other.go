//go:build (!linux || android) && (!darwin || !cgo || ios)

package sysproxy

func sessionBackend() desktopBackend { return nil }
