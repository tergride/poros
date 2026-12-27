package config

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/netip"

	"PorosCore/profile"

	"github.com/gofrs/uuid/v5"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	"golang.org/x/crypto/ssh"
)

func MobileSupported(server profile.Profile) bool {
	if validateServer(server, nil) != nil || RunsOnXray(server, false) {
		return false
	}
	var tls profile.TLS
	switch server.Type {
	case profile.TypeWireGuard, profile.TypeSnell:
		return true
	case profile.TypeNaive:
		return server.Naive.TLS.Enabled && !server.Naive.TLS.Insecure
	case profile.TypeSSH:
		s := server.SSH
		if len(s.HostKey) == 0 || (s.Password == "" && s.PrivateKey == "") {
			return false
		}
		for _, line := range s.HostKey {
			if _, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(line)); err != nil || len(rest) != 0 {
				return false
			}
		}
		return true
	case profile.TypeSOCKS:
		return server.SOCKS.Version == "" || server.SOCKS.Version == "5"
	case profile.TypeHTTP:
		return !server.HTTP.TLS.Insecure
	case profile.TypeVLESS:
		return !server.VLESS.TLS.Insecure
	case profile.TypeVMess:
		switch server.VMess.Security {
		case "", "auto", "aes-128-gcm", "chacha20-poly1305", "none", "zero":
			return !server.VMess.TLS.Insecure
		}
		return false
	case profile.TypeTrojan:
		return !server.Trojan.TLS.Insecure
	case profile.TypeShadowsocks:
		ss := server.Shadowsocks
		if ss.Plugin != "" || ss.ShadowTLS.Version != 0 && ss.ShadowTLS.TLS.Insecure {
			return false
		}
		switch ss.Method {
		case "none", "aes-128-gcm", "aes-192-gcm", "aes-256-gcm", "chacha20-ietf-poly1305", "xchacha20-ietf-poly1305",
			"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305":
			return true
		}
		return false
	case profile.TypeHysteria2:
		if server.Hysteria2.Realm.On() || len(server.Hysteria2.ServerPorts) != 0 {
			return false
		}
		tls = server.Hysteria2.TLS
	case profile.TypeHysteria:
		if len(server.Hysteria.ServerPorts) != 0 {
			return false
		}
		tls = server.Hysteria.TLS
	case profile.TypeTUIC:
		tls = server.TUIC.TLS
	case profile.TypeAnyTLS:
		tls = server.AnyTLS.TLS
	default:
		return false
	}
	return tls.Enabled && !tls.Insecure
}

// MobileUnencrypted applies to the first hop of a supported profile.
func MobileUnencrypted(server profile.Profile) bool {
	switch server.Type {
	case profile.TypeSnell:
		return server.Snell.Mode == "unsafe-raw"
	case profile.TypeSOCKS:
		return true
	case profile.TypeHTTP:
		return !server.HTTP.TLS.Enabled
	case profile.TypeVLESS:
		return !server.VLESS.TLS.Enabled
	case profile.TypeTrojan:
		return !server.Trojan.TLS.Enabled
	case profile.TypeVMess:
		v := server.VMess
		return !v.TLS.Enabled && (v.Security == "none" || v.Security == "zero")
	case profile.TypeShadowsocks:
		return server.Shadowsocks.Method == "none"
	}
	return false
}

func MobileTCPOnly(server profile.Profile) bool {
	switch server.Type {
	case profile.TypeNaive:
		return server.Naive != nil && !server.Naive.UDPOverTCP
	case profile.TypeSSH:
		return true
	case profile.TypeShadowsocks:
		s := server.Shadowsocks
		return s != nil && s.ShadowTLS.Version != 0 && !s.UDPOverTCP && s.Multiplex.Mode != profile.SwitchOn
	}
	return false
}

func MobileUDPDNS(preset Preset) bool {
	if preset.DNS == "" {
		return false
	}
	resolver, err := remoteDNS(preset.DNS)
	return err == nil && resolver.Type == C.DNSTypeUDP
}

// QUIC servers need not listen for TCP connections on the same port.
func MobileTCP(server profile.Profile) bool {
	switch server.Type {
	case profile.TypeNaive:
		return server.Naive != nil && !server.Naive.QUIC
	case profile.TypeVLESS:
		return server.VLESS != nil && server.VLESS.Transport.Type != profile.TransportQUIC
	case profile.TypeVMess:
		return server.VMess != nil && server.VMess.Transport.Type != profile.TransportQUIC
	case profile.TypeTrojan:
		return server.Trojan != nil && server.Trojan.Transport.Type != profile.TransportQUIC
	case profile.TypeShadowsocks, profile.TypeAnyTLS, profile.TypeSOCKS, profile.TypeHTTP, profile.TypeSnell, profile.TypeSSH:
		return true
	}
	return false
}

func pinMobileServer(opts option.Options, address netip.Addr) error {
	if len(opts.Endpoints) == 1 && opts.Endpoints[0].Tag == TagProxy {
		wg, ok := opts.Endpoints[0].Options.(*option.WireGuardEndpointOptions)
		if !ok || wg.System || len(wg.Peers) != 1 {
			return errors.New("unsupported Android endpoint")
		}
		wg.Peers[0].Address = address.String()
		return nil
	}
	if len(opts.Outbounds) == 0 {
		return errors.New("missing Android outbound")
	}
	out := opts.Outbounds[0]
	if ss, ok := out.Options.(*option.ShadowsocksOutboundOptions); ok && ss.Detour.Tag != "" {
		if out.Tag != TagProxy || ss.Detour.Tag != TagProxy+tagShadowTLS || len(opts.Outbounds) < 2 ||
			opts.Outbounds[1].Tag != ss.Detour.Tag || opts.Outbounds[1].Type != C.TypeShadowTLS {
			return errors.New("unsupported Android detour")
		}
		// Pin the actual first hop. A detoured Shadowsocks outbound sends its destination to ShadowTLS.
		out = opts.Outbounds[1]
	} else if out.Tag != TagProxy {
		return errors.New("unsupported Android outbound")
	}
	proxy, ok := out.Options.(option.ServerOptionsWrapper)
	if !ok {
		return errors.New("unsupported Android outbound")
	}
	destination := proxy.TakeServerOptions()
	if wrapper, ok := out.Options.(option.OutboundTLSOptionsWrapper); ok {
		if tls := wrapper.TakeOutboundTLSOptions(); tls != nil && tls.ServerName == "" {
			tls.ServerName = destination.Server
		}
	}
	destination.Server = address.String()
	proxy.ReplaceServerOptions(destination)
	return nil
}

// MobileConnection uses the same preset as desktop. Android owns the interface
// and its routes. There must be no listener for a desktop system proxy.
func MobileConnection(server profile.Profile, preset Preset, address netip.Addr) (option.Options, error) {
	if !MobileSupported(server) || !address.IsValid() || address.IsUnspecified() || address.IsMulticast() {
		return option.Options{}, errors.New("invalid Android profile")
	}
	if MobileTCPOnly(server) && MobileUDPDNS(preset) {
		return option.Options{}, errors.New("incompatible DNS transport")
	}
	in := Input{Server: server, Preset: preset, Tun: true, MixedPort: 1,
		DNS: DNS{Routing: RoutingProxy}}
	built, err := Build(in)
	if err != nil {
		return option.Options{}, err
	}
	opts := built.SingBox
	if err := pinMobileServer(opts, address); err != nil {
		return option.Options{}, err
	}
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
		Local   string
		Address string
		TCPOnly bool
		TestCA  string
	}
	invalid := errors.New("invalid VPN test input")
	if len(data) > 65536 || json.Unmarshal([]byte(data), &test) != nil {
		return option.Options{}, invalid
	}
	if !remote {
		if test.Link != "" || test.Address != "" {
			return option.Options{}, invalid
		}
		if test.Local != "" {
			p, err := profile.ParseLink(test.Local)
			if err != nil || test.ID != "" || test.Port != 0 || p.Server != "10.0.2.2" || p.ServerPort < 1024 ||
				!MobileSupported(p) || test.TCPOnly != MobileTCPOnly(p) {
				return option.Options{}, invalid
			}
			opts, err := mobileTunnel(p, netip.MustParseAddr("10.0.2.2"))
			if err != nil || test.TestCA == "" {
				return opts, err
			}
			// A temporary root is scoped to the local test client. No system trust store is modified.
			if p.Type != profile.TypeNaive || p.Naive.TLS.ServerName != "peer.poros.test" || len(test.TestCA) > 8192 {
				return option.Options{}, invalid
			}
			block, rest := pem.Decode([]byte(test.TestCA))
			if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
				return option.Options{}, invalid
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil || !cert.IsCA || cert.CheckSignatureFrom(cert) != nil {
				return option.Options{}, invalid
			}
			naive, ok := opts.Outbounds[0].Options.(*option.NaiveOutboundOptions)
			if !ok || naive.TLS == nil {
				return option.Options{}, invalid
			}
			naive.TLS.Certificate = []string{string(pem.EncodeToMemory(block))}
			return opts, nil
		}
		if test.TCPOnly || test.TestCA != "" {
			return option.Options{}, invalid
		}
		return MobileCheck(test.Port, test.ID)
	}
	ip, err := netip.ParseAddr(test.Address)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || test.Port != 0 || test.ID != "" || test.Local != "" {
		return option.Options{}, invalid
	}
	server, err := profile.ParseLink(test.Link)
	if err != nil || server.Type != profile.TypeVLESS || test.TCPOnly || test.TestCA != "" ||
		!MobileSupported(server) || MobileUnencrypted(server) {
		return option.Options{}, invalid
	}
	return mobileTunnel(server, ip)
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
	return mobileTunnel(server, netip.MustParseAddr(server.Server))
}

func mobileTunnel(server profile.Profile, address netip.Addr) (option.Options, error) {
	if err := validateServer(server, nil); err != nil {
		return option.Options{}, err
	}
	proxy, err := singBoxServer(server, TagProxy, Tuning{})
	if err != nil {
		return option.Options{}, err
	}
	opts := option.Options{
		Log:       &option.LogOptions{Disabled: true},
		Inbounds:  mobileInbounds(),
		Outbounds: proxy.outbounds,
		Endpoints: proxy.endpoints,
		Route:     &option.RouteOptions{AutoDetectInterface: true, Final: option.OutboundReference{Tag: TagProxy}},
	}
	if MobileTCPOnly(server) {
		// The check resolver only exists behind the peer. Keep Android's normal DNS query inside the tunnel.
		resolver, err := remoteDNS("192.0.2.53")
		if err != nil {
			return option.Options{}, err
		}
		resolver.Type = C.DNSTypeTCP
		opts.DNS = &option.DNSOptions{RawDNSOptions: option.RawDNSOptions{
			Servers: []option.DNSServerOptions{resolver}, Final: TagDNSRemote,
		}}
		opts.Route.Rules = []option.Rule{routeRule(Rule{
			Action: ActionHijackDNS, IPCIDR: []string{"192.0.2.53/32"}, Port: []uint16{53},
		})}
	}
	if err := pinMobileServer(opts, address); err != nil {
		return option.Options{}, errors.New("invalid VPN test input")
	}
	return opts, nil
}
