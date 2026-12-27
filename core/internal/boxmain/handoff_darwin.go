//go:build darwin && !ios

package boxmain

import (
	"context"

	"PorosCore/internal/network"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing/common/control"
	"github.com/sagernet/sing/service"
	"golang.org/x/sys/unix"
)

func handedOffName(fd int) (string, error) {
	// SYSPROTO_CONTROL and UTUN_OPT_IFNAME.
	return unix.GetsockoptString(fd, 2, 2)
}

type directNetwork struct {
	adapter.NetworkManager
	session *network.Session
}

func (n directNetwork) AutoDetectInterfaceFunc() control.Func {
	return control.Append(n.session.DirectSocket, n.NetworkManager.AutoDetectInterfaceFunc())
}

func directContext(ctx context.Context, session *network.Session) context.Context {
	manager := service.FromContext[adapter.NetworkManager](ctx)
	return service.ContextWith[adapter.NetworkManager](service.ExtendContext(ctx), directNetwork{manager, session})
}

type directOutbounds struct {
	adapter.OutboundRegistry
	session *network.Session
}

func (r directOutbounds) CreateOutbound(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag, kind string, options any) (adapter.Outbound, error) {
	if tag == "direct" && kind == C.TypeDirect {
		ctx = directContext(ctx, r.session)
	}
	return r.OutboundRegistry.CreateOutbound(ctx, router, logger, tag, kind, options)
}

type directDNS struct {
	adapter.DNSTransportRegistry
	session *network.Session
}

func (r directDNS) CreateDNSTransport(ctx context.Context, logger log.ContextLogger, tag, kind string, options any) (adapter.DNSTransport, error) {
	if directResolver(tag) {
		ctx = directContext(ctx, r.session)
	}
	return r.DNSTransportRegistry.CreateDNSTransport(ctx, logger, tag, kind, options)
}

// Keep the socket capability scoped to the preset's direct outbound and
// direct resolvers. The VPN transport still needs its pinned PF exceptions.
func registerDirect(ctx context.Context, session *network.Session) {
	service.MustRegister[adapter.OutboundRegistry](ctx, directOutbounds{service.FromContext[adapter.OutboundRegistry](ctx), session})
	service.MustRegister[adapter.DNSTransportRegistry](ctx, directDNS{service.FromContext[adapter.DNSTransportRegistry](ctx), session})
}
