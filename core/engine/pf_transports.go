//go:build (darwin && !ios) || poros_pf

package engine

import (
	"cmp"
	"errors"

	"PorosCore/config"
	"PorosCore/internal/network"
	"PorosCore/profile"
)

// Called after config.Build has validated the profiles. Only the entry of a
// chain and the enabled endpoints dial directly. WARP goes through the proxy.
func pfEndpoints(in config.Input) (network.PFEndpoints, error) {
	var peers network.PFEndpoints
	add := func(host string, port int, protocol string) error {
		return peers.Add(config.TransportAddress(host, in.Resolved), port, protocol)
	}
	for _, p := range append([]profile.Profile{config.Entry(in.Server, in.Links)}, in.Endpoints...) {
		tcp, udp := true, false
		switch p.Type {
		case profile.TypeOpenVPN, profile.TypeOpenVPNBY:
			primary := cmp.Or(p.OpenVPN.Network, "udp")
			if err := add(p.Server, p.ServerPort, vpnProtocol(primary)); err != nil {
				return nil, err
			}
			for _, remote := range p.OpenVPN.Remotes {
				if err := add(remote.Server, remote.Port, vpnProtocol(cmp.Or(remote.Network, primary))); err != nil {
					return nil, err
				}
			}
			continue
		case profile.TypeWireGuard, profile.TypeHysteria, profile.TypeHysteria2, profile.TypeTUIC:
			tcp, udp = false, true
		case profile.TypeOpenConnect:
			udp = !p.OpenConnect.NoUDP
		case profile.TypeMASQUE:
			tcp, udp = p.MASQUE.Version != 3, p.MASQUE.Version == 0 || p.MASQUE.Version == 3
		case profile.TypeNaive:
			udp = p.Naive.QUIC
			tcp = !udp
		case profile.TypeVLESS:
			v := p.VLESS
			udp = v.Transport.Type == profile.TransportQUIC ||
				(v.Transport.Type == profile.TransportXHTTP && v.TLS.Enabled && !v.TLS.Reality.Enabled && len(v.TLS.ALPN) == 1 && v.TLS.ALPN[0] == "h3")
			tcp = !udp
			if host, port, quic := config.XHTTPDownload(v.Transport); host != "" {
				protocol := "tcp"
				if quic {
					protocol = "udp"
				}
				if err := add(host, port, protocol); err != nil {
					return nil, err
				}
			}
		case profile.TypeVMess:
			udp = p.VMess.Transport.Type == profile.TransportQUIC
			tcp = !udp
		case profile.TypeTrojan:
			udp = p.Trojan.Transport.Type == profile.TransportQUIC
			tcp = !udp
		case profile.TypeShadowsocks:
			s := p.Shadowsocks
			mux := s.Multiplex.Mode == profile.SwitchOn || (s.Multiplex.Mode == "" && in.Tuning.Multiplex)
			udp = !s.UDPOverTCP && !mux && s.ShadowTLS.Version == 0
		case profile.TypeSOCKS:
			udp = p.SOCKS.Version == "" || p.SOCKS.Version == "5"
		case profile.TypeHTTP, profile.TypeSSH, profile.TypeAnyTLS, profile.TypeSnell:
		default:
			return nil, errors.New("PF requires a fixed VPN transport destination")
		}
		if tcp {
			if err := add(p.Server, p.ServerPort, "tcp"); err != nil {
				return nil, err
			}
		}
		if udp {
			if err := add(p.Server, p.ServerPort, "udp"); err != nil {
				return nil, err
			}
		}
	}
	return peers, nil
}

func vpnProtocol(protocol string) string {
	switch protocol {
	case "tcp4", "tcp6":
		return "tcp"
	case "udp4", "udp6":
		return "udp"
	}
	return protocol
}
