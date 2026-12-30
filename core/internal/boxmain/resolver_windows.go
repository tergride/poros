//go:build windows && amd64 && poros_tun_service

package boxmain

import (
	"errors"
	"net/netip"
	"slices"

	"PorosCore/internal/netmon"
	"PorosCore/internal/network"
	"PorosCore/internal/winipcfg"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func uplinkDNS() ([]netip.Addr, error) {
	iface := netmon.DefaultInterface()
	if iface == nil || iface.Index <= 0 || iface.Name == network.InterfaceName {
		return nil, errors.New("missing external DNS interface")
	}
	id, err := winipcfg.LUIDFromIndex(uint32(iface.Index))
	if err != nil {
		return nil, err
	}
	return id.DNS()
}

func remoteServer(server option.DNSServerOptions) *option.RemoteDNSServerOptions {
	switch v := server.Options.(type) {
	case *option.RemoteDNSServerOptions:
		return v
	case *option.RemoteTLSDNSServerOptions:
		return &v.RemoteDNSServerOptions
	case *option.RemoteHTTPSDNSServerOptions:
		return &v.RemoteDNSServerOptions
	}
	return nil
}

// dns-system is generated as the bootstrap for a named direct transport.
// A numeric transport never uses it. Custom DNS objects keep all their tags.
func needsBootstrap(servers []option.DNSServerOptions) bool {
	for _, s := range servers {
		if v := remoteServer(s); v != nil && v.DomainResolver != nil && v.DomainResolver.Server == "dns-system" {
			return true
		}
	}
	return false
}

func prepareTunnelDNS(opts *option.DNSOptions, custom bool, r *network.TunnelRequest, uplink func() ([]netip.Addr, error)) error {
	if !r.Strict || opts == nil {
		return nil
	}
	if !custom && !needsBootstrap(opts.Servers) {
		opts.Servers = slices.DeleteFunc(opts.Servers, func(s option.DNSServerOptions) bool { return s.Tag == "dns-system" && s.Type == C.DNSTypeLocal })
	}
	var upstream netip.Addr
	for i := range opts.Servers {
		s := &opts.Servers[i]
		if s.Type == C.DNSTypeLocal {
			local, ok := s.Options.(*option.LocalDNSServerOptions)
			if !ok || local == nil || len(local.NeighborDomain) > 0 || local.Detour.Tag != "" {
				return network.ErrUnsupported
			}
			if !upstream.IsValid() {
				addresses, err := uplink()
				if err != nil {
					return err
				}
				for _, a := range addresses {
					a = a.Unmap()
					if a.IsGlobalUnicast() && a.Zone() == "" && !r.V4.Contains(a) && !r.V6.Contains(a) {
						upstream = a
						break
					}
				}
				if !upstream.IsValid() {
					return errors.New("no usable upstream DNS server")
				}
			}
			s.Type = C.DNSTypeUDP
			s.Options = &option.RemoteDNSServerOptions{
				RawLocalDNSServerOptions: local.RawLocalDNSServerOptions,
				DNSServerAddressOptions:  option.DNSServerAddressOptions{Server: upstream.String(), ServerPort: 53},
			}
		}
		remote := remoteServer(*s)
		if remote == nil || (remote.Detour.Tag != "" && remote.Detour.Tag != "direct") {
			continue
		}
		port := remote.ServerPort
		if port == 0 && (s.Type == C.DNSTypeUDP || s.Type == C.DNSTypeTCP) {
			port = 53
		}
		if port != 53 {
			continue
		}
		a, err := netip.ParseAddr(remote.Server)
		if err != nil {
			return network.ErrUnsupported
		}
		add := func(protocol uint8) {
			resolver := network.Resolver{Address: a, Protocol: protocol}
			if !slices.Contains(r.Resolvers, resolver) {
				r.Resolvers = append(r.Resolvers, resolver)
			}
		}
		switch s.Type {
		case C.DNSTypeUDP:
			// sing-box retries a truncated response on the same host over TCP.
			add(network.ResolverUDP)
			add(network.ResolverTCP)
		case C.DNSTypeTCP, C.DNSTypeTLS, C.DNSTypeHTTPS:
			add(network.ResolverTCP)
		case C.DNSTypeQUIC, C.DNSTypeHTTP3:
			add(network.ResolverUDP)
		default:
			return network.ErrUnsupported
		}
	}
	return r.Validate()
}
