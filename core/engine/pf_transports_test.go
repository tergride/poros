//go:build (darwin && !ios) || poros_pf

package engine

import (
	"encoding/json"
	"net/netip"
	"slices"
	"testing"

	"PorosCore/config"
	"PorosCore/internal/network"
	"PorosCore/profile"
)

func TestPFActiveTransports(t *testing.T) {
	main := profile.Profile{Type: profile.TypeVLESS, Server: "main.example", ServerPort: 443, VLESS: &profile.VLESS{}}
	vpn := profile.Profile{Type: profile.TypeOpenVPN, Server: "vpn.example", ServerPort: 1194,
		OpenVPN: &profile.OpenVPN{Remotes: []profile.OpenVPNRemote{
			{Server: "backup.example", Port: 443, Network: "tcp6"},
			{Server: "vpn.example", Port: 1194, Network: "udp4"},
			{Server: "vpn.example", Port: 1195},
		}}}
	in := config.Input{
		Server:    profile.Profile{Type: profile.TypeChain},
		Links:     []profile.Profile{main, {Type: profile.TypeHTTP, Server: "192.0.2.99", ServerPort: 80}},
		Endpoints: []profile.Profile{vpn, {Type: profile.TypeWireGuard, Server: "192.0.2.3", ServerPort: 51820}},
		WARP:      &config.WARP{Server: "192.0.2.88", Port: 2408},
		Resolved: map[string]netip.Addr{
			"main.example":   netip.MustParseAddr("192.0.2.1"),
			"vpn.example":    netip.MustParseAddr("192.0.2.2"),
			"backup.example": netip.MustParseAddr("2001:db8::1"),
			"unused.example": netip.MustParseAddr("192.0.2.77"),
		},
	}
	want := network.PFEndpoints{
		{Address: netip.MustParseAddrPort("192.0.2.1:443"), Protocol: "tcp"},
		{Address: netip.MustParseAddrPort("192.0.2.2:1194"), Protocol: "udp"},
		{Address: netip.MustParseAddrPort("[2001:db8::1]:443"), Protocol: "tcp"},
		{Address: netip.MustParseAddrPort("192.0.2.2:1195"), Protocol: "udp"},
		{Address: netip.MustParseAddrPort("192.0.2.3:51820"), Protocol: "udp"},
	}
	got, err := pfEndpoints(in)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("wrong direct transports %v: %v", got, err)
	}
	delete(in.Resolved, "backup.example")
	if got, err = pfEndpoints(in); err == nil || len(got) != 0 {
		t.Fatal("an unresolved backup must fail the whole policy")
	}
	in.Endpoints = nil
	if got, err = pfEndpoints(in); err != nil || !slices.Equal(got, want[:1]) {
		t.Fatal("removed endpoints left permissions behind", got, err)
	}
}

func TestPFTransportProtocols(t *testing.T) {
	for _, tc := range []struct {
		p         profile.Profile
		protocols []string
	}{
		{profile.Profile{Type: profile.TypeOpenVPNBY, OpenVPN: &profile.OpenVPN{Network: "tcp4"}}, []string{"tcp"}},
		{profile.Profile{Type: profile.TypeOpenConnect, OpenConnect: &profile.OpenConnect{NoUDP: true}}, []string{"tcp"}},
		{profile.Profile{Type: profile.TypeOpenConnect, OpenConnect: &profile.OpenConnect{}}, []string{"tcp", "udp"}},
		{profile.Profile{Type: profile.TypeMASQUE, MASQUE: &profile.MASQUE{Version: 3}}, []string{"udp"}},
		{profile.Profile{Type: profile.TypeMASQUE, MASQUE: &profile.MASQUE{Version: 2}}, []string{"tcp"}},
		{profile.Profile{Type: profile.TypeHysteria2}, []string{"udp"}},
		{profile.Profile{Type: profile.TypeTrojan, Trojan: &profile.Trojan{Transport: profile.Transport{Type: profile.TransportQUIC}}}, []string{"udp"}},
		{profile.Profile{Type: profile.TypeShadowsocks, Shadowsocks: &profile.Shadowsocks{UDPOverTCP: true}}, []string{"tcp"}},
	} {
		tc.p.Server, tc.p.ServerPort = "192.0.2.10", 443
		got, err := pfEndpoints(config.Input{Server: tc.p})
		if err != nil || len(got) != len(tc.protocols) {
			t.Fatalf("%s: %v, %v", tc.p.Type, got, err)
		}
		for i, protocol := range tc.protocols {
			if got[i].Protocol != protocol {
				t.Errorf("%s: %v, want %v", tc.p.Type, got, tc.protocols)
			}
		}
	}
}

func TestPFXHTTPDownload(t *testing.T) {
	v := &profile.VLESS{Transport: profile.Transport{Type: profile.TransportXHTTP}}
	v.Transport.XHTTP.Extra = json.RawMessage(`{"downloadSettings":{"address":"down.example","port":8443,"network":"xhttp","security":"tls","tlsSettings":{"alpn":["h3"]}}}`)
	in := config.Input{
		Server:   profile.Profile{Type: profile.TypeVLESS, VLESS: v, Server: "192.0.2.1", ServerPort: 443},
		Resolved: map[string]netip.Addr{"down.example": netip.MustParseAddr("192.0.2.2")},
	}
	got, err := pfEndpoints(in)
	if err != nil || len(got) != 2 || !slices.Contains(got, network.PFEndpoint{Address: netip.MustParseAddrPort("192.0.2.2:8443"), Protocol: "udp"}) {
		t.Fatal("XHTTP download did not get its own transport", got, err)
	}
	v.Transport.XHTTP.Mode = "stream-one"
	if len(config.XrayHosts(in.Server, false)) != 0 {
		t.Error("stream-one must not resolve the unused download server")
	}
	for _, alpn := range [][]string{{"h3"}, {"h3", "h2"}} {
		v.TLS = profile.TLS{Enabled: true, ALPN: alpn}
		got, err = pfEndpoints(in)
		if err != nil || len(got) != 1 || got[0].Address.Port() != 443 || (got[0].Protocol == "udp") != (len(alpn) == 1) {
			t.Fatal("wrong XHTTP transport for stream-one", got, err)
		}
	}
}
