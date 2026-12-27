//go:build (darwin && !ios) || poros_pf

package network

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func testPFEndpoints() PFEndpoints {
	return PFEndpoints{
		{netip.MustParseAddrPort("192.0.2.2:42041"), "udp"},
		{netip.MustParseAddrPort("192.0.2.2:42042"), "tcp"},
		{netip.MustParseAddrPort("[2001:db8:1::2]:42046"), "udp"},
	}
}

func TestPFTransportPolicy(t *testing.T) {
	peers := testPFEndpoints()
	rules, err := macRules(501, "utun10", peers)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"pass out quick on utun10 all no state\n",
		"pass out quick proto udp from any to 192.0.2.2 port 42041 user 501 no state\n",
		"pass out quick proto tcp from any to 192.0.2.2 port 42042 user 501 no state\n",
		"pass out quick proto udp from any to 2001:db8:1::2 port 42046 user 501 no state\n",
		"block drop out quick proto { tcp udp } from any to any port { 53 853 }\n",
	} {
		if strings.Count(rules, want) != 1 {
			t.Errorf("missing or duplicate rule %q", want)
		}
	}
	if strings.Count(rules, " user 501 ") != len(peers)+1 || !strings.HasSuffix(rules, "block drop out quick all\n") {
		t.Fatal("unexpected PF exceptions or missing final block")
	}
	reset, err := macRules(501, "", nil)
	if err != nil || strings.Contains(reset, "utun") || strings.Contains(reset, "4204") ||
		strings.Count(reset, " user 501 ") != 1 || !strings.HasSuffix(reset, "block drop out quick all\n") {
		t.Fatal("the idle policy must revoke every session exception")
	}
}

func TestPFDirectSession(t *testing.T) {
	for _, endpoints := range []PFEndpoints{nil, testPFEndpoints()} {
		rules, err := macSessionRules(501, "utun10", endpoints, sessionGroupBase)
		if err != nil || !strings.Contains(rules, "to any user 501 group 536870912 no state\n") ||
			strings.Contains(rules, "to any user 501 no state") || !strings.HasSuffix(rules, "block drop out quick all\n") {
			t.Fatalf("direct traffic not isolated: %s (%v)", rules, err)
		}
	}
	if _, err := macSessionRules(501, "", nil, sessionGroupBase); err == nil {
		t.Fatal("idle guard accepted a direct exception")
	}
	if _, err := macSessionRules(501, "utun1", nil, 20); err == nil {
		t.Fatal("accepted a regular user group")
	}
}

func TestPFTransportBoundary(t *testing.T) {
	var peers PFEndpoints
	ip := netip.MustParseAddr("2001:db8:ffff:ffff:ffff:ffff:ffff:ffff")
	for i := range maxPFEndpoints {
		if err := peers.Add(ip, 65535-i, "udp"); err != nil {
			t.Fatal(err)
		}
	}
	if peers.Add(ip, 65535, "udp") != nil || len(peers) != maxPFEndpoints || peers.Add(ip, 65535, "tcp") == nil {
		t.Fatal("limit must count distinct address, port and protocol tuples")
	}
	var encoded bytes.Buffer
	if err := json.NewEncoder(&encoded).Encode(peers); err != nil {
		t.Fatal(err)
	}
	if decoded, err := readPFEndpoints(&encoded); err != nil || !slices.Equal(decoded, peers) {
		t.Fatal("valid PF endpoints failed to round trip", err)
	}
	for _, port := range []int{0, -1, 65536} {
		var bad PFEndpoints
		if bad.Add(ip, port, "tcp") == nil {
			t.Errorf("invalid port %d accepted", port)
		}
	}
	first := peers[0]
	for _, bad := range []PFEndpoints{
		{first, first}, append(peers, PFEndpoint{first.Address, "tcp"}),
		{{first.Address, "udp\npass all"}}, {{first.Address, ""}}, {{first.Address, "icmp"}},
		{{netip.MustParseAddrPort("0.0.0.0:80"), "tcp"}},
		{{netip.MustParseAddrPort("127.0.0.1:80"), "tcp"}},
		{{netip.MustParseAddrPort("[::ffff:192.0.2.1]:80"), "tcp"}},
		{{netip.MustParseAddrPort("[2001:db8::1%en0]:80"), "tcp"}},
		{{netip.MustParseAddrPort("192.0.2.1:0"), "udp"}},
	} {
		encoded.Reset()
		if err := json.NewEncoder(&encoded).Encode(bad); err != nil {
			t.Fatal(err)
		}
		if _, err := readPFEndpoints(&encoded); err == nil {
			t.Error("helper accepted unsafe endpoints")
		}
		if _, err := macRules(501, "utun1", bad); err == nil {
			t.Error("generated rules for unsafe endpoints")
		}
	}
	const valid = `[{"Address":"192.0.2.1:80","Protocol":"tcp"}]`
	for _, line := range []string{
		"[]\n", "null\n", valid, valid + " {}\n", strings.Repeat(" ", 4096) + valid + "\n",
		strings.Replace(valid, "{", "{\"Unknown\":1,", 1) + "\n",
	} {
		if _, err := readPFEndpoints(strings.NewReader(line)); err == nil {
			t.Error("accepted a malformed or unbounded PF request")
		}
	}
}
