package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"PorosCore/config"
	"PorosCore/internal/boxmain"
	"PorosCore/profile"

	mDNS "github.com/miekg/dns"
	"github.com/sagernet/bbolt"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/service"
)

// The DNS page of the settings: what a data folder starts with, what is refused, and the servers presets take by
// default.
func TestDNSSettings(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	settings, err := e.Settings()
	if err != nil || settings.DNSRouting != DNSRoutingAuto || !settings.DNSHosts || !settings.DNSCache || settings.DNSCacheSize != 4096 ||
		settings.DNSTimeout != 10 || settings.FakeIP || settings.DNSRemote != "" || settings.DNSDirect != "" {
		t.Fatalf("the defaults: %+v, %v", settings, err)
	}
	for name, change := range map[string]func(s *Settings){
		"a server that is none":    func(s *Settings) { s.DNSRemote = "dns.example" },
		"a direct one":             func(s *Settings) { s.DNSDirect = "ftp://dns.example" },
		"a way of names":           func(s *Settings) { s.DNSRouting = "both" },
		"a family":                 func(s *Settings) { s.AddressFirst = "ipv5" },
		"an answer":                func(s *Settings) { s.DNSAnswers = "nas.home" },
		"a misplaced wildcard":     func(s *Settings) { s.FakeIPExceptions = "a.*.example" },
		"no exception DNS server":  func(s *Settings) { s.FakeIPCustomDNS = true },
		"a cache of nothing":       func(s *Settings) { s.DNSCacheSize = 0 },
		"no wait":                  func(s *Settings) { s.DNSTimeout = 0 },
		"a subnet":                 func(s *Settings) { s.DNSClientSubnet = "203.0.113.0/33" },
		"an optimistic eternity":   func(s *Settings) { s.DNSIgnoreTTL, s.DNSOptimistic = true, true },
		"an object of a mistake":   func(s *Settings) { s.DNSObject = `{"servers":[{"type":"local","tag":"local","detour":"proxi"}]}` },
		"an object that is no one": func(s *Settings) { s.DNSObject = `[]` },
	} {
		wrong := settings
		change(&wrong)
		if _, err := e.SetSettings(wrong); reason(err) != ReasonInvalidValue {
			t.Errorf("%s: %v", name, err)
		}
	}
	right := settings
	right.DNSRemote, right.DNSDirect, right.DNSRouting = "tls://1.1.1.1", "https://dns.example/dns-query", DNSRoutingProxy
	right.DNSAnswers, right.DNSClientSubnet, right.AddressFirst = "nas.home 192.168.1.20", "203.0.113.7", AddressFirstIPv4
	right.DNSObject = `{"servers":[{"type":"https","tag":"remote","server":"1.1.1.1","detour":"proxy"}],"final":"remote"}`
	if _, err := e.SetSettings(right); err != nil {
		t.Fatal(err)
	}
	dns := dnsOf(right)
	if dns.Routing != config.RoutingProxy || len(dns.Answers) != 1 || dns.ClientSubnet.String() != "203.0.113.7/32" || dns.Object == "" {
		t.Errorf("the DNS of a connection: %+v", dns)
	}

	// A preset with «By default» takes the servers of the settings; its own stay.
	preset, _, _ := e.preset("all")
	if got := withDefaultDNS(preset, right); got.DNS != "tls://1.1.1.1" || got.DirectDNS != "https://dns.example/dns-query" {
		t.Errorf("the default servers: %+v", got)
	}
	preset.DNS = "https://9.9.9.9/dns-query"
	if got := withDefaultDNS(preset, right); got.DNS != "https://9.9.9.9/dns-query" {
		t.Errorf("the preset's own server: %+v", got)
	}

	check := e.Handlers()[MethodDNSCheck]
	if _, err := check(t.Context(), json.RawMessage(`{"object":"{\"servers\":[{\"type\":\"local\",\"tag\":\"local\"}]}"}`)); err != nil {
		t.Errorf("a right object: %v", err)
	}
	if _, err := check(t.Context(), json.RawMessage(`{"object":"{\"final\":\"remote\"}"}`)); reason(err) != ReasonInvalidValue {
		t.Errorf("a final server the object has not: %v", err)
	}
}

// Earlier data and backups have no exception fields. Decoding them over the defaults must keep FakeIP as it was.
func TestFakeIPExceptionSettings(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	current := DefaultSettings()
	current.FakeIP = true
	if err := e.db.Update(func(tx *bbolt.Tx) error {
		return putJSON(tx, bucketSettings, keySettings, map[string]bool{"fakeIp": true})
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := e.Settings(); err != nil || got != current {
		t.Fatalf("settings before exceptions: %+v, %v", got, err)
	}
	current.FakeIPExceptions = "*.private.example\nexact.example"
	current.FakeIPCustomDNS = true
	current.FakeIPDNSServers = "192.0.2.53\n192.0.2.54"
	if _, err := e.SetSettings(current); err != nil {
		t.Fatal(err)
	}
	if got := dnsOf(current).Exceptions; len(got.Domains) != 1 || len(got.Suffixes) != 1 || len(got.Servers) != 2 {
		t.Fatalf("exceptions: %+v", got)
	}
	debug, err := e.DebugInfo()
	if err != nil || strings.Contains(debug, "private.example") || strings.Contains(debug, "192.0.2.53") {
		t.Fatalf("exception details in debug info or error: %v", err)
	}
	file, err := e.CreateBackup(BackupParts{Parts: []string{BackupSettings}})
	if err != nil {
		t.Fatal(err)
	}
	var old map[string]any
	if err = json.Unmarshal([]byte(file.Text), &old); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"fakeIpExceptions", "fakeIpCustomDns", "fakeIpDnsServers"} {
		delete(old["settings"].(map[string]any), field)
	}
	earlier, _ := json.Marshal(old)
	if _, err = e.RestoreBackup(BackupRestore{Text: string(earlier)}); err != nil {
		t.Fatal(err)
	}
	previous, err := e.Settings()
	if err != nil || !previous.FakeIP || previous.FakeIPExceptions != "" || previous.FakeIPCustomDNS || previous.FakeIPDNSServers != "" || !dnsChanged(current, previous) {
		t.Fatalf("earlier settings: %+v, %v", previous, err)
	}
	if _, err = e.RestoreBackup(BackupRestore{Text: file.Text}); err != nil {
		t.Fatal(err)
	}
	if got, err := e.Settings(); err != nil || got != current {
		t.Fatalf("restored settings: %+v, %v", got, err)
	}
}

// Run the actual DNS router without the TUN. Every upstream, including the fallback of the preset, is on loopback.
func TestFakeIPExceptionResolvers(t *testing.T) {
	var unexpected, secondary, probes atomic.Int32
	listen := func(index int) uint16 {
		port := freePort(t)
		socket, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { socket.Close() })
		go func() {
			buf := make([]byte, 4096)
			for {
				n, peer, err := socket.ReadFrom(buf)
				if err != nil {
					return
				}
				var msg mDNS.Msg
				if msg.Unpack(buf[:n]) != nil || len(msg.Question) == 0 {
					continue
				}
				q := msg.Question[0]
				reply := new(mDNS.Msg).SetReply(&msg)
				switch index {
				case 0:
					if q.Name == "1.abc123.bash.ws." || q.Name == "0123456789abcdef0123456789abcdef01234567-1.ipleak.net." {
						probes.Add(1)
					} else {
						unexpected.Add(1)
					}
				case 1:
					switch q.Name {
					case "timeout.example.org.":
						continue
					case "empty.example.org.":
						reply.Rcode = mDNS.RcodeSuccess
					case "missing.example.org.":
						reply.Rcode = mDNS.RcodeNameError
					default:
						reply.Rcode = mDNS.RcodeServerFailure
					}
				case 2:
					secondary.Add(1)
					if q.Name == "fail.example.org." {
						reply.Rcode = mDNS.RcodeServerFailure
					} else if q.Qtype == mDNS.TypeA {
						reply.Answer = []mDNS.RR{&mDNS.A{
							Hdr: mDNS.RR_Header{Name: q.Name, Rrtype: mDNS.TypeA, Class: mDNS.ClassINET, Ttl: 60},
							A:   net.IPv4(192, 0, 2, 9),
						}}
					}
				}
				wire, _ := reply.Pack()
				socket.WriteTo(wire, peer)
			}
		}()
		return port
	}
	normal := fmt.Sprintf("127.0.0.1:%d", listen(0))
	exceptions, problem := config.ParseFakeIPExceptions("*.example.org", true, "192.0.2.1\n2001:db8::1")
	if problem != nil {
		t.Fatal(problem)
	}
	configs, err := config.Build(config.Input{
		Server: profile.Profile{Type: profile.TypeSOCKS, Server: "127.0.0.1", ServerPort: int(freePort(t)), SOCKS: &profile.SOCKS{}},
		Preset: config.Preset{Name: "Local", DefaultOutbound: config.OutboundDirect, DirectDNS: normal, DNS: normal,
			Rules: []config.Rule{{Action: config.ActionReject, Domain: []string{"blocked.example.org"}}}},
		Tun: true, DisableIPv6: true, MixedPort: 2090,
		DNS: config.DNS{FakeIP: true, Exceptions: exceptions, Routing: config.RoutingProxy, Timeout: time.Second,
			Answers: []config.Answer{{Name: "ready.example.org", Addresses: []netip.Addr{netip.MustParseAddr("192.0.2.7")}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	configs.SingBox.Inbounds = nil
	configs.SingBox.Route.AutoDetectInterface = false
	var count int
	for _, server := range configs.SingBox.DNS.Servers {
		if server.Tag == config.TagDNSRemote {
			server.Options.(*option.RemoteDNSServerOptions).Detour = option.OutboundReference{}
		}
		if !strings.HasPrefix(server.Tag, "dns-exception-") {
			continue
		}
		options := server.Options.(*option.RemoteDNSServerOptions)
		if options.Server != exceptions.Servers[count].String() || options.Detour.Tag != "" {
			t.Fatalf("wrong exception DNS: %+v", options)
		}
		count++
		options.Server, options.ServerPort = "127.0.0.1", listen(count)
	}
	if count != 2 {
		t.Fatalf("got %d exception servers", count)
	}
	data, err := configs.SingBoxJSON()
	if err != nil {
		t.Fatal(err)
	}
	box, cancel, err := boxmain.Create(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); box.Close() }()
	router := service.FromContext[adapter.DNSRouter](box.Context())
	for _, c := range []struct {
		name  string
		kind  uint16
		rcode int
		ip    string
	}{
		{"ready.example.org.", mDNS.TypeA, mDNS.RcodeSuccess, "192.0.2.7"},
		{"example.org.", mDNS.TypeA, mDNS.RcodeSuccess, "192.0.2.9"},
		{"example.org.", mDNS.TypeAAAA, mDNS.RcodeSuccess, ""},
		{"timeout.example.org.", mDNS.TypeA, mDNS.RcodeSuccess, "192.0.2.9"},
		{"_ldap._tcp.example.org.", mDNS.TypeSRV, mDNS.RcodeSuccess, ""},
		{"empty.example.org.", mDNS.TypeA, mDNS.RcodeSuccess, ""},
		{"missing.example.org.", mDNS.TypeA, mDNS.RcodeNameError, ""},
		{"fail.example.org.", mDNS.TypeA, mDNS.RcodeServerFailure, ""},
		{"blocked.example.org.", mDNS.TypeA, mDNS.RcodeSuccess, "fake"},
		{"notexample.org.", mDNS.TypeA, mDNS.RcodeSuccess, "fake"},
		{"1.abc123.bash.ws.", mDNS.TypeA, mDNS.RcodeSuccess, ""},
		{"0123456789abcdef0123456789abcdef01234567-1.ipleak.net.", mDNS.TypeA, mDNS.RcodeSuccess, ""},
		{"db._dns-sd._udp.1.1.19.172.in-addr.arpa.", mDNS.TypePTR, mDNS.RcodeSuccess, ""},
		{"100.0.168.192.in-addr.arpa.", mDNS.TypePTR, mDNS.RcodeSuccess, ""},
	} {
		ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
		reply, err := router.Exchange(ctx, new(mDNS.Msg).SetQuestion(c.name, c.kind), adapter.DNSQueryOptions{})
		stop()
		if err != nil || reply.Rcode != c.rcode {
			t.Fatalf("%s: %v, %v", c.name, reply, err)
		}
		if c.ip == "" && len(reply.Answer) != 0 {
			t.Errorf("%s: unexpected answer %v", c.name, reply.Answer)
		}
		if c.ip != "" {
			if len(reply.Answer) != 1 {
				t.Fatalf("%s: %v", c.name, reply)
			}
			ip := reply.Answer[0].(*mDNS.A).A
			if c.ip == "fake" {
				addr, _ := netip.AddrFromSlice(ip)
				if !netip.MustParsePrefix("198.18.0.0/15").Contains(addr.Unmap()) {
					t.Errorf("%s: expected FakeIP, got %s", c.name, ip)
				}
			} else if ip.String() != c.ip {
				t.Errorf("%s: %s, want %s", c.name, ip, c.ip)
			}
		}
	}
	if probes.Load() != 2 {
		t.Errorf("expected both checks to reach the resolver, got %d queries", probes.Load())
	}
	if unexpected.Load() != 0 || secondary.Load() != 4 {
		t.Errorf("queries to regular DNS: %d, to secondary: %d", unexpected.Load(), secondary.Load())
	}
}

// An own dns object comes into a real connection: the core starts with it and the page opens.
func TestConnectionWithOwnDNSObject(t *testing.T) {
	e, states := openConnectionTest(t)
	page := webPage(t)
	port := freePort(t)
	runServer(t, fmt.Sprintf(`{"log":{"level":"warn"},"inbounds":[{"type":"trojan","listen":"127.0.0.1","listen_port":%d,`+
		`"users":[{"password":"secret"}]}],"outbounds":[{"type":"direct","tag":"direct"}]}`, port))
	useServer(t, e, fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=none#local", port))
	settings, _ := e.Settings()
	settings.DNSObject = `{"servers":[{"type":"https","tag":"remote","server":"1.1.1.1","detour":"proxy"},{"type":"local","tag":"system"}],` +
		`"rules":[{"domain_suffix":["lan"],"server":"system"}],"final":"remote"}`
	settings.FakeIP, settings.DNSRouting = true, DNSRoutingDirect
	if _, err := e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	connectAndFetch(t, e, states, page)
}
