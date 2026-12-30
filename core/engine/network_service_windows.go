//go:build windows && amd64 && poros_tun_service

package engine

import (
	"context"
	"errors"

	"PorosCore/internal/boxbox"
	"PorosCore/internal/boxmain"
	"PorosCore/internal/marker"
	"PorosCore/internal/netmon"
	"PorosCore/internal/network"
)

const serviceTun = true

// The portable process can advertise the capability without starting the
// service. Only a pinned installed worker can actually join a block.
func NewGuard(window int, _, _ string) Guard {
	if window <= 1 {
		return nil
	}
	return networkGuard{window}
}

func checkServiceTunnel(ctx context.Context, s Settings) error {
	if !s.Tun || s.Server == "" {
		return nil
	}
	if marker.Taken(marker.Tun) {
		return tunTaken()
	}
	if elevated() || netmon.DefaultInterface() == nil {
		return failure(ReasonTunUnavailable, "TUN requires a restricted core and an active network")
	}
	if problems := tunPreflight(s); problems != "" {
		return failure(ReasonTunUnavailable, "TUN is unavailable: %s", problems)
	}
	if err := network.CheckService(ctx); err != nil {
		if errors.Is(err, network.ErrBusy) {
			return tunTaken()
		}
		return failure(ReasonTunUnavailable, "TUN service unavailable: %v", err)
	}
	return nil
}

func (r *runningConnection) openTunnel(ctx context.Context, built *connectionConfig, guarded bool, created func(*boxbox.Box)) error {
	box, cancel, session, err := boxmain.CreateServiceNetwork(ctx, built.singBox, guarded, built.input.DNS.Object != "", created)
	if err != nil {
		return err
	}
	r.box, r.cancel, r.network = box, cancel, session
	return nil
}
