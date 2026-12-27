package boxmain

import (
	"errors"
	"net/netip"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/logger"
	"github.com/sagernet/sing/service"
	"golang.org/x/sys/unix"
)

// Android maintains the routes and default network without a Linux netlink
// monitor. Outbound sockets must be protected before they connect.
type androidVPN struct {
	adapter.PlatformInterface
	network   *AndroidNetwork
	establish func(netip.Prefix, netip.Prefix, uint32) int
	protect   func(int) bool
}

func (*androidVPN) Initialize(adapter.NetworkManager) error                { return nil }
func (*androidVPN) UsePlatformInterface() bool                             { return true }
func (*androidVPN) UnderNetworkExtension() bool                            { return false }
func (*androidVPN) UnderAppStore() bool                                    { return false }
func (*androidVPN) UsePlatformAutoRedirect() bool                          { return false }
func (*androidVPN) ProcessPlatformOptions(option.TunPlatformOptions) error { return nil }
func (*androidVPN) UsePlatformAutoDetectInterfaceControl() bool            { return true }
func (*androidVPN) UsePlatformDefaultInterfaceMonitor() bool               { return true }
func (p *androidVPN) CreateDefaultInterfaceMonitor(logger.Logger) tun.DefaultInterfaceMonitor {
	return p.network
}
func (*androidVPN) UsePlatformNetworkInterfaces() bool     { return false }
func (*androidVPN) UsePlatformConnectionOwnerFinder() bool { return false }
func (*androidVPN) UsePlatformWIFIMonitor() bool           { return false }
func (*androidVPN) UsePlatformNotification() bool          { return false }
func (*androidVPN) UsePlatformNeighborResolver() bool      { return false }
func (*androidVPN) UsePlatformShell() bool                 { return false }
func (*androidVPN) UsePlatformBridge() bool                { return false }
func (*androidVPN) ClearDNSCache()                         {}
func (*androidVPN) MyInterfaceAddress() []netip.Addr       { return nil }

func (p *androidVPN) AutoDetectInterfaceControl(fd int) error {
	if !p.protect(fd) {
		return errors.New("VPN socket protection failed")
	}
	return nil
}

func (p *androidVPN) OpenInterface(opts *tun.Options, _ option.TunPlatformOptions) (tun.Tun, error) {
	if opts.AutoRoute || len(opts.Inet4Address) != 1 || len(opts.Inet6Address) != 1 {
		return nil, errors.New("unexpected VPN options")
	}
	fd := p.establish(opts.Inet4Address[0], opts.Inet6Address[0], opts.MTU)
	if fd < 0 {
		return nil, errors.New("VPN interface unavailable")
	}
	if fd < 3 {
		unix.Close(fd)
		return nil, errors.New("invalid VPN descriptor")
	}
	opts.FileDescriptor = fd
	opts.EXP_ExternalConfiguration = true
	dev, err := tun.New(*opts)
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	// From here, the inbound's resource scope closes the device, even on startup failure.
	return dev, nil
}

func StartAndroid(opts option.Options, network *AndroidNetwork, establish func(netip.Prefix, netip.Prefix, uint32) int, protect func(int) bool) (func() error, error) {
	ctx := service.ContextWith[adapter.PlatformInterface](newBoxContext(), &androidVPN{network: network, establish: establish, protect: protect})
	instance, cancel, err := create(ctx, &opts, nil)
	if err != nil {
		return nil, err
	}
	return func() error {
		cancel()
		return instance.Close()
	}, nil
}
