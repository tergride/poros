//go:build (linux && !android) || (darwin && !ios)

package network

import (
	"crypto/rand"
	"errors"
	"net/netip"
	"slices"
	"testing"
)

func validRequest() Request {
	return Request{MTU: 1500, V4: netip.MustParsePrefix("172.19.1.1/24"), V6: netip.MustParsePrefix("fdfe:dcba:9877::1/96")}
}

func TestSessionInput(t *testing.T) {
	if !tokenPattern.MatchString(rand.Text()) || tokenPattern.MatchString("../../tmp") {
		t.Fatal("unexpected session name")
	}
	if err := validRequest().validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Request){
		func(r *Request) { r.MTU = 1279 },
		func(r *Request) { r.V4 = netip.MustParsePrefix("192.0.2.1/30") },
		func(r *Request) { r.V4 = netip.MustParsePrefix("10.0.0.2/30") },
		func(r *Request) { r.V6 = netip.MustParsePrefix("::ffff:10.0.0.1/120") },
		func(r *Request) { r.Bypass = []netip.Prefix{netip.MustParsePrefix("::/0")} },
		func(r *Request) { r.Bypass = []netip.Prefix{netip.MustParsePrefix("10.0.0.1/8")} },
	} {
		r := validRequest()
		change(&r)
		if r.validate() == nil {
			t.Errorf("accepted invalid request %+v", r)
		}
	}
}

func TestRoutePartition(t *testing.T) {
	r := validRequest()
	r.Bypass = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fc00::/7")}
	paths, err := routes(r)
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{"10.1.0.1": false, "127.0.0.1": false, "fd01::2": false, "fe80::1": false, "172.19.1.1": false, "203.0.113.1": true, "2001:db8::1": true} {
		if slices.ContainsFunc(paths, func(p netip.Prefix) bool { return p.Contains(netip.MustParseAddr(ip)) }) != want {
			t.Errorf("incorrect path for %s", ip)
		}
	}
	for i, p := range paths {
		if p.Bits() == 0 || slices.ContainsFunc(paths[:i], p.Overlaps) {
			t.Errorf("overlapping or default route %v", p)
		}
	}
}

func TestDarwinTunnelKeepsBoundDefaultRoute(t *testing.T) {
	for _, privateBypass := range []bool{false, true} {
		r := validRequest()
		if privateBypass {
			r.Bypass = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fc00::/7")}
		}
		paths, err := darwinRoutes(r)
		if err != nil {
			t.Fatal(err)
		}
		for ip, want := range map[string]bool{
			"0.0.0.0": false, "::": false, "127.0.0.1": false, "172.19.1.1": false,
			"1.0.0.0": true, "8.8.8.8": true, "203.0.113.1": true, "2001:db8::1": true,
			"10.1.0.1": !privateBypass, "fd01::2": !privateBypass,
		} {
			address := netip.MustParseAddr(ip)
			if slices.ContainsFunc(paths, func(p netip.Prefix) bool { return p.Contains(address) }) != want {
				t.Errorf("private bypass %v: unexpected tunnel route for %s", privateBypass, ip)
			}
		}
	}
}

func TestUndoContinuesOnFailure(t *testing.T) {
	var u rollback
	var order []int
	failure := errors.New("failed")
	u.add(func() error { order = append(order, 1); return nil })
	u.add(func() error { order = append(order, 2); return failure })
	if !errors.Is(u.undo(), failure) || !slices.Equal(order, []int{2, 1}) {
		t.Fatal("partial rollback")
	}
}
