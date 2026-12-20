package config

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"PorosCore/profile"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

// realityFingerprint stands in for a REALITY server without one: sing-box runs REALITY only over uTLS, and chrome
// is what Xray picks in the same case.
const realityFingerprint = "chrome"

// boxServer is a server in sing-box: the outbounds and endpoints it takes. The one under the server's tag is first.
type boxServer struct {
	outbounds []option.Outbound
	endpoints []option.Endpoint
}

// tagShadowTLS is the outbound that carries a Shadowsocks server through ShadowTLS, after the server's own tag.
const tagShadowTLS = "-shadowtls"

// singBoxServer turns a server into what sing-box runs it with under tag: an endpoint for WireGuard, Shadowsocks and
// its ShadowTLS outbound, one outbound for the rest.
func singBoxServer(p profile.Profile, tag string, tune Tuning) (boxServer, error) {
	switch {
	case p.Custom != nil:
		return customServer(p.Custom.JSON, tag)
	case p.Direct != nil:
		return directServer(tag), nil
	case p.Chain != nil:
		return boxServer{}, errors.New("a chain is built from its links")
	case p.WireGuard != nil:
		endpoint, err := wireGuardEndpoint(p, tag)
		return boxServer{endpoints: []option.Endpoint{endpoint}}, err
	case p.OpenVPN != nil:
		endpoint, err := openVPNEndpoint(p, tag)
		return boxServer{endpoints: []option.Endpoint{endpoint}}, err
	case p.OpenConnect != nil:
		return boxServer{endpoints: []option.Endpoint{openConnectEndpoint(p, tag)}}, nil
	case p.MASQUE != nil:
		endpoint, err := masqueEndpoint(p, tag, tune)
		return boxServer{endpoints: []option.Endpoint{endpoint}}, err
	case p.Shadowsocks != nil && p.Shadowsocks.ShadowTLS.Version > 0:
		ss, err := singBoxOutbound(p, tag, tune.inner())
		if err != nil {
			return boxServer{}, err
		}
		s := p.Shadowsocks.ShadowTLS
		// ShadowTLS always runs TLS: its settings only name the site and how to greet it.
		s.TLS.Enabled = true
		tls, err := singBoxTLS(s.TLS, p.Server, false, Tuning{})
		if err != nil {
			return boxServer{}, err
		}
		ss.Options.(*option.ShadowsocksOutboundOptions).Detour = tag + tagShadowTLS
		shadowTLS := option.Outbound{Type: C.TypeShadowTLS, Tag: tag + tagShadowTLS, Options: &option.ShadowTLSOutboundOptions{
			ServerOptions:               option.ServerOptions{Server: ace(p.Server), ServerPort: uint16(p.ServerPort)},
			Version:                     s.Version,
			Password:                    s.Password,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
		}}
		return boxServer{outbounds: []option.Outbound{ss, shadowTLS}}, nil
	}
	outbound, err := singBoxOutbound(p, tag, tune)
	return boxServer{outbounds: []option.Outbound{outbound}}, err
}

// Everything goes into the tunnel: the routes are the preset's business, not the peer's.
var wireGuardAllowedIPs = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}

func wireGuardEndpoint(p profile.Profile, tag string) (option.Endpoint, error) {
	w := p.WireGuard
	addresses := make(badoption.Listable[netip.Prefix], len(w.Address))
	for i, address := range w.Address {
		prefix, err := netip.ParsePrefix(address)
		if err != nil {
			return option.Endpoint{}, fmt.Errorf("the WireGuard address %q is not a prefix", address)
		}
		addresses[i] = prefix
	}
	var reserved []uint8
	for _, b := range w.Reserved {
		reserved = append(reserved, uint8(b))
	}
	return option.Endpoint{Type: C.TypeWireGuard, Tag: tag, Options: &option.WireGuardEndpointOptions{
		Address:    addresses,
		PrivateKey: w.PrivateKey,
		MTU:        uint32(w.MTU),
		Peers: []option.WireGuardPeer{{
			Address:                     ace(p.Server),
			Port:                        uint16(p.ServerPort),
			PublicKey:                   w.PeerPublicKey,
			PreSharedKey:                w.PreSharedKey,
			AllowedIPs:                  wireGuardAllowedIPs,
			PersistentKeepaliveInterval: uint16(w.PersistentKeepalive),
			Reserved:                    reserved,
		}},
	}}, nil
}

// singBoxOutbound turns a server into a sing-box outbound under tag, with the defaults of tune.
func singBoxOutbound(p profile.Profile, tag string, tune Tuning) (option.Outbound, error) {
	server := option.ServerOptions{Server: ace(p.Server), ServerPort: uint16(p.ServerPort)}
	var options any
	switch p.Type {
	case profile.TypeVLESS:
		v := p.VLESS
		tls, transport, err := singBoxStream(v.TLS, p.Server, v.Transport, tune)
		if err != nil {
			return option.Outbound{}, err
		}
		// Without the key sing-box picks xudp; the model's "" is no packet encoding.
		encoding := v.PacketEncoding
		options = &option.VLESSOutboundOptions{
			ServerOptions:               server,
			UUID:                        v.UUID,
			Flow:                        v.Flow,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
			Multiplex:                   singBoxMultiplex(v.Multiplex, tune, v.Flow == ""),
			Transport:                   transport,
			PacketEncoding:              &encoding,
		}
	case profile.TypeVMess:
		v := p.VMess
		tls, transport, err := singBoxStream(v.TLS, p.Server, v.Transport, tune)
		if err != nil {
			return option.Outbound{}, err
		}
		security := v.Security
		if security == "auto" {
			security = ""
		}
		options = &option.VMessOutboundOptions{
			ServerOptions:               server,
			UUID:                        v.UUID,
			Security:                    security,
			AlterId:                     v.AlterID,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
			PacketEncoding:              v.PacketEncoding,
			Multiplex:                   singBoxMultiplex(v.Multiplex, tune, true),
			Transport:                   transport,
		}
	case profile.TypeTrojan:
		t := p.Trojan
		tls, transport, err := singBoxStream(t.TLS, p.Server, t.Transport, tune)
		if err != nil {
			return option.Outbound{}, err
		}
		options = &option.TrojanOutboundOptions{
			ServerOptions:               server,
			Password:                    t.Password,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
			Multiplex:                   singBoxMultiplex(t.Multiplex, tune, true),
			Transport:                   transport,
		}
	case profile.TypeShadowsocks:
		s := p.Shadowsocks
		ss := &option.ShadowsocksOutboundOptions{
			ServerOptions: server,
			Method:        s.Method,
			Password:      s.Password,
			Plugin:        s.Plugin,
			PluginOptions: s.PluginOpts,
			Multiplex:     singBoxMultiplex(s.Multiplex, tune, true),
		}
		if s.UDPOverTCP {
			ss.UDPOverTCP = &option.UDPOverTCPOptions{Enabled: true}
		}
		options = ss
	case profile.TypeHysteria2:
		h := p.Hysteria2
		tls, err := singBoxTLS(h.TLS, p.Server, true, tune)
		if err != nil {
			return option.Outbound{}, err
		}
		hop, err := fieldDuration(h.HopInterval, "hysteria.hopInterval")
		if err != nil {
			return option.Outbound{}, err
		}
		hy := &option.Hysteria2OutboundOptions{
			QUICOptions:                 tune.QUIC,
			ServerOptions:               server,
			ServerPorts:                 h.ServerPorts,
			HopInterval:                 hop,
			UpMbps:                      h.UpMbps,
			DownMbps:                    h.DownMbps,
			Password:                    h.Password,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
		}
		if h.ObfsPassword != "" {
			hy.Obfs = &option.Hysteria2Obfs{Type: C.Hysteria2ObfsTypeSalamander, Password: h.ObfsPassword}
		}
		if r := h.Realm; r.On() {
			// The realm finds the server; sing-box refuses an address next to it.
			hy.ServerOptions = option.ServerOptions{}
			hy.Realm = &option.Hysteria2Realm{ServerURL: r.ServerURL, Token: r.Token, RealmID: r.RealmID, STUNServers: r.STUNServers}
		}
		options = hy
	case profile.TypeHysteria:
		h := p.Hysteria
		tls, err := singBoxTLS(h.TLS, p.Server, true, tune)
		if err != nil {
			return option.Outbound{}, err
		}
		hop, err := fieldDuration(h.HopInterval, "hysteria.hopInterval")
		if err != nil {
			return option.Outbound{}, err
		}
		options = &option.HysteriaOutboundOptions{
			QUICOptions:                 tune.QUIC,
			ServerOptions:               server,
			ServerPorts:                 h.ServerPorts,
			HopInterval:                 hop,
			UpMbps:                      h.UpMbps,
			DownMbps:                    h.DownMbps,
			Obfs:                        h.Obfs,
			AuthString:                  h.Auth,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
		}
	case profile.TypeNaive:
		n := p.Naive
		tls, err := singBoxTLS(n.TLS, p.Server, n.QUIC, Tuning{})
		if err != nil {
			return option.Outbound{}, err
		}
		naive := &option.NaiveOutboundOptions{
			ServerOptions:               server,
			Username:                    n.Username,
			Password:                    n.Password,
			InsecureConcurrency:         n.InsecureConcurrency,
			ExtraHeaders:                httpHeader(n.ExtraHeaders, ""),
			QUIC:                        n.QUIC,
			QUICCongestionControl:       n.QUICCongestionControl,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
		}
		if n.UDPOverTCP {
			naive.UDPOverTCP = &option.UDPOverTCPOptions{Enabled: true}
		}
		options = naive
	case profile.TypeSSH:
		s := p.SSH
		ssh := &option.SSHOutboundOptions{
			ServerOptions:        server,
			User:                 s.User,
			Password:             s.Password,
			PrivateKeyPassphrase: s.PrivateKeyPassphrase,
			HostKey:              s.HostKey,
			HostKeyAlgorithms:    s.HostKeyAlgorithms,
			ClientVersion:        s.ClientVersion,
		}
		if s.PrivateKey != "" {
			ssh.PrivateKey = badoption.Listable[string]{s.PrivateKey}
		}
		options = ssh
	case profile.TypeSnell:
		s := p.Snell
		snell := &option.SnellOutboundOptions{Version: s.Version, AbstractSnellOutboundOptions: option.AbstractSnellOutboundOptions{
			ServerOptions: server, PSK: s.PSK, UserKey: s.UserKey, Reuse: s.Reuse,
		}}
		if s.Version == 4 {
			snell.ObfsOptions = option.SnellObfsClientOptions{ObfsMode: s.ObfsMode, ObfsHost: ace(s.ObfsHost)}
		} else {
			snell.V6Options = option.SnellV6Options{Mode: s.Mode}
		}
		options = snell
	case profile.TypeTUIC:
		t := p.TUIC
		tls, err := singBoxTLS(t.TLS, p.Server, true, tune)
		if err != nil {
			return option.Outbound{}, err
		}
		heartbeat, err := fieldDuration(t.Heartbeat, "tuic.heartbeat")
		if err != nil {
			return option.Outbound{}, err
		}
		options = &option.TUICOutboundOptions{
			QUICOptions:                 tune.QUIC,
			ServerOptions:               server,
			UUID:                        t.UUID,
			Password:                    t.Password,
			CongestionControl:           t.CongestionControl,
			UDPRelayMode:                t.UDPRelayMode,
			ZeroRTTHandshake:            t.ZeroRTT,
			Heartbeat:                   heartbeat,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
		}
	case profile.TypeSOCKS:
		s := p.SOCKS
		version := s.Version
		if version == "5" {
			version = ""
		}
		options = &option.SOCKSOutboundOptions{ServerOptions: server, Version: version, Username: s.Username, Password: s.Password}
	case profile.TypeHTTP:
		h := p.HTTP
		tls, err := singBoxTLS(h.TLS, p.Server, false, tune)
		if err != nil {
			return option.Outbound{}, err
		}
		options = &option.HTTPOutboundOptions{
			ServerOptions:               server,
			Username:                    h.Username,
			Password:                    h.Password,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
			Path:                        h.Path,
			Headers:                     httpHeader(h.Headers, ""),
		}
	case profile.TypeAnyTLS:
		a := p.AnyTLS
		tls, err := singBoxTLS(a.TLS, p.Server, false, tune)
		if err != nil {
			return option.Outbound{}, err
		}
		check, err := fieldDuration(a.IdleSessionCheckInterval, "anytls.checkInterval")
		if err != nil {
			return option.Outbound{}, err
		}
		timeout, err := fieldDuration(a.IdleSessionTimeout, "anytls.idleTimeout")
		if err != nil {
			return option.Outbound{}, err
		}
		options = &option.AnyTLSOutboundOptions{
			ServerOptions:               server,
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls},
			Password:                    a.Password,
			IdleSessionCheckInterval:    check,
			IdleSessionTimeout:          timeout,
			MinIdleSession:              a.MinIdleSession,
		}
	default:
		return option.Outbound{}, fmt.Errorf("unknown server type %q", p.Type)
	}
	return option.Outbound{Type: p.Type, Tag: tag, Options: options}, nil
}

func singBoxStream(t profile.TLS, server string, transport profile.Transport, tune Tuning) (*option.OutboundTLSOptions, *option.V2RayTransportOptions, error) {
	tls, err := singBoxTLS(t, server, transport.Type == profile.TransportQUIC, tune)
	if err != nil {
		return nil, nil, err
	}
	v2ray, err := singBoxTransport(transport)
	return tls, v2ray, err
}

// singBoxTLS builds the TLS of a server at the address server; quic is TLS inside QUIC, where neither uTLS,
// fragments nor a forged handshake exist. tune gives what the profile leaves to the defaults.
func singBoxTLS(t profile.TLS, server string, quic bool, tune Tuning) (*option.OutboundTLSOptions, error) {
	if !t.Enabled {
		return nil, nil
	}
	options := &option.OutboundTLSOptions{
		Enabled:    true,
		DisableSNI: t.DisableSNI,
		ServerName: ace(t.ServerName),
		Insecure:   t.Insecure || (tune.Insecure && !t.Reality.Enabled),
		ALPN:       t.ALPN,
		MinVersion: t.MinVersion,
		MaxVersion: t.MaxVersion,
	}
	if !quic && !t.Reality.Enabled && (tune.Hardened || t.Fragment == profile.SwitchOn || (t.Fragment == "" && tune.Fragment)) {
		options.Fragment = C.TLSFragmentSegment
	}
	var err error
	if !quic {
		if options.Spoof, err = tune.spoofSNI(t, server); err != nil {
			return nil, err
		}
		if options.Spoof != "" {
			options.SpoofMethod = tune.SpoofMethod
		}
	}
	if options.CertificateSHA256, err = decodePins(t.CertificateSHA256, "tls.certificatePin"); err != nil {
		return nil, err
	}
	if options.CertificatePublicKeySHA256, err = decodePins(t.CertificatePublicKeySHA256, "tls.publicKeyPin"); err != nil {
		return nil, err
	}
	if t.ECH.Enabled {
		options.ECH = &option.OutboundECHOptions{Enabled: true, Config: t.ECH.Config, QueryServerName: ace(t.ECH.QueryServerName)}
	}
	if !quic {
		switch {
		case t.UTLS.Enabled || t.UTLS.Fingerprint != "":
			options.UTLS = &option.OutboundUTLSOptions{Enabled: true, Fingerprint: t.UTLS.Fingerprint}
		case t.Reality.Enabled:
			options.UTLS = &option.OutboundUTLSOptions{Enabled: true, Fingerprint: realityFingerprint}
		case tune.Fingerprint != "":
			options.UTLS = &option.OutboundUTLSOptions{Enabled: true, Fingerprint: tune.Fingerprint}
		}
	}
	if t.Reality.Enabled {
		options.Reality = &option.OutboundRealityOptions{Enabled: true, PublicKey: t.Reality.PublicKey, ShortID: t.Reality.ShortID}
	}
	return options, nil
}

// decodePins reads the pins of the field labelled label.
func decodePins(pins []string, label string) (badoption.Listable[[]byte], error) {
	var decoded badoption.Listable[[]byte]
	for _, pin := range pins {
		value, err := base64.StdEncoding.DecodeString(pin)
		if err != nil || len(value) != 32 {
			return nil, profile.NewProblem(profile.ProblemCertificatePin, "the certificate pin %q is not a base64 SHA-256", pin).In(label).About(pin)
		}
		decoded = append(decoded, value)
	}
	return decoded, nil
}

func singBoxTransport(t profile.Transport) (*option.V2RayTransportOptions, error) {
	switch t.Type {
	case profile.TransportTCP:
		if t.HeaderType != "http" {
			return nil, nil
		}
		// Xray's HTTP header obfuscation over raw TCP: in plain text sing-box's HTTP transport sends the same request.
		path := "/"
		if paths := splitList(t.Path); len(paths) > 0 {
			path = paths[0]
		}
		return &option.V2RayTransportOptions{Type: C.V2RayTransportTypeHTTP, HTTPOptions: option.V2RayHTTPOptions{
			Host: aceList(splitList(t.Host)), Path: path, Method: "GET", Headers: httpHeader(t.Headers, ""),
		}}, nil
	case profile.TransportWebSocket:
		return &option.V2RayTransportOptions{Type: C.V2RayTransportTypeWebsocket, WebsocketOptions: option.V2RayWebsocketOptions{
			Path:                t.Path,
			Headers:             httpHeader(t.Headers, ace(t.Host)),
			MaxEarlyData:        uint32(t.MaxEarlyData),
			EarlyDataHeaderName: t.EarlyDataHeaderName,
		}}, nil
	case profile.TransportGRPC:
		return &option.V2RayTransportOptions{Type: C.V2RayTransportTypeGRPC, GRPCOptions: option.V2RayGRPCOptions{ServiceName: t.ServiceName}}, nil
	case profile.TransportHTTP:
		return &option.V2RayTransportOptions{Type: C.V2RayTransportTypeHTTP, HTTPOptions: option.V2RayHTTPOptions{
			Host: aceList(splitList(t.Host)), Path: t.Path, Method: t.Method, Headers: httpHeader(t.Headers, ""),
		}}, nil
	case profile.TransportHTTPUpgrade:
		return &option.V2RayTransportOptions{Type: C.V2RayTransportTypeHTTPUpgrade, HTTPUpgradeOptions: option.V2RayHTTPUpgradeOptions{
			Host: ace(t.Host), Path: t.Path, Headers: httpHeader(t.Headers, ""),
		}}, nil
	case profile.TransportQUIC:
		return &option.V2RayTransportOptions{Type: C.V2RayTransportTypeQUIC}, nil
	}
	return nil, profile.NewProblem(profile.ProblemUnsupportedValue, "sing-box has no %q transport", t.Type).In("transport.type").About(t.Type)
}

// singBoxMultiplex builds the multiplex of a server; a profile that leaves it to the default takes tune's, which can
// be only where the protocol allows it, as not with XTLS Vision.
func singBoxMultiplex(m profile.Multiplex, tune Tuning, allowed bool) *option.OutboundMultiplexOptions {
	if m.Mode == profile.SwitchOff || (m.Mode == "" && (!tune.Multiplex || !allowed)) {
		return nil
	}
	options := &option.OutboundMultiplexOptions{
		Enabled:        true,
		Protocol:       cmp.Or(m.Protocol, tune.MuxProtocol),
		MaxConnections: m.MaxConnections,
		MinStreams:     m.MinStreams,
		MaxStreams:     m.MaxStreams,
		Padding:        m.Padding,
	}
	if m.MaxConnections == 0 && m.MinStreams == 0 && m.MaxStreams == 0 {
		options.MaxStreams = tune.MuxStreams
	}
	return options
}

// httpHeader copies headers; a non-empty host becomes the Host header.
func httpHeader(headers map[string]string, host string) badoption.HTTPHeader {
	if len(headers) == 0 && host == "" {
		return nil
	}
	result := make(badoption.HTTPHeader, len(headers)+1)
	for name, value := range headers {
		result[name] = badoption.Listable[string]{value}
	}
	if host != "" {
		for name := range result {
			if strings.EqualFold(name, "Host") {
				delete(result, name)
			}
		}
		result["Host"] = badoption.Listable[string]{host}
	}
	return result
}

// fieldDuration reads the duration of the field labelled label.
func fieldDuration(text, label string) (badoption.Duration, error) {
	value, err := duration(text)
	if err != nil {
		return 0, profile.NewProblem(profile.ProblemNotDuration, "%v", err).In(label).About(text)
	}
	return value, nil
}

func duration(text string) (badoption.Duration, error) {
	if text == "" {
		return 0, nil
	}
	value, err := time.ParseDuration(text)
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%q is not a duration", text)
	}
	return badoption.Duration(value), nil
}
