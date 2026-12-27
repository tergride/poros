package config

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"PorosCore/profile"

	"github.com/gofrs/uuid/v5"
	"github.com/sagernet/sing-box/option"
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
