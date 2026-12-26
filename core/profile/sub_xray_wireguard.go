package profile

import (
	"encoding/json"
	"strings"
)

type xrayWireGuardJSON struct {
	SecretKey string            `json:"secretKey"`
	Address   xrayStringList    `json:"address"`
	Peers     []json.RawMessage `json:"peers"`
	MTU       xrayInt           `json:"mtu"`
	Reserved  []int             `json:"reserved"`
}

func xrayWireGuard(settings json.RawMessage) serverSet {
	var s xrayWireGuardJSON
	if xrayPresent(settings) {
		if err := json.Unmarshal(settings, &s); err != nil {
			return oneServer(Profile{}, xrayReadError("settings", err))
		}
	}
	addresses, err := wireGuardAddresses(s.Address)
	if err != nil {
		return oneServer(Profile{}, err)
	}
	tunnel := WireGuard{
		PrivateKey: strings.TrimSpace(s.SecretKey), Address: addresses, MTU: int(s.MTU), Reserved: s.Reserved,
	}
	return wireGuardPeers(tunnel, len(s.Peers), func(i int, w *WireGuard) (Profile, error) {
		var peer struct {
			PublicKey    string  `json:"publicKey"`
			PreSharedKey string  `json:"preSharedKey"`
			Endpoint     string  `json:"endpoint"`
			KeepAlive    xrayInt `json:"keepAlive"`
		}
		if err := json.Unmarshal(s.Peers[i], &peer); err != nil {
			return Profile{}, xrayReadError("settings.peers", err)
		}
		w.PeerPublicKey = strings.TrimSpace(peer.PublicKey)
		w.PreSharedKey = strings.TrimSpace(peer.PreSharedKey)
		w.PersistentKeepalive = int(peer.KeepAlive)
		return wireGuardEndpoint(peer.Endpoint)
	})
}
