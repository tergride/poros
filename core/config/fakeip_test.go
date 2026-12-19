package config

import (
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/log"
	R "github.com/sagernet/sing-box/route/rule"
)

func TestParseFakeIPExceptions(t *testing.T) {
	list, err := ParseFakeIPExceptions(" Demo.Example.\r\n\n*.Пример.РФ\n*.demo.example", true, "192.0.2.1\n2001:db8::1")
	if err != nil || !slices.Equal(list.Domains, []string{"demo.example"}) ||
		!slices.Equal(list.Suffixes, []string{"xn--e1afmkfd.xn--p1ai", "demo.example"}) ||
		!slices.Equal(list.Servers, []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")}) {
		t.Fatalf("parsed %+v, %v", list, err)
	}
	for _, invalid := range []string{"*", "*.", "*example.com", "*.*.example.com", "x.*.example", ".example", "a..b", "-x.example",
		"example.com:443", "https://example.com", "127.0.0.1", "*.192.0.2.1", "EXAMPLE.COM.", strings.Repeat("x", 64) + ".example"} {
		if _, err := ParseFakeIPExceptions("example.com\n"+invalid, false, ""); err == nil || err.Line != 2 || err.Server {
			t.Errorf("accepted %q or missed line 2: %v", invalid, err)
		}
	}
	for _, invalid := range []string{" ", "resolver.example", "1.2.3.4:53", "fe80::1%12", "192.0.2.1\n::ffff:192.0.2.1"} {
		if _, err := ParseFakeIPExceptions("a.example", true, invalid); err == nil || !err.Server {
			t.Errorf("accepted DNS addresses %q", invalid)
		}
	}
}

func TestFakeIPExceptionsRespectPreset(t *testing.T) {
	list, _ := ParseFakeIPExceptions("*.example.org\nonly.example.net", false, "")
	direct := Rule{Action: ActionRoute, Outbound: OutboundDirect, Domain: []string{"a.example.org"}}
	proxy := Rule{Action: ActionRoute, Outbound: OutboundProxy, DomainSuffix: []string{"example.org"}}
	program := Rule{Action: ActionRoute, Outbound: OutboundProxy, ProcessName: []string{"browser.exe"}}
	block := Rule{Action: ActionReject, Port: []uint16{443}}
	for _, c := range []struct {
		name  string
		rules []Rule
		want  bool
	}{
		{"example.org", nil, true},
		{"a.b.EXAMPLE.ORG", nil, true},
		{"notexample.org", nil, false},
		{"a.only.example.net", nil, false},
		{"only.example.net", nil, true},
		{"a.example.org", []Rule{direct, proxy}, true},
		{"a.example.org", []Rule{proxy, direct}, false},
		{"b.example.org", []Rule{direct, proxy}, false},
		{"only.example.net", []Rule{proxy}, true},
		{"a.example.org", []Rule{direct, program}, true},
		{"b.example.org", []Rule{direct, program}, false},
		{"a.example.org", []Rule{program, direct}, false},
		{"only.example.net", []Rule{block}, false},
		{"a.example.org", []Rule{{Action: ActionRoute, Outbound: OutboundDirect, Domain: direct.Domain, Port: block.Port}, block}, false},
		{"only.example.net", []Rule{{Action: ActionReject, Domain: direct.Domain, Port: block.Port}}, true},
		{"a.example.org", []Rule{{Action: ActionReject, DomainKeyword: []string{"example"}, Port: block.Port}}, false},
		{"a.example.org", []Rule{{Action: ActionReject, DomainRegex: []string{"^a[.]"}, Invert: true}}, true},
		{"b.example.org", []Rule{{Action: ActionReject, DomainRegex: []string{"^a[.]"}, Invert: true}}, false},
		{"only.example.net", []Rule{{Action: ActionReject, Domain: direct.Domain, Invert: true, Port: block.Port}}, false},
	} {
		condition, ok := list.exceptionMatch(Preset{DefaultOutbound: OutboundDirect, Rules: c.rules})
		if ok {
			rule, err := R.NewDNSRule(include.Context(t.Context()), log.NewNOPFactory().Logger(), condition, false, false)
			if err != nil {
				t.Fatal(err)
			}
			ok = rule.Match(&adapter.InboundContext{Domain: c.name})
		}
		if ok != c.want {
			t.Errorf("exception for %s with %+v: %t, want %t", c.name, c.rules, ok, c.want)
		}
	}
	if _, ok := list.exceptionMatch(Preset{DefaultOutbound: OutboundBlock}); ok {
		t.Error("exceptions bypassed a default block")
	}
}

func TestInactiveFakeIPExceptions(t *testing.T) {
	list, _ := ParseFakeIPExceptions("*.example.org", true, "192.0.2.10")
	empty, _ := ParseFakeIPExceptions("", true, "192.0.2.10")
	for _, in := range []Input{
		{DNS: DNS{FakeIP: true, Exceptions: list}},
		{Tun: true, DNS: DNS{Exceptions: list}},
		{Tun: true, DNS: DNS{FakeIP: true, Exceptions: empty}},
		{Tun: true, DNS: DNS{FakeIP: true, Exceptions: list, Object: `{"servers":[{"type":"local","tag":"local"}]}`}},
	} {
		got, err := buildDNS(in, allPreset, nil)
		in.DNS.Exceptions = FakeIPExceptions{}
		want, _ := buildDNS(in, allPreset, nil)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("inactive exceptions changed DNS: %+v, %v", got, err)
		}
	}
}
