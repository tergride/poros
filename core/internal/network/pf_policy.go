//go:build (darwin && !ios) || poros_pf

package network

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

var validUtun = regexp.MustCompile("^utun[0-9]+$")

// A VPN endpoint exception applies to every process of the caller's UID.
const maxPFEndpoints = 32

const sessionGroupBase uint32 = 1 << 29

type PFEndpoint struct {
	Address  netip.AddrPort
	Protocol string
}

type PFEndpoints []PFEndpoint

func (e PFEndpoint) valid() bool {
	a := e.Address.Addr()
	return a.IsGlobalUnicast() && !a.Is4In6() && a.Zone() == "" && e.Address.Port() != 0 &&
		(e.Protocol == "tcp" || e.Protocol == "udp")
}

func (p *PFEndpoints) Add(address netip.Addr, port int, protocol string) error {
	if port < 1 || port > 65535 {
		return errors.New("PF requires a fixed VPN port")
	}
	e := PFEndpoint{netip.AddrPortFrom(address, uint16(port)), protocol}
	if !e.valid() {
		return errors.New("PF requires a fixed VPN address and TCP or UDP")
	}
	if slices.Contains(*p, e) {
		return nil
	}
	if len(*p) >= maxPFEndpoints {
		return fmt.Errorf("PF allows at most %d VPN transport destinations", maxPFEndpoints)
	}
	*p = append(*p, e)
	return nil
}

func (p PFEndpoints) valid() bool {
	if len(p) == 0 || len(p) > maxPFEndpoints {
		return false
	}
	for i, e := range p {
		if !e.valid() || slices.Contains(p[:i], e) {
			return false
		}
	}
	return true
}

func readPFEndpoints(r io.Reader) (PFEndpoints, error) {
	line, err := bufio.NewReader(io.LimitReader(r, 4096)).ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	var p PFEndpoints
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || !p.valid() {
		return nil, errors.New("invalid PF transport destinations")
	}
	return p, nil
}

// Exceptions never keep state. Removing an exception must also stop
// previously established connections without a second system-wide reset.
func macRules(uid uint32, tun string, endpoints PFEndpoints) (string, error) {
	return macSessionRules(uid, tun, endpoints, 0)
}

func macSessionRules(uid uint32, tun string, endpoints PFEndpoints, group uint32) (string, error) {
	if uid == 0 || (tun != "" && !validUtun.MatchString(tun)) || (len(endpoints) > 0 && !endpoints.valid()) {
		return "", errors.New("invalid PF policy")
	}
	if group != 0 && (tun == "" || group < sessionGroupBase || group >= 2*sessionGroupBase) {
		return "", errors.New("invalid session group")
	}
	var r strings.Builder
	r.WriteString("pass out quick on lo0 all no state\n")
	if tun != "" {
		fmt.Fprintf(&r, "pass out quick on %s all no state\n", tun)
	}
	if group != 0 {
		// PF checks the credentials of the socket creator. Only the
		// unprivileged socket supplier for this session has both IDs.
		fmt.Fprintf(&r, "pass out quick proto { tcp udp } from any to any user %d group %d no state\n", uid, group)
	}
	for _, endpoint := range endpoints {
		fmt.Fprintf(&r, "pass out quick proto %s from any to %s port %d user %d no state\n", endpoint.Protocol, endpoint.Address.Addr(), endpoint.Address.Port(), uid)
	}
	fmt.Fprintf(&r, "pass out quick inet proto tcp from any to { 1.1.1.1 8.8.8.8 } port 443 user %d no state\n", uid)
	r.WriteString("block drop out quick proto { tcp udp } from any to any port { 53 853 }\n")
	r.WriteString("pass out quick inet from any to { 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16 224.0.0.0/4 255.255.255.255 } no state\n")
	r.WriteString("pass out quick inet6 from any to { fe80::/10 fc00::/7 ff00::/8 } no state\n")
	r.WriteString("block drop out quick all\n")
	return r.String(), nil
}
