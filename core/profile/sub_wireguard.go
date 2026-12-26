package profile

import (
	"bytes"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
)

// A paste can contain more than one wg-quick file. Never carry the private
// key or local addresses across an interface boundary.
func parseWireGuardConfig(text []byte, d *Document) bool {
	if bytes.IndexByte(text, '[') < 0 {
		return false
	}
	var starts []int
	var hasPeer bool
	offset := 0
	for raw := range bytes.Lines(text) {
		if bytes.IndexByte(raw, '[') >= 0 {
			line := wireGuardLine(raw)
			switch {
			case strings.EqualFold(line, "[Interface]"):
				starts = append(starts, offset)
			case strings.EqualFold(line, "[Peer]") && len(starts) > 0:
				hasPeer = true
			}
		}
		offset += len(raw)
	}
	if !hasPeer {
		return false
	}
	d.Format = FormatWireGuard
	starts = append(starts, len(text))
	for i := 1; i < len(starts); i++ {
		parseWireGuardInterface(text[starts[i-1]:starts[i]], d, i)
	}
	return true
}

// amneziaKeys are AmneziaWG's: a server that needs them refuses plain WireGuard.
var amneziaKeys = []string{"jc", "jmin", "jmax", "s1", "s2", "s3", "s4", "h1", "h2", "h3", "h4", "i1", "i2", "i3", "i4", "i5"}

// Bound repeated settings and names across all peer lists in an untrusted document.
const maxPeerExpansion = 64 << 20

var errPeerExpansion = errors.New("the combined WireGuard peer settings are too large")

func wireGuardPeers(tunnel WireGuard, count int, read func(int, *WireGuard) (Profile, error)) serverSet {
	if count == 0 {
		return oneServer(Profile{}, errors.New("the WireGuard outbound has no peer"))
	}
	shared := len(tunnel.PrivateKey) + 8*len(tunnel.Reserved)
	for _, address := range tunnel.Address {
		shared += 16 + len(address)
	}
	return serverSet{count: count, shared: shared, read: func(i int) (Profile, error) {
		w := tunnel
		w.Address = slices.Clone(w.Address)
		w.Reserved = slices.Clone(w.Reserved)
		p, err := read(i, &w)
		p.Type, p.WireGuard = TypeWireGuard, &w
		return p, err
	}}
}

// Peers behind one address may have neither distinct tags nor distinct ports.
func nameWireGuardPeers(peers []Profile) {
	used := make(map[string]int, len(peers))
	for i, peer := range peers {
		for used[peers[i].Name] > 0 {
			used[peer.Name]++
			peers[i].Name = peer.Name + " · " + strconv.Itoa(used[peer.Name])
		}
		used[peers[i].Name] = 1
	}
}

func wireGuardEndpoint(endpoint string) (Profile, error) {
	host, portText, err := net.SplitHostPort(strings.TrimSpace(endpoint))
	if err != nil {
		return Profile{}, errors.New("the WireGuard peer's endpoint is not written as vpn.example.com:51820")
	}
	server, err := normalizeLinkHost(host)
	if err != nil {
		return Profile{}, errors.New("the WireGuard peer's endpoint is not a host name or IP address")
	}
	port, _ := strconv.Atoi(portText)
	return Profile{Server: server, ServerPort: port}, nil
}

// Each [Peer] uses only its own keys and endpoint. Routing, DNS and scripts belong to wg-quick.
func parseWireGuardInterface(text []byte, d *Document, index int) {
	var tunnel WireGuard
	var addresses []string
	var peers [][]byte
	var inInterface bool
	start, offset := -1, 0
	for raw := range bytes.Lines(text) {
		offset += len(raw)
		line := wireGuardLine(raw)
		if strings.HasPrefix(line, "[") {
			if start >= 0 {
				peers = append(peers, text[start:offset-len(raw)])
				start = -1
			}
			inInterface = strings.EqualFold(line, "[Interface]")
			if strings.EqualFold(line, "[Peer]") {
				start = offset
			}
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		if slices.Contains(amneziaKeys, key) {
			d.add(index, "", Profile{}, unsupported("the config is for AmneziaWG, which Poros does not run"))
			return
		}
		if !inInterface {
			continue
		}
		switch key {
		case "privatekey":
			tunnel.PrivateKey = value
		case "address":
			addresses = append(addresses, strings.Split(value, ",")...)
		case "mtu":
			tunnel.MTU, _ = strconv.Atoi(value)
		case "reserved":
			var err error
			tunnel.Reserved, err = wireGuardReserved(value)
			if err != nil {
				d.add(index, "", Profile{}, err)
				return
			}
		}
	}
	if start >= 0 {
		peers = append(peers, text[start:])
	}
	var err error
	if tunnel.Address, err = wireGuardAddresses(addresses); err != nil {
		d.add(index, "", Profile{}, err)
		return
	}
	d.addServers(index, "", wireGuardPeers(tunnel, len(peers), func(i int, w *WireGuard) (Profile, error) {
		return wireGuardQuickPeer(peers[i], w)
	}))
}

func wireGuardLine(raw []byte) string {
	line, _, _ := bytes.Cut(raw, []byte("#"))
	return string(trimDocument(line))
}

func wireGuardQuickPeer(text []byte, w *WireGuard) (Profile, error) {
	var endpoint string
	for raw := range bytes.Lines(text) {
		key, value, found := strings.Cut(wireGuardLine(raw), "=")
		if !found {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "publickey":
			w.PeerPublicKey = value
		case "presharedkey":
			w.PreSharedKey = value
		case "persistentkeepalive":
			w.PersistentKeepalive, _ = strconv.Atoi(value)
		case "endpoint":
			endpoint = value
		case "reserved":
			var err error
			if w.Reserved, err = wireGuardReserved(value); err != nil {
				return Profile{}, err
			}
		}
	}
	if endpoint == "" {
		return Profile{}, errors.New("the [Peer] has no Endpoint such as vpn.example.com:51820")
	}
	return wireGuardEndpoint(endpoint)
}
