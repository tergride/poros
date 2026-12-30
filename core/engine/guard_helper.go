//go:build (linux && !android) || (darwin && !ios) || (windows && amd64 && poros_tun_service)

package engine

import (
	"errors"
	"fmt"

	"PorosCore/internal/network"
)

type networkGuard struct{ window int }

func (networkGuard) usesNetworkHelper()            {}
func (networkGuard) ArmLocal() (LocalBlock, error) { return nil, nil }
func (g networkGuard) Find() (GuardLink, error)    { return g.join(false) }
func (g networkGuard) Arm() (GuardLink, error)     { return g.join(true) }

func (g networkGuard) join(start bool) (GuardLink, error) {
	link, err := network.JoinGuard(g.window, start)
	if errors.Is(err, network.ErrBusy) {
		return nil, fmt.Errorf("%w: %w", errGuardTaken, err)
	}
	if errors.Is(err, network.ErrGuardUnconfirmed) {
		return nil, fmt.Errorf("%w: %w", errGuardUnconfirmed, err)
	}
	if link == nil {
		return nil, err
	}
	return link, nil
}
