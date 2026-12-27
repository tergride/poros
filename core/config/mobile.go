package config

import (
	"encoding/json"
	"errors"
	"net/netip"

	"PorosCore/profile"

	"github.com/gofrs/uuid/v5"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

func MobileSupported(server profile.Profile) bool {
	return server.Type == profile.TypeVLESS && server.VLESS != nil &&
		server.VLESS.TLS.Enabled && !server.VLESS.TLS.Insecure && !RunsOnXray(server, false) &&
		validateServer(server, nil) == nil
}

// MobileConnection uses the same preset as desktop. Android owns the interface
// and its routes. There must be no listener for a desktop system proxy.
func MobileConnection(server profile.Profile, preset Preset, address netip.Addr) (option.Options, error) {
	if !MobileSupported(server) || !address.IsValid() || address.IsUnspecified() || address.IsMulticast() {
		return option.Options{}, errors.New("invalid Android profile")
	}
	in := Input{Server: server, Preset: preset, Tun: true, MixedPort: 1,
		DNS: DNS{Routing: RoutingProxy}}
	built, err := Build(in)
	if err != nil {
		return option.Options{}, err
	}
	opts := built.SingBox
	proxy, ok := opts.Outbounds[0].Options.(*option.VLESSOutboundOptions)
	if !ok {
		return option.Options{}, errors.New("unsupported Android outbound")
	}
	if proxy.TLS != nil && proxy.TLS.ServerName == "" {
		proxy.TLS.ServerName = server.Server
	}
	proxy.Server = address.String()
	opts.Log = &option.LogOptions{Disabled: true}
	opts.Inbounds = mobileInbounds()
	return opts, nil
}

func mobileInbounds() []option.Inbound {
	return []option.Inbound{{Type: C.TypeTun, Tag: tagTun, Options: &option.TunInboundOptions{
		MTU: tunMTU, Address: badoption.Listable[netip.Prefix]{tunAddress4, tunAddress6},
	}}}
}

// MobileFixture consumes the private test input. A remote check carries one
// validated link and a pre-resolved endpoint, never a subscription URL.
func MobileFixture(data string, remote bool) (option.Options, error) {
	var test struct {
		Port    int
		ID      string
		Link    string
		Address string
	}
	invalid := errors.New("invalid VPN test input")
	if len(data) > 65536 || json.Unmarshal([]byte(data), &test) != nil {
		return option.Options{}, invalid
	}
	if !remote {
		if test.Link != "" || test.Address != "" {
			return option.Options{}, invalid
		}
		return MobileCheck(test.Port, test.ID)
	}
	ip, err := netip.ParseAddr(test.Address)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || test.Port != 0 || test.ID != "" {
		return option.Options{}, invalid
	}
	server, err := profile.ParseLink(test.Link)
	if err != nil || !MobileSupported(server) {
		return option.Options{}, invalid
	}
	if server.VLESS.TLS.ServerName == "" {
		server.VLESS.TLS.ServerName = server.Server
	}
	opts, err := mobileTunnel(server)
	if err != nil {
		return option.Options{}, invalid
	}
	// Preserve TLS and transport identities when pinning the first hop.
	opts.Outbounds[0].Options.(*option.VLESSOutboundOptions).Server = ip.String()
	return opts, nil
}

// MobileCheck deliberately has no mixed listener, direct fallback or external resolver.
// The emulator maps 10.0.2.2 to the host's loopback interface.
func MobileCheck(port int, id string) (option.Options, error) {
	user, err := uuid.FromString(id)
	if err != nil || user == uuid.Nil || user.String() != id || port < 1024 || port > 65535 {
		return option.Options{}, errors.New("invalid check profile")
	}
	server := profile.Profile{
		Type: profile.TypeVLESS, Server: "10.0.2.2", ServerPort: port,
		VLESS: &profile.VLESS{UUID: id},
	}
	return mobileTunnel(server)
}

func mobileTunnel(server profile.Profile) (option.Options, error) {
	if err := validateServer(server, nil); err != nil {
		return option.Options{}, err
	}
	proxy, err := singBoxOutbound(server, TagProxy, Tuning{})
	if err != nil {
		return option.Options{}, err
	}
	return option.Options{
		Log:       &option.LogOptions{Disabled: true},
		Inbounds:  mobileInbounds(),
		Outbounds: []option.Outbound{proxy},
		Route:     &option.RouteOptions{AutoDetectInterface: true},
	}, nil
}
