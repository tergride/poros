// Package config builds what the cores run: the sing-box config of a connection and, for servers only Xray runs,
// the Xray config behind a loopback bridge. It knows the server model, the routing presets and the user's switches,
// and nothing about processes, files or the network.
package config

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"time"

	"PorosCore/internal/netcheck"
	"PorosCore/profile"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/auth"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/common/json/badoption"
)

// Tags of the config.
const (
	TagProxy  = "proxy"
	TagDirect = "direct"
	tagMixed  = "mixed-in"
	// tagSystem is the port of the system proxy while the local proxy asks for a password.
	tagSystem    = "system-in"
	tagTun       = "tun-in"
	TagDNSRemote = "dns-remote"
	TagDNSDirect = "dns-direct"
	// tagDNSSystem resolves the name of a direct DNS server of the user's.
	tagDNSSystem = "dns-system"
	tagDNSHosts  = "dns-hosts"
	tagDNSFake   = "dns-fake"
)

// ipv6Global holds the IPv6 addresses of the internet: private and link-local ones are outside it.
var ipv6Global = netip.MustParsePrefix("2000::/3")

// The ranges of FakeIP. IPv6 takes a documentation range: the TUN keeps fc00::/7 out.
var (
	fakeIPRange4 = netip.MustParsePrefix("198.18.0.0/15")
	fakeIPRange6 = netip.MustParsePrefix("2001:db8::/32")
)

// The TUN of Poros.
const TunName = "poros-net"

var (
	tunAddress4 = netip.MustParsePrefix("172.19.1.1/24")
	tunAddress6 = netip.MustParsePrefix("fdfe:dcba:9877::1/96")
)

// The MTU of the TUN unless the settings give one.
const tunMTU = 1500

// TunOptions is how the TUN is made; the zero value is Poros's own TUN.
type TunOptions struct {
	MTU uint32
	// LooseRoute turns off sing-box's strict route. On Windows that route only blocks DNS past the TUN: programs that
	// bind to an interface go around the TUN either way, and only the block of the kill switch stops them.
	LooseRoute bool
	// Routing sends the subnets of the preset's rules «Direct» around the TUN by the routes of Windows.
	Routing            bool
	Address4, Address6 netip.Prefix
	// Bypass are the ranges that stay out of the TUN unless a rule sends them elsewhere than direct; nil is
	// PrivateRanges.
	Bypass []netip.Prefix
}

// PrivateRanges are the ranges the TUN keeps out by default.
func PrivateRanges() []netip.Prefix {
	return slices.Clone(privateRanges)
}

// The remote DNS: DoH by address, so that no lookup is needed to reach it.
const (
	remoteDNSServer = "8.8.8.8"
	remoteDNSPath   = "/dns-query"
)

// privateRanges stay out of the TUN unless a rule sends some of them elsewhere than direct: LAN, link-local and
// multicast traffic is no business of the server. The unicast ones are those of the networks behind endpoints too.
var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("224.0.0.0/4"), netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("ff00::/8"),
}

func privateUnicast(prefix netip.Prefix) bool {
	return prefix.Addr().IsPrivate()
}

var loopbackRanges = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}

// Input is everything a connection is built from.
type Input struct {
	// Refuse builds the connection of the kill switch without a server: what the preset sends to the server, its
	// DNS included, is refused, and the rest goes as the preset says. Server is not used.
	Refuse bool
	Server profile.Profile
	// Links are the servers of a chain, in its order.
	Links  []profile.Profile
	Preset Preset
	// Endpoints are the profiles of Preset.Endpoints, in its order. A connection that refuses has none: what the
	// preset sends to them is refused with the rest of the server's traffic.
	Endpoints []profile.Profile
	// WARP is the exit of the rules to OutboundWARP, nil while WARP is off: their traffic goes through the server
	// then. A connection that refuses has none either.
	WARP *WARP
	// Tun and the mixed inbound always exist; SystemProxy is the engine's business, not the config's.
	Tun        bool
	TunOptions TunOptions
	// AllowLAN opens the mixed inbound to other devices.
	AllowLAN bool
	// Auth is the name and password the mixed inbound asks for, nil for none. Windows passes no password to a
	// system proxy, so SystemPort is then a port of its own on loopback for it, without one.
	Auth       *ProxyAuth
	SystemPort uint16
	// DisableIPv6 answers names with IPv4 only and refuses IPv6 connections other than DNS. Names of connections
	// are resolved here, so that the server too reaches sites over IPv4. The TUN still takes IPv6, so that it never
	// goes around the tunnel.
	DisableIPv6   bool
	MixedPort     uint16
	RealityOnXray bool
	// LogLevel is sing-box's; "" is info.
	LogLevel string
	// FindProcess has sing-box find the program of each connection, for the statistics.
	FindProcess bool
	// Tuning is what the settings add to the server; the preset may harden it.
	Tuning Tuning
	// NTP is the clock of the core, nil for the system's.
	NTP *NTP
	// DNS is how names resolve. A connection that refuses resolves them as their traffic goes even when the
	// settings send all of them through the server: else no direct site would open.
	DNS DNS

	// For a server on Xray: the bridge and the default interface Xray binds to. Resolved holds the addresses of
	// XrayHosts, and those of ServerHosts that the system's DNS answered only with fake ones.
	Bridge    Bridge
	Interface string
	Resolved  map[string]netip.Addr
}

// NTP is a time server the core asks for its clock, for when the system's is wrong: certificates and time-bound
// protocols check against it.
type NTP struct {
	Server   string
	Port     uint16
	Interval time.Duration
	// Proxy asks through the server, else directly.
	Proxy bool
}

// ntpOptions is the clock of a connection; one that refuses has no way to the server and keeps the system's.
func ntpOptions(in Input) *option.NTPOptions {
	if in.NTP == nil || in.Refuse {
		return nil
	}
	options := &option.NTPOptions{
		Enabled:       true,
		Interval:      badoption.Duration(in.NTP.Interval),
		ServerOptions: option.ServerOptions{Server: ace(in.NTP.Server), ServerPort: in.NTP.Port},
	}
	if in.NTP.Proxy {
		options.Detour.Tag = TagProxy
	}
	return options
}

// ProxyAuth is the name and password of the local proxy.
type ProxyAuth struct {
	Username, Password string
}

// Configs is a built connection. Xray is nil when sing-box runs the server itself.
type Configs struct {
	SingBox option.Options
	Xray    []byte
}

// SingBoxJSON writes the sing-box config the way the core reads it.
func (c Configs) SingBoxJSON() ([]byte, error) {
	return json.MarshalContext(context.Background(), c.SingBox)
}

// Build builds a connection. A server neither core can run fails with an error matching profile.ErrUnsupported.
func Build(in Input) (Configs, error) {
	if !in.Refuse {
		if err := validateServer(in.Server, in.Links); err != nil {
			return Configs{}, err
		}
	}
	if err := in.Preset.Validate(); err != nil {
		return Configs{}, err
	}
	if in.MixedPort == 0 {
		return Configs{}, errors.New("the mixed port is missing")
	}
	preset, profiles := in.Preset, in.Endpoints
	var endpoints []option.Endpoint
	if in.Refuse {
		preset, profiles = preset.withoutEndpoints(), nil
	} else {
		var err error
		if endpoints, err = endpointParts(preset, profiles); err != nil {
			return Configs{}, err
		}
	}
	if in.Refuse || in.WARP == nil {
		preset = preset.withoutWARP()
	} else if preset.usesWARP() {
		warp, err := warpEndpoint(in.WARP)
		if err != nil {
			return Configs{}, fmt.Errorf("WARP: %w", err)
		}
		endpoints = append(endpoints, warp)
	}
	var configs Configs
	var proxy boxServer
	switch {
	case in.Refuse:
		proxy.outbounds = []option.Outbound{{Type: C.TypeBlock, Tag: TagProxy, Options: &option.StubOptions{}}}
	default:
		var bridge *option.Outbound
		if entry := Entry(in.Server, in.Links); RunsOnXray(entry, in.RealityOnXray) {
			if in.Bridge.Port == 0 || in.Bridge.Username == "" || in.Bridge.Password == "" {
				return Configs{}, errors.New("a server on Xray needs the bridge")
			}
			tag := entryTag(in.Server, TagProxy)
			xray, err := buildXray(in, entry, tag)
			if err != nil {
				return Configs{}, err
			}
			configs.Xray = xray
			b := bridgeOutbound(tag, in.Bridge)
			bridge = &b
		}
		var err error
		tune := in.Tuning
		tune.Hardened = tune.Hardened || in.Preset.Hardened
		if proxy, err = serverParts(in.Server, in.Links, TagProxy, bridge, tune); err != nil {
			return Configs{}, err
		}
	}

	logLevel := in.LogLevel
	if logLevel == "" {
		logLevel = "info"
	}
	if in.Refuse && in.DNS.Routing == RoutingProxy {
		in.DNS.Routing = RoutingAuto
	}
	dns, err := buildDNS(in, preset, profiles)
	if err != nil {
		return Configs{}, err
	}
	direct := &option.DirectOutboundOptions{}
	// All names through the server: so are those of direct connections the local proxy is asked for by name.
	if in.DNS.Routing == RoutingProxy && in.DNS.Object == "" {
		direct.DomainResolver = &option.DomainResolveOptions{Server: TagDNSRemote, Strategy: addressStrategy(in)}
	}
	configs.SingBox = option.Options{
		Log:       &option.LogOptions{Level: logLevel},
		DNS:       dns,
		Inbounds:  buildInbounds(in, preset),
		Outbounds: append(proxy.outbounds, option.Outbound{Type: C.TypeDirect, Tag: TagDirect, Options: direct}),
		Endpoints: slices.Concat(proxy.endpoints, endpoints),
		Route:     buildRoute(in, preset),
		NTP:       ntpOptions(in),
	}
	pinServers(&configs.SingBox, in.Resolved, addressStrategy(in))
	return configs, nil
}

// dnsServerHosts answers the names of the servers with the addresses the engine found past the TUN of another
// client, whose DNS gives fake addresses that lead only into that TUN.
const dnsServerHosts = "dns-server-hosts"

// pinServers has each outbound and endpoint that dials its servers itself, not through another, resolve them with
// resolved when it has all their names. The rest resolve as before, with the system's DNS.
func pinServers(options *option.Options, resolved map[string]netip.Addr, strategy option.DomainStrategy) {
	pinned := map[string]netip.Addr{}
	pin := func(raw any) {
		wrapper, ok := raw.(option.DialerOptionsWrapper)
		if !ok {
			return
		}
		dialer := wrapper.TakeDialerOptions()
		hosts := dialedNames(raw)
		if dialer.Detour.Tag != "" || dialer.DomainResolver != nil || len(hosts) == 0 {
			return
		}
		for _, host := range hosts {
			if _, ok := resolved[host]; !ok {
				return
			}
		}
		dialer.DomainResolver = &option.DomainResolveOptions{Server: dnsServerHosts, Strategy: strategy}
		wrapper.ReplaceDialerOptions(dialer)
		for _, host := range hosts {
			pinned[host] = resolved[host]
		}
	}
	for _, outbound := range options.Outbounds {
		pin(outbound.Options)
	}
	for _, endpoint := range options.Endpoints {
		pin(endpoint.Options)
	}
	if len(pinned) > 0 {
		options.DNS.Servers = append(options.DNS.Servers, hostsServer(dnsServerHosts, pinned))
	}
}

// dialedNames are the host names an outbound or endpoint dials; addresses need no lookup.
func dialedNames(raw any) []string {
	var hosts []string
	switch o := raw.(type) {
	case *option.WireGuardEndpointOptions:
		for _, peer := range o.Peers {
			hosts = append(hosts, peer.Address)
		}
	case *option.OpenVPNClientEndpointOptions:
		hosts = append(hosts, o.Server)
		for _, remote := range o.Servers {
			hosts = append(hosts, remote.Server)
		}
	case *option.OpenConnectEndpointOptions:
		if gateway, err := url.Parse(o.Server); err == nil {
			hosts = append(hosts, gateway.Hostname())
		}
	case option.ServerOptionsWrapper:
		hosts = append(hosts, o.TakeServerOptions().Server)
	}
	return slices.DeleteFunc(hosts, func(host string) bool { return host == "" || isIP(host) })
}

// addressStrategy is which address of a name a connection takes: IPv4 alone without IPv6, else the family the
// settings put first.
func addressStrategy(in Input) option.DomainStrategy {
	switch {
	case in.DisableIPv6:
		return option.DomainStrategy(C.DomainStrategyIPv4Only)
	case in.DNS.AddressFirst == AddressIPv4:
		return option.DomainStrategy(C.DomainStrategyPreferIPv4)
	case in.DNS.AddressFirst == AddressIPv6:
		return option.DomainStrategy(C.DomainStrategyPreferIPv6)
	}
	return option.DomainStrategy(C.DomainStrategyAsIS)
}

// endpointParts builds the endpoints of the connection. They dial their servers directly, not through the server.
func endpointParts(preset Preset, profiles []profile.Profile) ([]option.Endpoint, error) {
	if len(profiles) != len(preset.Endpoints) {
		return nil, errors.New("the profiles of the endpoints are missing")
	}
	var endpoints []option.Endpoint
	for i, p := range profiles {
		if !profile.IsEndpointType(p.Type) {
			return nil, fmt.Errorf("endpoint %d: unsupported profile type %s", i+1, p.Type)
		}
		if err := p.Validate(); err != nil {
			return nil, fmt.Errorf("endpoint %d: %w", i+1, err)
		}
		parts, err := singBoxServer(p, EndpointTag(i), Tuning{})
		if err != nil {
			return nil, fmt.Errorf("endpoint %d: %w", i+1, err)
		}
		endpoints = append(endpoints, parts.endpoints...)
	}
	return endpoints, nil
}

// bridgeOutbound reaches a server on Xray through the bridge Xray listens on.
func bridgeOutbound(tag string, bridge Bridge) option.Outbound {
	return option.Outbound{Type: C.TypeSOCKS, Tag: tag, Options: &option.SOCKSOutboundOptions{
		ServerOptions: option.ServerOptions{Server: "127.0.0.1", ServerPort: bridge.Port},
		Username:      bridge.Username,
		Password:      bridge.Password,
	}}
}

func buildInbounds(in Input, preset Preset) []option.Inbound {
	listen := netip.AddrFrom4([4]byte{127, 0, 0, 1})
	if in.AllowLAN {
		listen = netip.IPv4Unspecified()
	}
	mixed := &option.HTTPMixedInboundOptions{ListenOptions: option.ListenOptions{Listen: (*badoption.Addr)(&listen), ListenPort: in.MixedPort}}
	if in.Auth != nil {
		mixed.Users = []auth.User{{Username: in.Auth.Username, Password: in.Auth.Password}}
	}
	inbounds := []option.Inbound{{Type: C.TypeMixed, Tag: tagMixed, Options: mixed}}
	if in.SystemPort != 0 {
		loopback := netip.AddrFrom4([4]byte{127, 0, 0, 1})
		inbounds = append(inbounds, option.Inbound{Type: C.TypeMixed, Tag: tagSystem, Options: &option.HTTPMixedInboundOptions{
			ListenOptions: option.ListenOptions{Listen: (*badoption.Addr)(&loopback), ListenPort: in.SystemPort},
		}})
	}
	if in.Tun {
		t := in.TunOptions
		addresses := badoption.Listable[netip.Prefix]{cmpPrefix(t.Address4, tunAddress4), cmpPrefix(t.Address6, tunAddress6)}
		inbounds = append(inbounds, option.Inbound{Type: C.TypeTun, Tag: tagTun, Options: &option.TunInboundOptions{
			InterfaceName:       TunName,
			MTU:                 cmp.Or(t.MTU, tunMTU),
			Address:             addresses,
			AutoRoute:           true,
			StrictRoute:         !t.LooseRoute,
			RouteExcludeAddress: tunExcluded(preset, t),
		}})
	}
	return inbounds
}

// tunExcluded keeps broadcast and the private ranges out of the TUN, except those a rule sends elsewhere than
// direct: an excluded range never reaches the rules. The networks of an endpoint are known only once it is up, and
// are mostly private ones: with endpoints, the private unicast ranges stay in the TUN, and the rule of local networks
// sends what no endpoint takes direct.
//
// With Routing the subnets of rules «Direct» on addresses alone go around the TUN too, unless a rule above them sends
// some of their addresses elsewhere.
func tunExcluded(preset Preset, t TunOptions) badoption.Listable[netip.Prefix] {
	excluded := badoption.Listable[netip.Prefix]{netip.MustParsePrefix("255.255.255.255/32")}
	var claimed []netip.Prefix
	for _, rule := range preset.Rules {
		if t.Routing && rule.directAddresses() {
			for _, cidr := range rule.IPCIDR {
				prefix, _ := parsePrefix(cidr)
				if !slices.ContainsFunc(claimed, prefix.Overlaps) {
					excluded = append(excluded, prefix)
				}
			}
		}
		if rule.Action == ActionHijackDNS || (rule.Action == ActionRoute && rule.Outbound == OutboundDirect) {
			continue
		}
		// An inverted rule on addresses takes every address but its own, the private ones among them.
		if (rule.IPIsPrivate && !rule.Invert) || (rule.Invert && len(rule.IPCIDR) > 0) {
			return excluded
		}
		if rule.Invert {
			continue
		}
		for _, cidr := range rule.IPCIDR {
			prefix, _ := parsePrefix(cidr)
			claimed = append(claimed, prefix)
		}
	}
	bypass := t.Bypass
	if bypass == nil {
		bypass = privateRanges
	}
	for _, private := range bypass {
		taken := len(preset.Endpoints) > 0 && privateUnicast(private)
		for _, prefix := range claimed {
			taken = taken || prefix.Overlaps(private)
		}
		if !taken {
			excluded = append(excluded, private)
		}
	}
	return excluded
}

func buildRoute(in Input, preset Preset) *option.RouteOptions {
	var rules []option.Rule
	if in.DisableIPv6 && in.Tun {
		rules = append(rules, tunIPv6Block())
	}
	rules = append(rules, actionRule(option.RawDefaultRule{}, option.RuleAction{Action: C.RuleActionTypeSniff}))
	if in.DisableIPv6 {
		rules = append(rules, ipv6Block(), actionRule(option.RawDefaultRule{}, option.RuleAction{
			Action:         C.RuleActionTypeResolve,
			ResolveOptions: option.RouteActionResolve{Strategy: option.DomainStrategy(C.DomainStrategyIPv4Only)},
		}))
	}
	if in.AllowLAN {
		rules = append(rules, lanGuard())
	}
	// The networks of the endpoints come right after the DNS queries, before the user's rules: an endpoint is the one
	// way to them.
	head := dnsHead(preset.Rules)
	for _, rule := range preset.Rules[:head] {
		rules = append(rules, routeRule(rule))
	}
	for i := range preset.Endpoints {
		if in.Endpoints[i].Type == profile.TypeWireGuard {
			// A peer carries only the routes the user assigned to its endpoint.
			continue
		}
		tag := EndpointTag(i)
		rules = append(rules, actionRule(option.RawDefaultRule{PreferredBy: badoption.Listable[string]{tag}},
			option.RuleAction{Action: C.RuleActionTypeRoute, RouteOptions: option.RouteActionOptions{Outbound: option.OutboundReference{Tag: tag}}}))
	}
	for _, rule := range preset.Rules[head:] {
		rules = append(rules, routeRule(rule))
	}
	final := TagProxy
	switch preset.DefaultOutbound {
	case OutboundDirect:
		final = TagDirect
	case OutboundBlock:
		final = TagDirect
		rules = append(rules, actionRule(option.RawDefaultRule{}, option.RuleAction{Action: C.RuleActionTypeReject}))
	}
	resolver := &option.DomainResolveOptions{Server: TagDNSDirect, Strategy: addressStrategy(in)}
	return &option.RouteOptions{
		Rules:                 rules,
		Final:                 option.OutboundReference{Tag: final},
		AutoDetectInterface:   in.Tun,
		DefaultDomainResolver: resolver,
		FindProcess:           in.FindProcess,
	}
}

// ipv6Block refuses IPv6 connections at once, so that programs fall back to IPv4; DNS over IPv6 is still answered.
// Of the TUN's it has what tunIPv6Block leaves: port 53.
func ipv6Block() option.Rule {
	return option.Rule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalRule{
		RawLogicalRule: option.RawLogicalRule{Mode: C.LogicalTypeAnd, Rules: []option.Rule{
			{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{IPVersion: 6}}},
			{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{
				Protocol: badoption.Listable[string]{C.ProtocolDNS},
				Invert:   true,
			}}},
		}},
		RuleAction: refusal(),
	}}
}

// tunIPv6Block refuses IPv6 of the TUN before the handshake. It comes before the sniffing, where sing-box stops
// deciding about a TCP connection before it: a program that got the handshake does not go on to IPv4. Port 53 is the
// DNS, which the TUN answers itself.
func tunIPv6Block() option.Rule {
	return option.Rule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalRule{
		RawLogicalRule: option.RawLogicalRule{Mode: C.LogicalTypeAnd, Rules: []option.Rule{
			{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{
				Inbound:   badoption.Listable[string]{tagTun},
				IPVersion: 6,
			}}},
			{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{
				Port:   badoption.Listable[uint16]{53},
				Invert: true,
			}}},
		}},
		RuleAction: refusal(),
	}}
}

// refusal tells each connection it is refused. By default sing-box turns to dropping them in silence after 50 in 30
// seconds, and a program would wait for each before it tries IPv4.
func refusal() option.RuleAction {
	return option.RuleAction{Action: C.RuleActionTypeReject, RejectOptions: option.RejectActionOptions{NoDrop: true}}
}

// lanGuard keeps other devices on the mixed inbound away from this computer's own services.
func lanGuard() option.Rule {
	return option.Rule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalRule{
		RawLogicalRule: option.RawLogicalRule{Mode: C.LogicalTypeAnd, Rules: []option.Rule{
			{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{
				Inbound:      badoption.Listable[string]{tagMixed},
				IPCIDR:       prefixables(loopbackRanges),
				Domain:       badoption.Listable[string]{"localhost"},
				DomainSuffix: badoption.Listable[string]{".localhost"},
			}}},
			{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{
				SourceIPCIDR: prefixables(loopbackRanges),
				Invert:       true,
			}}},
		}},
		RuleAction: option.RuleAction{Action: C.RuleActionTypeReject},
	}}
}

// dnsHead counts the rules of DNS queries a preset starts with.
func dnsHead(rules []Rule) int {
	n := 0
	for n < len(rules) && rules[n].Action == ActionHijackDNS {
		n++
	}
	return n
}

func routeRule(rule Rule) option.Rule {
	action := option.RuleAction{Action: rule.Action}
	if rule.Action == ActionRoute {
		action.RouteOptions.Outbound.Tag = rule.Outbound
	}
	conditions := rule.conditions()
	if !rule.separate() {
		var raw option.RawDefaultRule
		for _, fill := range conditions {
			fill(&raw)
		}
		raw.Invert = rule.Invert
		return actionRule(raw, action)
	}
	parts := make([]option.Rule, len(conditions))
	for i, fill := range conditions {
		var raw option.RawDefaultRule
		fill(&raw)
		parts[i] = option.Rule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: raw}}
	}
	return option.Rule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalRule{
		RawLogicalRule: option.RawLogicalRule{Mode: C.LogicalTypeAnd, Rules: parts, Invert: rule.Invert},
		RuleAction:     action,
	}}
}

func actionRule(raw option.RawDefaultRule, action option.RuleAction) option.Rule {
	return option.Rule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: raw, RuleAction: action}}
}

func prefixables(prefixes []netip.Prefix) badoption.Listable[*badoption.Prefixable] {
	result := make(badoption.Listable[*badoption.Prefixable], len(prefixes))
	for i := range prefixes {
		result[i] = (*badoption.Prefixable)(&prefixes[i])
	}
	return result
}

// buildDNS resolves names the way the settings say. As their traffic goes: the names of direct traffic with the
// direct DNS, the system's unless the preset has its own, the names an endpoint's rules send to it with the DNS it was
// given, and the rest with the remote DNS through the server, in the order of the rules, so that a name follows the
// same rule as its connection. Before any rule, ready answers, the hosts file, the domains of the endpoints and
// FakeIP with its exceptions answer what they have. An own dns object of the settings replaces all of it.
func buildDNS(in Input, preset Preset, endpoints []profile.Profile) (*option.DNSOptions, error) {
	if in.DNS.Object != "" {
		options, err := parseDNSObject(in.DNS.Object)
		if err != nil {
			return nil, err
		}
		// The addresses of servers resolve with dns-direct: the system's DNS unless the object has its own.
		if !slices.ContainsFunc(options.Servers, func(s option.DNSServerOptions) bool { return s.Tag == TagDNSDirect }) {
			options.Servers = append(options.Servers, option.DNSServerOptions{Type: C.DNSTypeLocal, Tag: TagDNSDirect, Options: &option.LocalDNSServerOptions{}})
		}
		return options, nil
	}
	text := preset.DNS
	if text == "" {
		text = "https://" + remoteDNSServer + remoteDNSPath
	}
	// Validate has read both already.
	remote, _ := remoteDNS(text)
	servers := []option.DNSServerOptions{remote}
	if preset.DirectDNS == "" || preset.DirectDNS == SystemDNS {
		servers = append(servers, option.DNSServerOptions{Type: C.DNSTypeLocal, Tag: TagDNSDirect, Options: &option.LocalDNSServerOptions{}})
	} else {
		direct, _ := directDNS(preset.DirectDNS)
		servers = append(servers, direct, option.DNSServerOptions{Type: C.DNSTypeLocal, Tag: tagDNSSystem, Options: &option.LocalDNSServerOptions{}})
	}
	addresses := badoption.Listable[option.DNSQueryType]{option.DNSQueryType(1), option.DNSQueryType(28)}
	route := func(server string) option.DNSRuleAction {
		return option.DNSRuleAction{Action: C.RuleActionTypeRoute, RouteOptions: option.DNSRouteActionOptions{Server: server}}
	}
	rules := answerRules(in.DNS.Answers)
	if in.DNS.Hosts {
		// The hosts server answers no name it lacks, so only those it has go to it.
		servers = append(servers, option.DNSServerOptions{Type: C.DNSTypeHosts, Tag: tagDNSHosts, Options: &option.HostsDNSServerOptions{}})
		rules = append(rules, option.DNSRule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{
			RawDefaultDNSRule: option.RawDefaultDNSRule{PreferredBy: badoption.Listable[string]{tagDNSHosts}, QueryType: addresses},
			DNSRuleAction:     route(tagDNSHosts),
		}})
	}
	for i, p := range endpoints {
		tag := dnsEndpointTag(i)
		if p.Type == profile.TypeWireGuard {
			// WireGuard has no pushed DNS. Resolve its rules through the same peer.
			dns, err := dnsServer(text, tag, option.DialerOptions{Detour: option.OutboundReference{Tag: EndpointTag(i)}}, TagDNSDirect)
			if err != nil {
				return nil, err
			}
			servers = append(servers, dns)
			continue
		}
		servers = append(servers, endpointDNS(p, i))
		rules = append(rules, option.DNSRule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{
			RawDefaultDNSRule: option.RawDefaultDNSRule{PreferredBy: badoption.Listable[string]{tag}},
			DNSRuleAction:     route(tag),
		}})
	}
	// Only the queries of programs get fake addresses: sing-box resolves its own connections with real ones.
	if in.DNS.FakeIP && in.Tun {
		servers, rules = addFakeIPExceptions(in, preset, servers, rules)
		fake := &option.FakeIPDNSServerOptions{Inet4Range: (*badoption.Prefix)(&fakeIPRange4)}
		if !in.DisableIPv6 {
			fake.Inet6Range = (*badoption.Prefix)(&fakeIPRange6)
		}
		servers = append(servers, option.DNSServerOptions{Type: C.DNSTypeFakeIP, Tag: tagDNSFake, Options: fake})
		rules = append(rules, option.DNSRule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalDNSRule{
			RawLogicalDNSRule: option.RawLogicalDNSRule{Mode: C.LogicalTypeAnd, Rules: []option.DNSRule{
				{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{RawDefaultDNSRule: option.RawDefaultDNSRule{QueryType: addresses}}},
				{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{RawDefaultDNSRule: option.RawDefaultDNSRule{DomainRegex: []string{netcheck.ProbePattern}, Invert: true}}},
			}},
			DNSRuleAction: route(tagDNSFake),
		}})
	}
	final, byRules := TagDNSRemote, false
	switch in.DNS.Routing {
	case RoutingProxy:
	case RoutingDirect:
		final = TagDNSDirect
	default:
		byRules = true
		if preset.DefaultOutbound == OutboundDirect {
			final = TagDNSDirect
		}
	}
	// The names of direct connections get no IPv6 address while the network has none: the TUN takes a connection
	// before its way out fails, and a program that got it does not go on to IPv4. The rules go in their order, so
	// that a name of the server keeps its addresses, whichever DNS answers it.
	withhold := in.Tun && !in.DisableIPv6
	for _, rule := range preset.Rules {
		if rule.Action != ActionRoute {
			continue
		}
		server := final
		if byRules {
			server = TagDNSRemote
			if rule.Outbound == OutboundDirect {
				server = TagDNSDirect
			} else if n, ok := endpointIndex(rule.Outbound); ok {
				server = dnsEndpointTag(n)
			}
		}
		dns, ok := dnsRule(rule, route(server))
		if !ok {
			continue
		}
		if withhold {
			match, _ := dnsRule(rule, option.DNSRuleAction{})
			if rule.Outbound == OutboundDirect {
				rules = append(rules, withoutIPv6(noAddresses(), match))
			} else if !byRules {
				rules = append(rules, withoutIPv6(route(server), match))
			}
		}
		if byRules {
			rules = append(rules, dns)
		}
	}
	if withhold && preset.DefaultOutbound == OutboundDirect {
		rules = append(rules, withoutIPv6(noAddresses()))
	}
	// Private reverse zones (including DNS-SD) have no public answers.
	// Keep explicit preset, endpoint and private resolver rules ahead of this fallback.
	if in.Tun && (final == TagDNSRemote || preset.DirectDNS == "" || preset.DirectDNS == SystemDNS) {
		zones := []string{"10.in-addr.arpa", "168.192.in-addr.arpa", "254.169.in-addr.arpa", "c.f.ip6.arpa", "d.f.ip6.arpa"}
		for i := 16; i <= 31; i++ {
			zones = append(zones, fmt.Sprintf("%d.172.in-addr.arpa", i))
		}
		rules = append(rules, option.DNSRule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{
			RawDefaultDNSRule: option.RawDefaultDNSRule{QueryType: []option.DNSQueryType{12}, DomainSuffix: zones},
			DNSRuleAction:     noAddresses(),
		}})
	}
	options := &option.DNSOptions{RawDNSOptions: option.RawDNSOptions{Servers: servers, Rules: rules, Final: final}}
	client := &options.DNSClientOptions
	client.Strategy = addressStrategy(in)
	client.DisableCache, client.CacheCapacity, client.DisableExpire = in.DNS.NoCache, in.DNS.CacheSize, in.DNS.IgnoreTTL
	if in.DNS.Optimistic && !in.DNS.NoCache && !in.DNS.IgnoreTTL {
		client.Optimistic = &option.OptimisticDNSOptions{Enabled: true}
	}
	client.Timeout = badoption.Duration(in.DNS.Timeout)
	if in.DNS.ClientSubnet.IsValid() {
		subnet := in.DNS.ClientSubnet
		client.ClientSubnet = (*badoption.Prefixable)(&subnet)
	}
	return options, nil
}

// withoutIPv6 gives action to the queries for IPv6 addresses that all of matches take, while the adapter of the
// default route has no global IPv6 address. Each query looks anew, so a change of the network needs no restart.
func withoutIPv6(action option.DNSRuleAction, matches ...option.DNSRule) option.DNSRule {
	global := ipv6Global
	parts := []option.DNSRule{
		{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{RawDefaultDNSRule: option.RawDefaultDNSRule{
			QueryType: badoption.Listable[option.DNSQueryType]{option.DNSQueryType(28)},
		}}},
		{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{RawDefaultDNSRule: option.RawDefaultDNSRule{
			DefaultInterfaceAddress: badoption.Listable[*badoption.Prefixable]{(*badoption.Prefixable)(&global)},
			Invert:                  true,
		}}},
	}
	return option.DNSRule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalDNSRule{
		RawLogicalDNSRule: option.RawLogicalDNSRule{Mode: C.LogicalTypeAnd, Rules: append(parts, matches...)},
		DNSRuleAction:     action,
	}}
}

// noAddresses answers that the name is there and has no address of the kind asked.
func noAddresses() option.DNSRuleAction {
	success := option.DNSRCode(0)
	return option.DNSRuleAction{Action: C.RuleActionTypePredefined, PredefinedOptions: option.DNSRouteActionPredefined{Rcode: &success}}
}

func dnsEndpointTag(i int) string {
	return "dns-" + EndpointTag(i)
}

// endpointDNS is the DNS an endpoint was given by its server, reached through the endpoint. It answers the names of
// the endpoint's domains and, sent there by a rule, any other name.
func endpointDNS(p profile.Profile, i int) option.DNSServerOptions {
	if p.Type == profile.TypeOpenConnect {
		return option.DNSServerOptions{Type: C.DNSTypeOpenConnect, Tag: dnsEndpointTag(i), Options: &option.OpenConnectDNSServerOptions{
			Endpoint: EndpointTag(i), AcceptDefaultResolvers: true,
		}}
	}
	return option.DNSServerOptions{Type: C.DNSTypeOpenVPN, Tag: dnsEndpointTag(i), Options: &option.OpenVPNDNSServerOptions{
		Endpoint: EndpointTag(i), AcceptDefaultResolvers: true,
	}}
}

// dnsRule is the DNS rule of a rule on names and programs: a query has neither an address, a port nor a protocol of
// the connection to come, so a rule with one of them has no DNS rule.
func dnsRule(rule Rule, action option.DNSRuleAction) (option.DNSRule, bool) {
	if len(rule.Protocol)+len(rule.Network)+len(rule.IPCIDR)+len(rule.SourceIPCIDR)+len(rule.Port)+len(rule.PortRange) > 0 ||
		rule.IPVersion != 0 || rule.IPIsPrivate {
		return option.DNSRule{}, false
	}
	var fills []func(raw *option.RawDefaultDNSRule)
	add := func(set bool, fill func(raw *option.RawDefaultDNSRule)) {
		if set {
			fills = append(fills, fill)
		}
	}
	add(len(rule.Domain) > 0, func(raw *option.RawDefaultDNSRule) { raw.Domain = aceList(rule.Domain) })
	add(len(rule.DomainSuffix) > 0, func(raw *option.RawDefaultDNSRule) { raw.DomainSuffix = aceList(rule.DomainSuffix) })
	add(len(rule.DomainKeyword) > 0, func(raw *option.RawDefaultDNSRule) { raw.DomainKeyword = rule.DomainKeyword })
	add(len(rule.DomainRegex) > 0, func(raw *option.RawDefaultDNSRule) { raw.DomainRegex = rule.DomainRegex })
	for _, p := range rule.programs() {
		add(true, func(raw *option.RawDefaultDNSRule) {
			raw.ProcessName, raw.ProcessPath, raw.ProcessPathRegex = p.names, p.paths, p.patterns
		})
	}
	if len(fills) == 0 {
		return option.DNSRule{}, false
	}
	if !rule.separate() {
		var raw option.RawDefaultDNSRule
		for _, fill := range fills {
			fill(&raw)
		}
		raw.Invert = rule.Invert
		return option.DNSRule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{RawDefaultDNSRule: raw, DNSRuleAction: action}}, true
	}
	parts := make([]option.DNSRule, len(fills))
	for i, fill := range fills {
		var raw option.RawDefaultDNSRule
		fill(&raw)
		parts[i] = option.DNSRule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultDNSRule{RawDefaultDNSRule: raw}}
	}
	return option.DNSRule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalDNSRule{
		RawLogicalDNSRule: option.RawLogicalDNSRule{Mode: C.LogicalTypeAnd, Rules: parts, Invert: rule.Invert},
		DNSRuleAction:     action,
	}}, true
}

func cmpPrefix(prefix, fallback netip.Prefix) netip.Prefix {
	if prefix.IsValid() {
		return prefix
	}
	return fallback
}
