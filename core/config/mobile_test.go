package config

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"PorosCore/internal/boxmain"
	"PorosCore/profile"

	"github.com/gofrs/uuid/v5"
	"github.com/sagernet/sing-box/option"
	"golang.org/x/crypto/ssh"
)

func TestMobileFixtureSeparatesRemoteAndLoopback(t *testing.T) {
	server := profile.Profile{Type: profile.TypeVLESS, Server: "edge.example.org", ServerPort: 443,
		VLESS: &profile.VLESS{UUID: uuid.Must(uuid.NewV4()).String(), TLS: profile.TLS{Enabled: true}}}
	fixture := func(ip string) string {
		data, err := json.Marshal(map[string]string{"link": profile.PorosLink(server), "address": ip})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	data := fixture("192.0.2.7")
	opts, err := MobileFixture(data, true)
	if err != nil {
		t.Fatal(err)
	}
	out := opts.Outbounds[0].Options.(*option.VLESSOutboundOptions)
	if out.Server != "192.0.2.7" || out.TLS == nil || out.TLS.ServerName != server.Server || out.TLS.Insecure {
		t.Fatal("resolving the first hop changed TLS verification")
	}
	if _, err := MobileFixture(data, false); err == nil {
		t.Fatal("remote profile in local mode")
	}
	for _, bad := range []string{"{}", fixture("127.0.0.1"), fixture("10.0.2.2"), data + strings.Repeat(" ", 65536)} {
		if _, err := MobileFixture(bad, true); err == nil {
			t.Fatal("accepted invalid test input")
		}
	}
	server.VLESS.TLS.Insecure = true
	if _, err := MobileFixture(fixture("192.0.2.7"), true); err == nil {
		t.Fatal("accepted insecure TLS")
	}
	server.VLESS.TLS = profile.TLS{}
	if _, err := MobileFixture(fixture("192.0.2.7"), true); err == nil {
		t.Fatal("accepted plaintext")
	}
}

func TestMobileConnectionKeepsPresetAndTLS(t *testing.T) {
	server := profile.Profile{Type: profile.TypeVLESS, Server: "edge.example.org", ServerPort: 443,
		VLESS: &profile.VLESS{UUID: testUUID, TLS: profile.TLS{Enabled: true}}}
	address := netip.MustParseAddr("192.0.2.7")
	opts, err := MobileConnection(server, allPreset, address)
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Inbounds) != 1 || opts.Inbounds[0].Type != "tun" || !opts.Log.Disabled ||
		opts.DNS == nil || opts.Route == nil || opts.Route.Final.Tag != TagProxy || len(opts.Route.Rules) < 2 {
		t.Fatal("expected Android TUN, DNS and the preset's routing policy")
	}
	proxy := opts.Outbounds[0].Options.(*option.VLESSOutboundOptions)
	if proxy.Server != address.String() || proxy.TLS == nil || proxy.TLS.ServerName != server.Server {
		t.Fatal("address resolution changed TLS verification")
	}
	if _, err := MobileConnection(server, allPreset, netip.IPv4Unspecified()); err == nil {
		t.Fatal("accepted unspecified server address")
	}
	server.VLESS.TLS.Insecure = true
	if _, err := MobileConnection(server, allPreset, address); err == nil {
		t.Fatal("accepted insecure TLS")
	}
}

func testSSHProfile(t *testing.T) profile.Profile {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	p := mustParse(t, sampleLinks(t)["ssh"])
	p.SSH.HostKey = []string{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}
	return p
}

func TestMobileSSHRequiresHostKeyAndTCPResolver(t *testing.T) {
	server := testSSHProfile(t)
	server.Server, server.ServerPort = "10.0.2.2", 8022
	preset := allPreset
	preset.DNS = "192.0.2.53"
	if _, err := MobileConnection(server, preset, netip.MustParseAddr(server.Server)); err == nil {
		t.Fatal("accepted UDP resolver with a TCP-only server")
	}
	preset.DNS = "tls://192.0.2.53"
	if _, err := MobileConnection(server, preset, netip.MustParseAddr(server.Server)); err != nil {
		t.Fatal(err)
	}
	fixture := func(tcpOnly bool) string {
		data, err := json.Marshal(map[string]any{"local": profile.PorosLink(server), "tcpOnly": tcpOnly})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if _, err := MobileFixture(fixture(false), false); err == nil {
		t.Fatal("mismatched probe set")
	}
	opts, err := MobileFixture(fixture(true), false)
	if err != nil || opts.DNS == nil || len(opts.DNS.Servers) != 1 || opts.DNS.Servers[0].Type != "tcp" ||
		opts.DNS.Servers[0].Options.(*option.RemoteDNSServerOptions).Detour.Tag != TagProxy {
		t.Fatal("test resolver must go through SSH", err)
	}
	server.SSH.HostKey = []string{"ssh-ed25519 invalid"}
	if MobileSupported(server) {
		t.Fatal("accepted invalid host key")
	}
}

func TestMobileProtocols(t *testing.T) {
	links := sampleLinks(t)
	links["ssh pinned"] = profile.PorosLink(testSSHProfile(t))
	shadow := mustParse(t, links["ss over shadowtls"])
	shadow.Shadowsocks.UDPOverTCP = true
	links["shadowtls uot"] = profile.PorosLink(shadow)
	shadow.Shadowsocks.UDPOverTCP = false
	shadow.Shadowsocks.Multiplex = profile.Multiplex{Mode: profile.SwitchOn, Protocol: "h2mux"}
	links["shadowtls mux"] = profile.PorosLink(shadow)
	shadow.Shadowsocks.ShadowTLS.TLS.Insecure = true
	links["shadowtls insecure"] = profile.PorosLink(shadow)
	for _, name := range []string{"hysteria2", "hysteria v1"} {
		links[name+" single"] = strings.ReplaceAll(strings.ReplaceAll(links[name], "&mport=20000-30000", ""), "&hop_interval=30s", "")
	}
	links["trojan verified"] = "trojan://pw@proxy.example:443?sni=cert.example"
	links["ss plaintext"] = "ss://none:pw@proxy.example:443"
	links["snell raw"] = strings.Replace(links["snell v6"], "mode=unshaped", "mode=unsafe-raw", 1)
	links["vless plaintext"] = "vless://" + testUUID + "@proxy.example:443?security=none"
	links["http plaintext"] = "http://user:pw@proxy.example:8080"
	trojan := mustParse(t, links["trojan verified"])
	trojan.Trojan.TLS = profile.TLS{}
	links["trojan plaintext"] = profile.PorosLink(trojan)
	links["socks4"] = "socks4://proxy.example:1080"
	for _, cipher := range []string{"none", "zero", "auto"} {
		links["vmess "+cipher] = vmessLink(`"add":"vm.example.com","port":"443","aid":"0","scy":"` + cipher + `","net":"tcp"`)
	}
	open := map[string]bool{
		"snell raw":    true,
		"ss plaintext": true, "vless plaintext": true, "socks": true, "http plaintext": true,
		"vmess none": true, "vmess zero": true, "trojan plaintext": true, "vless raw http header": true,
	}
	ready := map[string]bool{
		"naive": true, "naive quic": false,
		"ssh pinned":        true,
		"ss over shadowtls": true, "shadowtls uot": true, "shadowtls mux": true,
		"vless reality vision": true, "vless reality grpc": true, "vless ws tls": true, "vless grpc tls": true,
		"vless httpupgrade": true, "vless h2": true, "vless quic": false,
		"vmess ws tls": true, "vmess grpc": true, "trojan verified": true, "trojan grpc": true, "anytls": true,
		"ss aead": true, "ss 2022 uot": true, "tuic": false, "hysteria2 single": false, "hysteria v1 single": false,
		"wireguard": false, "http": true, "vmess auto": true, "snell v4": true, "snell v6": true,
	}
	for name := range open {
		ready[name] = true
	}
	address := netip.MustParseAddr("192.0.2.7")
	for name, link := range links {
		t.Run(name, func(t *testing.T) {
			server := mustParse(t, link)
			tcp, supported := ready[name]
			if MobileSupported(server) != supported {
				t.Fatalf("want supported=%t", supported)
			}
			opts, err := MobileConnection(server, allPreset, address)
			if !supported {
				if err == nil {
					t.Fatal("blocked profile built a tunnel")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if MobileTCP(server) != tcp {
				t.Fatal("incorrect latency capability")
			}
			if MobileTCPOnly(server) != (name == "ssh pinned" || name == "ss over shadowtls" || name == "naive") {
				t.Fatal("incorrect packet capability")
			}
			if MobileUnencrypted(server) != open[name] {
				t.Fatal("incorrect first hop protection")
			}
			if server.Type == profile.TypeWireGuard {
				wg := opts.Endpoints[0].Options.(*option.WireGuardEndpointOptions)
				if opts.Route.Final.Tag != opts.Endpoints[0].Tag || wg.System || len(wg.Peers) != 1 ||
					wg.Peers[0].Address != address.String() || wg.Peers[0].Port != 51820 || wg.Peers[0].AllowedIPs != nil {
					t.Fatal("unexpected WireGuard endpoint or routing")
				}
			} else {
				out := opts.Outbounds[0].Options
				if ss, ok := out.(*option.ShadowsocksOutboundOptions); ok && server.Shadowsocks.ShadowTLS.Version != 0 {
					if ss.Detour.Tag == "" || opts.Outbounds[1].Tag != ss.Detour.Tag ||
						(opts.Outbounds[1].Options.(*option.ShadowTLSOutboundOptions)).TLS.ServerName != server.Shadowsocks.ShadowTLS.TLS.ServerName {
						t.Fatal("broken ShadowTLS detour or identity")
					}
					out = opts.Outbounds[1].Options
				}
				if out.(option.ServerOptionsWrapper).TakeServerOptions().Server != address.String() {
					t.Fatal("first hop was not pinned")
				}
				if tls, ok := out.(option.OutboundTLSOptionsWrapper); ok {
					settings := tls.TakeOutboundTLSOptions()
					if open[name] || name == "vmess auto" {
						if settings != nil && settings.Enabled {
							t.Fatal("unexpected TLS layer")
						}
					} else if settings == nil || settings.Insecure || settings.ServerName == "" ||
						(name == "trojan verified" && settings.ServerName != "cert.example") {
						t.Fatal("lost server identity")
					}
				}
			}
			data, err := (Configs{SingBox: opts}).SingBoxJSON()
			if err != nil {
				t.Fatal(err)
			}
			if err := boxmain.Check(data); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMobileLocalFixture(t *testing.T) {
	for _, field := range []map[string]string{
		{"local": "naive+https://user:pw@10.0.2.2:8443?sni=peer.poros.test&uot=1", "testCA": "not a certificate"},
		{"local": "trojan://pw@10.0.2.2:8443?sni=peer.poros.test", "testCA": "not a certificate"},
	} {
		data, _ := json.Marshal(field)
		if _, err := MobileFixture(string(data), false); err == nil {
			t.Fatal("invalid custom root was accepted")
		}
	}
	link := strings.Replace(sampleLinks(t)["wireguard"], "wg.example.com", "10.0.2.2", 1)
	fixture, _ := json.Marshal(map[string]string{"local": link})
	opts, err := MobileFixture(string(fixture), false)
	if err != nil || len(opts.Endpoints) != 1 || opts.Route.Final.Tag != TagProxy || len(opts.Outbounds) != 0 || opts.DNS != nil {
		t.Fatal("WireGuard check must route only to the loopback peer")
	}
	for _, test := range []struct {
		host  string
		valid bool
	}{
		{"10.0.2.2:8443", true}, {"10.0.2.2:80", false}, {"10.0.2.3:8443", false}, {"edge.example:8443", false},
	} {
		input := map[string]string{"local": "trojan://pw@" + test.host + "?sni=peer.example"}
		data, _ := json.Marshal(input)
		opts, err := MobileFixture(string(data), false)
		if test.valid != (err == nil) || err == nil && (len(opts.Outbounds) != 1 || opts.DNS != nil) {
			t.Fatal("unexpected local fixture policy")
		}
		if _, err := MobileFixture(string(data), true); err == nil {
			t.Fatal("local fixture accepted in remote mode")
		}
		input["link"] = input["local"]
		data, _ = json.Marshal(input)
		if _, err := MobileFixture(string(data), false); err == nil {
			t.Fatal("mixed fixture accepted")
		}
	}
}

func TestMobileCheck(t *testing.T) {
	id := uuid.Must(uuid.NewV4()).String()
	for _, test := range []struct {
		port int
		id   string
	}{
		{-1, id}, {0, id}, {1023, id}, {65536, id}, {8443, ""}, {8443, uuid.Nil.String()}, {8443, id + "@example.org"},
	} {
		if _, err := MobileCheck(test.port, test.id); err == nil {
			t.Fatal("accepted invalid test profile")
		}
	}
	cfg, err := MobileCheck(18443, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Inbounds) != 1 || len(cfg.Outbounds) != 1 || !cfg.Route.AutoDetectInterface || cfg.DNS != nil {
		t.Fatal("expected a single protected tunnel without another exit or resolver")
	}
	tun := cfg.Inbounds[0].Options.(*option.TunInboundOptions)
	if tun.AutoRoute || tun.StrictRoute || len(tun.Address) != 2 || tun.MTU < 1280 {
		t.Fatal("Android owns the routes of a dual-stack tunnel")
	}
	out := cfg.Outbounds[0].Options.(*option.VLESSOutboundOptions)
	if out.Server != "10.0.2.2" || out.ServerPort != 18443 || out.UUID != id || out.PacketEncoding == nil || *out.PacketEncoding != "" {
		t.Fatal("unexpected VLESS transport")
	}
}
