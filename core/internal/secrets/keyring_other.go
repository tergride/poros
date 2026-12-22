//go:build (!linux || android) && (!darwin || !cgo || ios)

package secrets

func SystemKeyring() Keyring { return nil }
