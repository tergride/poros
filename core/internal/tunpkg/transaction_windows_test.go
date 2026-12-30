//go:build windows && amd64 && poros_tun_service

package tunpkg

import "testing"

func TestOnlyReachableRecoveryPoints(t *testing.T) {
	const (
		staged = 1 << iota
		previous
		removing
		initial
		retired
	)
	valid := map[int]recoveryPoint{
		0: cleanupOnly, staged: cleanupOnly, retired: cleanupOnly,
		initial: undoInstall, initial | staged: undoInstall,
		previous: restorePrevious, previous | staged: restorePrevious, removing: undoRemoval,
	}
	for mask := 0; mask <= staged|previous|removing|initial|retired; mask++ {
		want, ok := valid[mask]
		got, err := recoveryFor(mask&staged != 0, mask&previous != 0, mask&removing != 0, mask&initial != 0, mask&retired != 0)
		if ok != (err == nil) || ok && got != want {
			t.Errorf("state %05b: point %d, error %v", mask, got, err)
		}
	}
}
