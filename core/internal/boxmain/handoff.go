//go:build (linux && !android) || (darwin && !ios)

package boxmain

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"runtime"

	"PorosCore/internal/boxbox"
	"PorosCore/internal/network"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/inbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	tunin "github.com/sagernet/sing-box/protocol/tun"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/json/badoption"
	"github.com/sagernet/sing/service"
)

// Scope the descriptor to this inbound. The rest of the box must keep its native network monitor.
type externalTun struct {
	adapter.PlatformInterface
	fd   int
	name string
}

func (*externalTun) UsePlatformInterface() bool                             { return true }
func (*externalTun) UnderNetworkExtension() bool                            { return false }
func (*externalTun) UnderAppStore() bool                                    { return false }
func (*externalTun) UsePlatformAutoRedirect() bool                          { return false }
func (*externalTun) ProcessPlatformOptions(option.TunPlatformOptions) error { return nil }

func (p *externalTun) OpenInterface(options *tun.Options, _ option.TunPlatformOptions) (tun.Tun, error) {
	if p.fd < 3 || options.Name != p.name || options.AutoRoute {
		return nil, errors.New("unexpected external interface request")
	}
	options.FileDescriptor = p.fd
	options.EXP_ExternalConfiguration = true
	device, err := tun.New(*options)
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

func registerTunnel(ctx context.Context, p *externalTun) {
	registry := service.FromContext[adapter.InboundRegistry](ctx).(*inbound.Registry)
	inbound.Register[option.TunInboundOptions](registry, C.TypeTun, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.TunInboundOptions) (adapter.Inbound, error) {
		local := service.ContextWith[adapter.PlatformInterface](service.ExtendContext(ctx), p)
		return tunin.NewInbound(local, router, logger, tag, options)
	})

}

func CreateNetwork(parent context.Context, content []byte, guarded bool, created func(*boxbox.Box)) (*boxbox.Box, context.CancelFunc, *network.Session, error) {
	ctx := newBoxContext()
	opts, err := parseConfig(ctx, content)
	if err != nil {
		return nil, nil, nil, err
	}
	var spec *option.TunInboundOptions
	var tag string
	for _, in := range opts.Inbounds {
		if in.Type == C.TypeTun {
			if spec != nil {
				return nil, nil, nil, errors.New("multiple tunnel inbounds")
			}
			spec, _ = in.Options.(*option.TunInboundOptions)
			tag = in.Tag
		}
	}
	if spec == nil || len(spec.Address) != 2 || tag == "" || opts.Route == nil {
		return nil, nil, nil, errors.New("missing tunnel addresses")
	}
	// The system resolver always targets the tunnel peer, even with a custom
	// preset that has no general DNS interception rule.
	peer := netip.PrefixFrom(spec.Address[0].Addr().Next(), 32)
	dns := option.Rule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{
		RawDefaultRule: option.RawDefaultRule{Inbound: []string{tag}, IPCIDR: []*badoption.Prefixable{(*badoption.Prefixable)(&peer)}, Port: []uint16{53}},
		RuleAction:     option.RuleAction{Action: C.RuleActionTypeHijackDNS},
	}}
	opts.Route.Rules = append([]option.Rule{dns}, opts.Route.Rules...)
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
		_ = session.Close()
		return nil, nil, nil, err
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
	registerTunnel(ctx, p)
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
