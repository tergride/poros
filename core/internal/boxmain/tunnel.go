package boxmain

import (
	"context"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/inbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	tunin "github.com/sagernet/sing-box/protocol/tun"
	"github.com/sagernet/sing/service"
)

// RegisterTunnel scopes an externally provided device to the TUN inbound of this box.
// Its other inbounds and its network monitor continue to use the native platform.
func RegisterTunnel(ctx context.Context, platform adapter.PlatformInterface) {
	registry := service.FromContext[adapter.InboundRegistry](ctx).(*inbound.Registry)
	inbound.Register[option.TunInboundOptions](registry, C.TypeTun, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.TunInboundOptions) (adapter.Inbound, error) {
		local := service.ContextWith[adapter.PlatformInterface](service.ExtendContext(ctx), platform)
		return tunin.NewInbound(local, router, logger, tag, options)
	})
}
