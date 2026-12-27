//go:build darwin && !ios

package engine

import (
	"errors"
	"os"
	"path/filepath"

	"PorosCore/config"
	"PorosCore/internal/network"
)

type macGuard struct {
	window     int
	permission string
}

func (macGuard) usesNetworkHelper() {}

func (macGuard) permitServers(link GuardLink, in config.Input) (func(), error) {
	filter, ok := link.(*network.GuardLink)
	if !ok {
		return nil, failure(ReasonKillSwitchFailed, "PF guard unavailable")
	}
	var endpoints network.PFEndpoints
	if !in.Refuse {
		var err error
		endpoints, err = pfEndpoints(in)
		if err != nil {
			return nil, failure(ReasonStartFailed, "%v", err)
		}
	}
	clearPending, err := filter.PermitServers(endpoints)
	if err != nil {
		return nil, failure(ReasonKillSwitchFailed, "could not bind VPN endpoints to PF")
	}
	return clearPending, nil
}

func NewGuard(window int, _, dataDir string) Guard {
	if window <= 1 || window != os.Getppid() || dataDir == "" || network.Status() == "" {
		return nil
	}
	return macGuard{window, filepath.Join(dataDir, "pf-reset.allowed")}
}

// Consent is local to this installation. A settings import must never
// grant permission to flush other applications' connection states.
func (g macGuard) resetAllowed() bool {
	st, err := os.Lstat(g.permission)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() != 0 {
		return false
	}
	return true
}

func (g macGuard) allowReset(yes bool) error {
	if !yes {
		if err := os.Remove(g.permission); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if g.resetAllowed() {
		return nil
	}
	f, err := os.OpenFile(g.permission, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return f.Close()
}

func (g macGuard) Find() (GuardLink, error) {
	if network.Status() != "ready" {
		return nil, nil
	}
	link, err := network.JoinGuard(g.window, false)
	if link == nil {
		return nil, err
	}
	if !g.resetAllowed() {
		return nil, link.Disarm()
	}
	return link, nil
}

func (g macGuard) Arm() (GuardLink, error) {
	if !g.resetAllowed() {
		return nil, errors.New("PF state reset not authorized")
	}
	link, err := network.JoinGuard(g.window, true)
	if err != nil {
		return nil, err
	}
	return link, nil
}
func (macGuard) ArmLocal() (LocalBlock, error) { return nil, nil }
