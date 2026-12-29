package boxmain

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/inbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	tunin "github.com/sagernet/sing-box/protocol/tun"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/service"
)

// The box keeps its native platform. Only its TUN inbound may claim this device.
type tunnelPlatform struct {
	adapter.PlatformInterface
	name    string
	open    func(tun.Options) (tun.Tun, error)
	claimed atomic.Bool
}

func (*tunnelPlatform) UsePlatformInterface() bool                             { return true }
func (*tunnelPlatform) UnderNetworkExtension() bool                            { return false }
func (*tunnelPlatform) UnderAppStore() bool                                    { return false }
func (*tunnelPlatform) UsePlatformAutoRedirect() bool                          { return false }
func (*tunnelPlatform) ProcessPlatformOptions(option.TunPlatformOptions) error { return nil }

func (p *tunnelPlatform) OpenInterface(options *tun.Options, _ option.TunPlatformOptions) (tun.Tun, error) {
	if options == nil || options.Name != p.name || options.AutoRoute || options.StrictRoute || options.FileDescriptor != 0 {
		return nil, errors.New("unexpected external interface request")
	}
	if !p.claimed.CompareAndSwap(false, true) {
		return nil, errors.New("tunnel already claimed")
	}
	device, err := p.open(*options)
	if err == nil && device == nil {
		err = errors.New("tunnel opener returned no device")
	}
	if err != nil {
		p.claimed.Store(false)
		return nil, err
	}
	return device, nil
}

// RegisterTunnel gives one inbound access to a device managed outside sing-box.
func RegisterTunnel(ctx context.Context, name string, open func(tun.Options) (tun.Tun, error)) error {
	registry, ok := service.FromContext[adapter.InboundRegistry](ctx).(*inbound.Registry)
	if !ok || registry == nil || name == "" || open == nil {
		return errors.New("invalid tunnel registration")
	}
	platform := &tunnelPlatform{name: name, open: open}
	inbound.Register[option.TunInboundOptions](registry, C.TypeTun, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.TunInboundOptions) (adapter.Inbound, error) {
		local := service.ContextWith[adapter.PlatformInterface](service.ExtendContext(ctx), platform)
		return tunin.NewInbound(local, router, logger, tag, options)
	})
	return nil
}
