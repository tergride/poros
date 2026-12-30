//go:build ((!linux && !darwin) || android || ios) && !(windows && amd64 && poros_tun_service)

package engine

// No system guard is available on these platforms.
func NewGuard(int, string, string) Guard { return nil }
