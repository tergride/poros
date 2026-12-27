//go:build (linux && !android) || (darwin && !ios)

package network

import (
	"errors"
	"net/netip"
	"slices"
)

// XNU looks up 0.0.0.0 to find the default route for sockets bound to the
// physical interface. Even a more specific utun route starting at zero
// shadows that lookup. Match the native Darwin TUN's IPv4 partition.
func darwinRoutes(r Request) ([]netip.Prefix, error) {
	r.Bypass = append(slices.Clip(r.Bypass), netip.MustParsePrefix("0.0.0.0/8"))
	return routes(r)
}

// Split defaults leave the original default gateway visible to interface
// monitors. Never overwrite another client's routes to implement an exclusion.
func routes(r Request) ([]netip.Prefix, error) {
	except := append([]netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("224.0.0.0/3"), netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("ff00::/8"), netip.MustParsePrefix("::/96"), r.V4.Masked(), r.V6.Masked(),
	}, r.Bypass...)
	var result []netip.Prefix
	var walk func(netip.Prefix) error
	walk = func(p netip.Prefix) error {
		split := p.Bits() == 0
		for _, e := range except {
			if !p.Overlaps(e) {
				continue
			}
			if e.Bits() <= p.Bits() {
				return nil
			}
			split = true
		}
		if !split {
			if len(result) >= 1024 {
				return errors.New("too many tunnel routes")
			}
			result = append(result, p)
			return nil
		}
		bits := p.Bits()
		if err := walk(netip.PrefixFrom(p.Addr(), bits+1)); err != nil {
			return err
		}
		data := p.Addr().AsSlice()
		data[bits/8] |= 0x80 >> (bits % 8)
		high, _ := netip.AddrFromSlice(data)
		return walk(netip.PrefixFrom(high, bits+1))
	}
	for _, a := range []netip.Addr{netip.IPv4Unspecified(), netip.IPv6Unspecified()} {
		if err := walk(netip.PrefixFrom(a, 0)); err != nil {
			return nil, err
		}
	}
	if len(result) == 0 {
		return nil, errors.New("empty tunnel route set")
	}
	return result, nil
}
