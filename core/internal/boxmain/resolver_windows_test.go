//go:build windows && amd64 && poros_tun_service

package boxmain

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"PorosCore/internal/network"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func resolverRequest() network.TunnelRequest {
	return network.TunnelRequest{
		Request: network.Request{MTU: 1500, V4: netip.MustParsePrefix("172.19.1.1/24"), V6: netip.MustParsePrefix("fdfe:dcba:9877::1/96")},
		Strict:  true,
	}
}

func dnsOptions(t *testing.T, servers string) *option.DNSOptions {
	t.Helper()
	opts, err := parseConfig(newBoxContext(), []byte(`{"dns":{"servers":[`+servers+`]}}`))
	if err != nil {
		t.Fatal(err)
	}
	return opts.DNS
}

func TestTunnelDNSPermits(t *testing.T) {
	opts := dnsOptions(t, `
        {"type":"udp","tag":"dns-direct","server":"192.168.10.1"},
        {"type":"local","tag":"dns-system"},
        {"type":"tcp","tag":"second","server":"2001:db8::1","server_port":53},
        {"type":"udp","tag":"same","server":"192.168.10.1","server_port":53},
        {"type":"udp","tag":"elsewhere","server":"192.0.2.4","server_port":5353},
        {"type":"tcp","tag":"remote","server":"192.0.2.5","detour":"proxy"},
        {"type":"https","tag":"https","server":"192.0.2.6"},
        {"type":"tls","tag":"tls","server":"192.0.2.7"}`)
	r := resolverRequest()
	if err := prepareTunnelDNS(opts, false, &r, func() ([]netip.Addr, error) {
		t.Fatal("numeric direct server should not use the system resolver")
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	want := []network.Resolver{
		{Address: netip.MustParseAddr("192.168.10.1"), Protocol: network.ResolverUDP},
		{Address: netip.MustParseAddr("192.168.10.1"), Protocol: network.ResolverTCP},
		{Address: netip.MustParseAddr("2001:db8::1"), Protocol: network.ResolverTCP},
	}
	if !slices.Equal(r.Resolvers, want) || len(opts.Servers) != 7 {
		t.Fatalf("unexpected permits: %+v", r.Resolvers)
	}
}

func TestTunnelLocalDNS(t *testing.T) {
	opts := dnsOptions(t, `
        {"type":"https","tag":"dns-direct","server":"resolver.example","domain_resolver":"dns-system"},
        {"type":"local","tag":"dns-system"},
        {"type":"local","tag":"dns-exception-0"}`)
	r := resolverRequest()
	calls := 0
	upstream := netip.MustParseAddr("192.168.10.1")
	if err := prepareTunnelDNS(opts, false, &r, func() ([]netip.Addr, error) {
		calls++
		return []netip.Addr{netip.MustParseAddr("::1"), r.V4.Addr().Next(), r.V6.Addr().Next(), upstream}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(opts.Servers) != 3 || len(r.Resolvers) != 2 || r.Resolvers[0].Address != upstream || r.Resolvers[1].Address != upstream {
		t.Fatal("wrong DNS permissions")
	}
	for _, s := range opts.Servers[1:] {
		if s.Type != C.DNSTypeUDP || remoteServer(s).Server != upstream.String() {
			t.Fatal("unpinned local DNS")
		}
	}
}

func TestTunnelDNSRejectsAmbiguousEndpoints(t *testing.T) {
	for _, server := range []string{
		`{"type":"local","tag":"dns-system"}`,
		`{"type":"udp","server":"resolver.example"}`,
		`{"type":"udp","server":"127.0.0.1"}`,
		`{"type":"tcp","server":"172.19.1.2"}`,
	} {
		r := resolverRequest()
		opts := dnsOptions(t, server)
		if err := prepareTunnelDNS(opts, true, &r, func() ([]netip.Addr, error) { return nil, errors.New("no DNS") }); err == nil {
			t.Fatalf("unsafe server %s", server)
		}
		r.Strict = false
		r.Resolvers = nil
		if err := prepareTunnelDNS(opts, true, &r, nil); err != nil || len(r.Resolvers) > 0 {
			t.Fatal("loose route created permissions")
		}
	}
}

func TestServiceTunnelPeers(t *testing.T) {
	opts, err := parseConfig(newBoxContext(), []byte(`{"inbounds":[{"type":"tun","tag":"tun-in","interface_name":"poros-net","address":["172.19.1.1/24","fdfe:dcba:9877::1/96"],"mtu":1500,"auto_route":true,"strict_route":true}],"route":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := externalInbound(opts, true)
	if err != nil || spec.InterfaceName != network.InterfaceName || len(opts.Route.Rules) != 1 {
		t.Fatal("external inbound", err)
	}
	rule := opts.Route.Rules[0].DefaultOptions
	if rule.Action != C.RuleActionTypeHijackDNS || len(rule.IPCIDR) != 2 || len(rule.Port) != 1 || rule.Port[0] != 53 {
		t.Fatal("invalid DNS rule")
	}
	for i, p := range rule.IPCIDR {
		got := netip.Prefix(*p)
		if !got.IsSingleIP() || got.Addr() != spec.Address[i].Addr().Next() {
			t.Fatal("wrong DNS peer")
		}
	}
	opts.Inbounds = append(opts.Inbounds, opts.Inbounds[0])
	if _, err := externalInbound(opts, true); err == nil {
		t.Fatal("two tunnel inbounds accepted")
	}
}
