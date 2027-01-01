//go:build windows && amd64 && poros_tun_service

package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"PorosCore/internal/guard"
	"PorosCore/internal/netmon"
	"PorosCore/internal/network"
	"PorosCore/internal/tunpkg"
	"PorosCore/internal/winipcfg"
	"PorosCore/internal/wintunring"

	tun "github.com/sagernet/sing-tun"
	"golang.org/x/sys/windows"
)

type lease struct {
	owner      *protection
	protection *guardLease
	ctx        context.Context
	peer       *tunpkg.Peer
	image      string
	request    network.TunnelRequest
	adapter    *tun.SharedAdapter
	rings      *wintunring.Owner
	routes     []netip.Prefix
}

func options(r network.TunnelRequest) (tun.Options, []netip.Prefix, error) {
	if err := r.Validate(); err != nil {
		return tun.Options{}, nil, network.ErrInvalidRequest
	}
	o := tun.Options{
		Name: network.InterfaceName, MTU: r.MTU,
		Inet4Address: []netip.Prefix{r.V4}, Inet6Address: []netip.Prefix{r.V6},
		AutoRoute: true, StrictRoute: r.Strict, InterfaceMonitor: netmon.Monitor(),
		DNSMode: tun.DNSModeHijack, DNSAddress: []netip.Addr{r.V4.Addr().Next(), r.V6.Addr().Next()},
	}
	for _, p := range r.Bypass {
		if p.Addr().Is4() {
			o.Inet4RouteExcludeAddress = append(o.Inet4RouteExcludeAddress, p)
		} else {
			o.Inet6RouteExcludeAddress = append(o.Inet6RouteExcludeAddress, p)
		}
	}
	routes, err := o.BuildAutoRouteRanges(false)
	// A few hundred isolated exclusions can expand to tens of thousands of routes.
	if err != nil || len(routes) > 1024 {
		return tun.Options{}, nil, network.ErrInvalidRequest
	}
	var v4, v6 bool
	for _, p := range routes {
		v4 = v4 || p.Addr().Is4()
		v6 = v6 || p.Addr().Is6()
	}
	if !v4 || !v6 {
		return tun.Options{}, nil, network.ErrInvalidRequest
	}
	return o, routes, nil
}

func vacant(r network.TunnelRequest) error {
	interfaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	for _, i := range interfaces {
		if strings.EqualFold(i.Name, network.InterfaceName) {
			return network.ErrBusy
		}
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && (p.Overlaps(r.V4) || p.Overlaps(r.V6)) {
			return network.ErrBusy
		}
	}
	return nil
}

// A failed Windows query is an adapter error with a native code. Only a
// successful query can establish that a loaded driver is incompatible.
func checkDriver(version uint32, queryErr error, created bool) error {
	err := wintunring.CheckDriver(version, queryErr, created)
	if err != nil && queryErr == nil {
		return errors.Join(network.ErrUnsupported, err)
	}
	return err
}

// Windows can briefly lose the device during a rapid replacement. Retry once
// before any rings or permissions are granted, keeping the original reservation.
func createAdapter(ctx context.Context, create func() (*tun.SharedAdapter, error), recheck func() error) (*tun.SharedAdapter, error) {
	a, err := create()
	if a != nil || !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return a, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(200 * time.Millisecond):
	}
	if err := recheck(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return create()
}

func (p *protection) prepare(ctx context.Context, pkg *tunpkg.Package, peer *tunpkg.Peer, r network.TunnelRequest) (network.Lease, wintunring.Grant, error) {
	var none wintunring.Grant
	o, routes, err := options(r)
	if err != nil {
		return nil, none, err
	}
	if o.InterfaceMonitor == nil || netmon.DefaultInterface() == nil {
		return nil, none, network.ErrUplink
	}
	if ctx.Err() != nil || !peer.Alive() {
		return nil, none, network.ErrService
	}
	if err := vacant(r); err != nil {
		return nil, none, err
	}
	l := &lease{ctx: ctx, peer: peer, image: pkg.Core(), request: r, routes: routes, owner: p}
	if err := p.reserve(l); err != nil {
		return nil, none, err
	}
	// Return the partially created lease too: the server owns cleanup before
	// sending any negative response and before allowing another client.
	a, err := createAdapter(ctx, func() (*tun.SharedAdapter, error) {
		return tun.CreateSharedAdapter(o, checkDriver)
	}, func() error {
		if !peer.Alive() {
			return network.ErrService
		}
		if err := p.check(l); err != nil {
			return err
		}
		if netmon.DefaultInterface() == nil {
			return network.ErrUplink
		}
		return vacant(r)
	})
	if errors.Is(err, tun.ErrSharedAdapterPresent) {
		return l, none, network.ErrBusy
	}
	if err != nil {
		return l, none, errors.Join(network.ErrAdapter, err)
	}
	l.adapter = a
	if err := p.allow(l); err != nil {
		return l, none, errors.Join(network.ErrService, err)
	}
	l.rings, err = wintunring.Register(a.ID, a.Driver)
	if err != nil {
		return l, none, errors.Join(network.ErrRings, err)
	}
	grant, err := l.rings.Grant(peer)
	if err != nil {
		return l, none, errors.Join(network.ErrGrant, err)
	}
	return l, grant, nil
}

func (l *lease) Activate() error {
	if l.ctx.Err() != nil || !l.peer.Alive() {
		return network.ErrService
	}
	var permit func(uintptr, windows.GUID) error
	if l.request.Strict {
		permit = func(engine uintptr, sub windows.GUID) error {
			for _, r := range l.request.Resolvers {
				if err := guard.PermitResolver(engine, sub, l.image, l.peer.User(), r.Address, r.Protocol); err != nil {
					return err
				}
			}
			return nil
		}
	}
	if err := l.adapter.Configure(permit); err != nil {
		return errors.Join(network.ErrConfigure, err)
	}
	if err := l.ready(); err != nil {
		return errors.Join(network.ErrVerify, err)
	}
	if err := l.owner.check(l); err != nil {
		return errors.Join(network.ErrVerify, err)
	}
	return nil
}

func (l *lease) Lost() <-chan struct{} {
	if l.protection != nil {
		return l.protection.Lost()
	}
	return l.ctx.Done()
}

func (l *lease) Release() (network.AdapterPresent, error) {
	defer l.owner.released(l)
	err := l.owner.clear(l)
	if l.adapter == nil {
		return nil, err
	}
	if l.rings != nil {
		err = errors.Join(err, l.rings.Close())
	}
	err = errors.Join(err, l.adapter.Close())
	return waitForRemoval(l.adapter.Present, time.Now().Add(4*time.Second)), err
}

// WintunCloseAdapter does not confirm removal. Keep checking the original
// GUID even if Windows changes the display name or finishes asynchronously.
func waitForRemoval(present network.AdapterPresent, until time.Time) network.AdapterPresent {
	for {
		if found, err := present(); err == nil && !found {
			return nil
		}
		if !time.Now().Before(until) {
			return present
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func (l *lease) ready() error {
	iface, err := net.InterfaceByName(network.InterfaceName)
	if err != nil {
		return err
	}
	id, err := winipcfg.LUIDFromIndex(uint32(iface.Index))
	if err != nil {
		return err
	}
	owned, err := winipcfg.LUIDFromGUID(&l.adapter.ID)
	if err != nil || id != owned || iface.Flags&net.FlagUp == 0 {
		return network.ErrService
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return err
	}
	var prefixes []netip.Prefix
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			prefixes = append(prefixes, p)
		}
	}
	dns, err := id.DNS()
	if err != nil {
		return err
	}
	for i, a := range dns {
		dns[i] = a.Unmap()
	}
	rows, err := winipcfg.GetIPForwardTable2(windows.AF_UNSPEC)
	if err != nil {
		return err
	}
	routes := make(map[netip.Prefix]netip.Addr)
	for _, row := range rows {
		if row.InterfaceLUID == id {
			routes[row.DestinationPrefix.Prefix()] = row.NextHop.Addr().Unmap()
		}
	}
	return l.verify(prefixes, dns, routes)
}

func (l *lease) verify(prefixes []netip.Prefix, dns []netip.Addr, routes map[netip.Prefix]netip.Addr) error {
	if len(dns) != 2 {
		return network.ErrService
	}
	for _, p := range []netip.Prefix{l.request.V4, l.request.V6} {
		if !slices.Contains(prefixes, p) || !slices.Contains(dns, p.Addr().Next()) {
			return network.ErrService
		}
	}
	for _, p := range l.routes {
		expected := l.request.V4
		if p.Addr().Is6() {
			expected = l.request.V6
		}
		if routes[p] != expected.Addr().Next() {
			return network.ErrService
		}
	}
	return nil
}
