//go:build windows && amd64 && poros_tun_service

package boxmain

import (
	"context"
	"errors"

	"PorosCore/internal/boxbox"
	"PorosCore/internal/network"

	tun "github.com/sagernet/sing-tun"
)

func CreateServiceNetwork(parent context.Context, content []byte, guarded, customDNS bool, created func(*boxbox.Box)) (*boxbox.Box, context.CancelFunc, *network.Session, error) {
	ctx := newBoxContext()
	opts, err := parseConfig(ctx, content)
	if err != nil {
		return nil, nil, nil, err
	}
	spec, err := externalInbound(opts, true)
	if err != nil {
		return nil, nil, nil, err
	}
	if !spec.AutoRoute || spec.InterfaceName != network.InterfaceName || spec.AutoRedirect {
		return nil, nil, nil, network.ErrUnsupported
	}
	r := network.TunnelRequest{
		Request: network.Request{Guarded: guarded, MTU: spec.MTU, V4: spec.Address[0], V6: spec.Address[1], Bypass: spec.RouteExcludeAddress},
		Strict:  spec.StrictRoute,
	}
	if err := prepareTunnelDNS(opts.DNS, customDNS, &r, uplinkDNS); err != nil {
		return nil, nil, nil, err
	}
	session, err := network.Open(parent, r)
	if err != nil {
		return nil, nil, nil, err
	}
	claimed := false
	err = RegisterTunnel(ctx, spec.InterfaceName, func(options tun.Options) (tun.Tun, error) {
		if options.MTU != r.MTU {
			return nil, errors.New("unexpected tunnel MTU")
		}
		if options.InterfaceMonitor != nil {
			options.InterfaceMonitor.RegisterMyInterface(options.Name)
		}
		claimed = true
		return tun.NewSharedRingTun(options.Name, int(r.MTU), session.Device), nil
	})
	if err != nil {
		return nil, nil, nil, errors.Join(err, session.Close())
	}
	spec.AutoRoute = false
	spec.StrictRoute = false
	spec.RouteExcludeAddress = nil
	box, cancel, err := create(ctx, opts, created)
	if err != nil {
		return nil, nil, nil, errors.Join(err, session.Close())
	}
	if !claimed {
		err = errors.New("tunnel reader was not started")
	} else if err = parent.Err(); err == nil {
		err = session.Activate(parent)
	}
	if err != nil {
		cancel()
		box.Close()
		return nil, nil, nil, errors.Join(err, session.Close())
	}
	return box, cancel, session, nil
}
