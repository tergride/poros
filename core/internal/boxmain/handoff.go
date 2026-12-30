//go:build (linux && !android) || (darwin && !ios)

package boxmain

import (
	"context"
	"errors"
	"net"
	"runtime"

	"PorosCore/internal/boxbox"
	"PorosCore/internal/network"

	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
)

type externalTun struct {
	fd   int
	name string
}

func (p *externalTun) open(options tun.Options) (tun.Tun, error) {
	if p.fd < 3 {
		return nil, errors.New("invalid tunnel descriptor")
	}
	options.FileDescriptor = p.fd
	options.EXP_ExternalConfiguration = true
	device, err := tun.New(options)
	if err == nil {
		p.fd = -1
		// NativeTun skips this step for imported descriptors. Without it
		// the local DNS transport can select our own resolver as upstream.
		if options.InterfaceMonitor != nil {
			options.InterfaceMonitor.RegisterMyInterface(p.name)
		}
	}
	return device, err
}

func CreateNetwork(parent context.Context, content []byte, guarded bool, created func(*boxbox.Box)) (*boxbox.Box, context.CancelFunc, *network.Session, error) {
	ctx := newBoxContext()
	opts, err := parseConfig(ctx, content)
	if err != nil {
		return nil, nil, nil, err
	}
	spec, err := externalInbound(opts, false)
	if err != nil {
		return nil, nil, nil, err
	}
	if guarded && opts.DNS != nil {
		prepareGuardDNS(opts.DNS.Servers, spec.Address)
	}
	// The macOS helper authorizes pinned transport destinations through PF.
	if guarded && runtime.GOOS != "darwin" {
		path := network.ProtectPath()
		if path == "" {
			return nil, nil, nil, errors.New("system guard unavailable")
		}
		protect := func(options any) {
			if w, ok := options.(option.DialerOptionsWrapper); ok {
				d := w.TakeDialerOptions()
				if d.Detour.Tag == "" {
					d.ProtectPath = path
					w.ReplaceDialerOptions(d)
				}
			}
		}
		for _, out := range opts.Outbounds {
			protect(out.Options)
		}
		for _, endpoint := range opts.Endpoints {
			protect(endpoint.Options)
		}
		if opts.DNS != nil {
			for _, server := range opts.DNS.Servers {
				if directResolver(server.Tag) {
					protect(server.Options)
				}
			}
		}
	}
	session, err := network.Open(parent, network.Request{Guarded: guarded, MTU: spec.MTU, V4: spec.Address[0], V6: spec.Address[1], Bypass: spec.RouteExcludeAddress})
	if err != nil {
		return nil, nil, nil, err
	}
	if guarded {
		registerDirect(ctx, session)
	}
	box, cancel, err := startNetwork(parent, ctx, session, spec, opts, created)
	if err != nil {
		return nil, nil, nil, errors.Join(err, session.Close())
	}
	return box, cancel, session, nil
}

func startNetwork(parent, ctx context.Context, session *network.Session, spec *option.TunInboundOptions, opts *option.Options, created func(*boxbox.Box)) (*boxbox.Box, context.CancelFunc, error) {
	name, err := handedOffName(session.FD)
	if err != nil {
		return nil, nil, err
	}
	link, err := net.InterfaceByName(name)
	if err != nil || link.Flags&net.FlagUp == 0 {
		return nil, nil, errors.New("tunnel is not up")
	}
	p := &externalTun{name: name, fd: session.FD}
	if err := RegisterTunnel(ctx, name, p.open); err != nil {
		return nil, nil, err
	}
	spec.InterfaceName = name
	spec.AutoRoute = false
	spec.StrictRoute = false
	spec.RouteExcludeAddress = nil
	box, cancel, err := create(ctx, opts, created)
	session.FD = p.fd
	if err != nil {
		return nil, nil, err
	}
	if err = parent.Err(); err == nil {
		if p.fd != -1 {
			err = errors.New("tunnel descriptor was not claimed")
		} else {
			err = session.Activate()
		}
	}
	if err != nil {
		cancel()
		box.Close()
		return nil, nil, err
	}
	return box, cancel, nil
}
