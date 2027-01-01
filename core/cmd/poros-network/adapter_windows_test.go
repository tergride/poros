//go:build windows && amd64 && poros_tun_service

package main

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"PorosCore/internal/network"
	"PorosCore/internal/wintunring"

	tun "github.com/sagernet/sing-tun"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

func validTunnel() network.TunnelRequest {
	return network.TunnelRequest{
		Request: network.Request{MTU: 1500, V4: netip.MustParsePrefix("172.19.1.1/24"), V6: netip.MustParsePrefix("fdfe:dcba:9877::1/96")},
		Strict:  true,
	}
}

func TestDriverProbeFailure(t *testing.T) {
	if err := checkDriver(0, windows.ERROR_FILE_NOT_FOUND, false); err != nil {
		t.Fatal(err)
	}
	for _, probe := range []struct {
		cause   error
		created bool
	}{
		{windows.ERROR_ACCESS_DENIED, false},
		{windows.ERROR_FILE_NOT_FOUND, true},
	} {
		err := checkDriver(0, probe.cause, probe.created)
		if !errors.Is(err, probe.cause) || errors.Is(err, network.ErrUnsupported) {
			t.Fatalf("driver query lost its native failure: %v", err)
		}
	}
	if err := checkDriver(wintunring.DriverVersion+1, nil, true); !errors.Is(err, network.ErrUnsupported) {
		t.Fatalf("unknown driver: %v", err)
	}
}

func TestAdapterRetryBeforeGrant(t *testing.T) {
	for _, tt := range []struct {
		name                string
		first, check, again error
		cancel              bool
		want                error
		calls, checks       int
	}{
		{"transient", windows.ERROR_FILE_NOT_FOUND, nil, nil, false, nil, 2, 1},
		{"persistent", windows.ERROR_FILE_NOT_FOUND, nil, windows.ERROR_FILE_NOT_FOUND, false, windows.ERROR_FILE_NOT_FOUND, 2, 1},
		{"busy", windows.ERROR_FILE_NOT_FOUND, network.ErrBusy, nil, false, network.ErrBusy, 1, 1},
		{"canceled", windows.ERROR_FILE_NOT_FOUND, nil, nil, true, context.Canceled, 1, 0},
		{"access", windows.ERROR_ACCESS_DENIED, nil, nil, false, windows.ERROR_ACCESS_DENIED, 1, 0},
		{"present", tun.ErrSharedAdapterPresent, nil, nil, false, tun.ErrSharedAdapterPresent, 1, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls, checks := 0, 0
			a, err := createAdapter(ctx, func() (*tun.SharedAdapter, error) {
				calls++
				if calls == 1 {
					if tt.cancel {
						cancel()
					}
					return nil, tt.first
				}
				if tt.again != nil {
					return nil, tt.again
				}
				return &tun.SharedAdapter{}, nil
			}, func() error {
				checks++
				return tt.check
			})
			if !errors.Is(err, tt.want) || (a != nil) != (tt.want == nil) || calls != tt.calls || checks != tt.checks {
				t.Fatalf("adapter=%v err=%v calls=%d checks=%d", a != nil, err, calls, checks)
			}
		})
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
