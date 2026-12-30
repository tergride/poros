//go:build windows && amd64 && poros_tun_service

package main

import (
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"PorosCore/internal/network"

	"golang.org/x/sys/windows/svc"
)

func validTunnel() network.TunnelRequest {
	return network.TunnelRequest{
		Request: network.Request{MTU: 1500, V4: netip.MustParsePrefix("172.19.1.1/24"), V6: netip.MustParsePrefix("fdfe:dcba:9877::1/96")},
		Strict:  true,
	}
}

func TestWaitForRemoval(t *testing.T) {
	for _, initial := range []struct {
		present bool
		err     error
	}{
		{true, nil},
		{false, errors.New("query failed")},
		{false, nil},
	} {
		calls := 0
		pending := waitForRemoval(func() (bool, error) {
			calls++
			if calls == 1 {
				return initial.present, initial.err
			}
			return false, nil
		}, time.Time{})
		if (pending != nil) != (initial.present || initial.err != nil) || calls != 1 {
			t.Fatal("wrong removal state at the deadline")
		}
		if pending != nil {
			if found, err := pending(); err != nil || found || calls != 2 {
				t.Fatal("cannot confirm late removal")
			}
		}
	}
}

func TestAdapterOptions(t *testing.T) {
	r := validTunnel()
	r.Bypass = []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7")}
	r.Resolvers = []network.Resolver{{Address: netip.MustParseAddr("192.168.0.1"), Protocol: network.ResolverUDP}}
	o, routes, err := options(r)
	if err != nil {
		t.Fatal(err)
	}
	if o.Name != network.InterfaceName || !o.AutoRoute || !o.StrictRoute || o.MTU != r.MTU {
		t.Fatal("missing route settings")
	}
	if !slices.Equal(o.DNSAddress, []netip.Addr{r.V4.Addr().Next(), r.V6.Addr().Next()}) {
		t.Fatal("DNS upstream configured as system resolver")
	}
	for _, p := range routes {
		for _, ex := range r.Bypass {
			if p.Overlaps(ex) {
				t.Fatalf("bypass not applied: %v", p)
			}
		}
	}
	r.Strict = false
	if _, _, err := options(r); !errors.Is(err, network.ErrInvalidRequest) {
		t.Fatal("resolver exception with loose routing")
	}
	r.Resolvers = nil
	if o, _, err := options(r); err != nil || o.StrictRoute {
		t.Fatal("loose route refused")
	}
	r.Guarded = true
	if err := new(protection).reserve(&lease{request: r}); !errors.Is(err, network.ErrUnsupported) {
		t.Fatal("unconfirmed protection")
	}
}

func TestBoundRouteExpansion(t *testing.T) {
	r := validTunnel()
	r.Bypass = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/1"), netip.MustParsePrefix("128.0.0.0/1")}
	if _, _, err := options(r); err == nil {
		t.Fatal("entire family bypassed")
	}
	r.Bypass = nil
	for i := range 32 {
		a := netip.AddrFrom16([16]byte{0: 0x20, 1: byte(i), 15: 1})
		r.Bypass = append(r.Bypass, netip.PrefixFrom(a, 128))
	}
	if _, _, err := options(r); err == nil {
		t.Fatal("unbounded route expansion")
	}
}

func TestRequiredNetworkState(t *testing.T) {
	r := validTunnel()
	o, routes, err := options(r)
	if err != nil {
		t.Fatal(err)
	}
	l := lease{request: r, routes: routes}
	addresses := []netip.Prefix{r.V4, r.V6}
	table := make(map[netip.Prefix]netip.Addr)
	for _, p := range routes {
		if p.Addr().Is4() {
			table[p] = r.V4.Addr().Next()
		} else {
			table[p] = r.V6.Addr().Next()
		}
	}
	if err := l.verify(addresses, o.DNSAddress, table); err != nil {
		t.Fatal(err)
	}
	if l.verify(addresses[:1], o.DNSAddress, table) == nil || l.verify(addresses, o.DNSAddress[1:], table) == nil {
		t.Fatal("partial configuration accepted")
	}
	table[routes[0]] = netip.MustParseAddr("192.0.2.1")
	if l.verify(addresses, o.DNSAddress, table) == nil {
		t.Fatal("foreign gateway accepted")
	}
	delete(table, routes[0])
	if l.verify(addresses, o.DNSAddress, table) == nil {
		t.Fatal("missing route accepted")
	}
}

func TestRejectServiceParameters(t *testing.T) {
	for _, args := range [][]string{nil, {"other"}, {"PorosNetwork", "path"}} {
		changes := make(chan svc.Status, 2)
		failed, code := new(service).Execute(args, nil, changes)
		if !failed || code != 1 || (<-changes).State != svc.StartPending {
			t.Fatal("accepted service arguments")
		}
	}
}
