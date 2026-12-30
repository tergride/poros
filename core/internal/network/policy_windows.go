//go:build windows && amd64 && poros_tun_service

package network

import (
	"encoding/binary"
	"net/netip"
)

// Strict routing only blocks port 53. Other transports must never add a
// firewall exception. Each tuple names a single host and IP protocol.
type Resolver struct {
	Address  netip.Addr
	Protocol uint8
}

const (
	ResolverTCP   = 6
	ResolverUDP   = 17
	maxResolvers  = 16
	prefixSize    = 17
	networkHeader = 4 + 2*prefixSize
	maxRequest    = networkHeader + (256+maxResolvers)*prefixSize
)

type TunnelRequest struct {
	Request
	Strict    bool
	Resolvers []Resolver
}

func (r TunnelRequest) Validate() error {
	if err := r.validate(); err != nil {
		return err
	}
	if len(r.Resolvers) > maxResolvers || (!r.Strict && len(r.Resolvers) > 0) {
		return ErrInvalidRequest
	}
	seen := make(map[Resolver]bool, len(r.Resolvers))
	for _, d := range r.Resolvers {
		a := d.Address
		if !a.IsGlobalUnicast() || a.Is4In6() || a.Zone() != "" || r.V4.Contains(a) || r.V6.Contains(a) ||
			(d.Protocol != ResolverUDP && d.Protocol != ResolverTCP) || seen[d] {
			return ErrInvalidRequest
		}
		seen[d] = true
	}
	return nil
}

func appendEntry(dst []byte, a netip.Addr, n byte) []byte {
	addr := a.As16()
	return append(append(dst, addr[:]...), n)
}

func (r TunnelRequest) encode() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	b := binary.LittleEndian.AppendUint16(nil, uint16(r.MTU))
	var flags byte
	if r.Strict {
		flags |= 1
	}
	if r.Guarded {
		flags |= 2
	}
	b = append(b, flags, byte(len(r.Resolvers)))
	b = appendEntry(b, r.V4.Addr(), byte(r.V4.Bits()))
	b = appendEntry(b, r.V6.Addr(), byte(r.V6.Bits()))
	for _, p := range r.Bypass {
		b = appendEntry(b, p.Addr(), byte(p.Bits()))
	}
	for _, d := range r.Resolvers {
		b = appendEntry(b, d.Address, d.Protocol)
	}
	return b, nil
}

func decodeRequest(b []byte) (TunnelRequest, error) {
	var r TunnelRequest
	if len(b) < networkHeader || len(b) > maxRequest || (len(b)-networkHeader)%prefixSize != 0 || b[2]&^3 != 0 {
		return r, ErrInvalidRequest
	}
	count := int(b[3])
	bypass := (len(b)-networkHeader)/prefixSize - count
	if count > maxResolvers || bypass < 0 || bypass > 256 {
		return r, ErrInvalidRequest
	}
	r.MTU = uint32(binary.LittleEndian.Uint16(b))
	r.Strict = b[2]&1 != 0
	r.Guarded = b[2]&2 != 0
	b = b[4:]
	take := func() (netip.Addr, byte) {
		addr := netip.AddrFrom16([16]byte(b[:16])).Unmap()
		n := b[16]
		b = b[prefixSize:]
		return addr, n
	}
	prefix := func() netip.Prefix { a, n := take(); return netip.PrefixFrom(a, int(n)) }
	r.V4 = prefix()
	r.V6 = prefix()
	for range bypass {
		r.Bypass = append(r.Bypass, prefix())
	}
	for range count {
		a, n := take()
		r.Resolvers = append(r.Resolvers, Resolver{a, n})
	}
	if err := r.Validate(); err != nil {
		return TunnelRequest{}, ErrInvalidRequest
	}
	return r, nil
}
