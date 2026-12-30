//go:build (linux && !android) || (darwin && !ios) || (windows && amd64 && poros_tun_service)

package network

import (
	"errors"
	"net/netip"
)

// Only numeric network parameters cross the privilege boundary. In particular
// the caller cannot select a device, a system resolver, a command or a route gateway.
type Request struct {
	Guarded bool `json:"-"`
	MTU     uint32
	V4, V6  netip.Prefix
	Bypass  []netip.Prefix
}

func (r Request) validate() error {
	if r.MTU < 1280 || r.MTU > 9000 || len(r.Bypass) > 256 {
		return errors.New("invalid tunnel size or bypass count")
	}
	for i, p := range []netip.Prefix{r.V4, r.V6} {
		a := p.Addr()
		if !p.IsValid() || a.Is4() != (i == 0) || a.Is4In6() || !a.IsPrivate() ||
			p.Bits() < 1 || p.Bits() > a.BitLen()-2 || !p.Masked().Addr().IsPrivate() ||
			p.Masked().Addr() == a || !p.Contains(a.Next()) || !a.Next().IsPrivate() ||
			(a.Is4() && !p.Contains(a.Next().Next())) {
			return errors.New("TUN requires private IPv4 and IPv6 addresses with an available peer")
		}
	}
	for _, p := range r.Bypass {
		if !p.IsValid() || p.Bits() < 1 || p.Addr().Is4In6() || p != p.Masked() {
			return errors.New("invalid bypass prefix")
		}
	}
	return nil
}
