//go:build (!windows && !linux) || android

package engine

// No system guard is available on these platforms.
func NewGuard(int, int, string, string) Guard { return nil }
