package engine

import (
	"encoding/json"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/sagernet/bbolt"

	"PorosCore/profile"
)

// serverRecord is a server as stored, in the list of its group.
type serverRecord struct {
	ID      string          `json:"id"`
	Profile profile.Profile `json:"profile"`
	// Lost names the secrets of the profile sealed on another computer, which this one cannot open.
	Lost []string `json:"lost,omitempty"`
}

func (r serverRecord) sameConnection(other serverRecord) bool {
	return slices.Equal(r.Lost, other.Lost) && sameServerKey(r.Profile) == sameServerKey(other.Profile)
}

func changedServerIDs(old, current []serverRecord) map[string]bool {
	byID := make(map[string]int, len(current))
	for i, r := range current {
		byID[r.ID] = i
	}
	changed := map[string]bool{}
	for _, r := range old {
		if i, ok := byID[r.ID]; !ok || !r.sameConnection(current[i]) {
			changed[r.ID] = true
		}
	}
	return changed
}

func (r serverRecord) view(groupID string) Server {
	p := r.Profile
	name := strings.TrimSpace(p.Name)
	switch {
	case name != "":
	case p.Server == "":
		// A chain, Direct and a custom outbound have no address to stand for a name.
		name = p.Type
	default:
		name = net.JoinHostPort(p.Server, strconv.Itoa(p.ServerPort))
	}
	return Server{
		ID:       r.ID,
		GroupID:  groupID,
		Name:     name,
		Protocol: p.Type,
		Host:     p.Server,
		Port:     p.ServerPort,
		Country:  flagCountry(name),
		Security: p.Security(),
		Need:     r.Lost,
	}
}

func (e *Engine) serverRecords(groupID string) (list []serverRecord, err error) {
	err = e.db.View(func(tx *bbolt.Tx) error {
		_, err = getJSON(tx, bucketServers, []byte(groupID), &list)
		return err
	})
	return list, err
}

// Servers lists the servers of one group, or of all in the order of the groups.
func (e *Engine) Servers(query ServersQuery) ([]Server, error) {
	servers := []Server{}
	err := e.db.View(func(tx *bbolt.Tx) error {
		list, err := groups(tx)
		if err != nil {
			return err
		}
		for _, group := range list {
			if len(query.IDs) == 0 && query.GroupID != "" && group.ID != query.GroupID {
				continue
			}
			var records []serverRecord
			if _, err = getJSON(tx, bucketServers, []byte(group.ID), &records); err != nil {
				return err
			}
			for _, r := range records {
				if len(query.IDs) > 0 && !slices.Contains(query.IDs, r.ID) {
					continue
				}
				servers = append(servers, e.serverView(r, group.ID))
			}
		}
		return nil
	})
	return servers, err
}

// maxChangeNames bounds the names an update reports; the counts cover the rest.
const maxChangeNames = 50

// reconcile gives the incoming servers the IDs of the stored ones they continue, so that a chosen server survives
// an update. A server identical to a stored one keeps its ID; then one with the same address and credentials does,
// counted as changed only when the remaining match is unique on both sides.
func (e *Engine) reconcile(gs GroupSettings, old []serverRecord, incoming []profile.Profile) ([]serverRecord, SubscriptionUpdate) {
	update := SubscriptionUpdate{AddedNames: []string{}, RemovedNames: []string{}}
	servers := make([]serverRecord, len(incoming))
	claimed := make([]bool, len(old))
	matched := make([]bool, len(incoming))

	byContent := map[string][]int{}
	for i, r := range old {
		key := contentKey(r.Profile)
		byContent[key] = append(byContent[key], i)
	}
	for i, p := range incoming {
		servers[i].Profile = p
		key := contentKey(p)
		if candidates := byContent[key]; len(candidates) > 0 {
			servers[i].ID, claimed[candidates[0]], matched[i] = old[candidates[0]].ID, true, true
			byContent[key] = candidates[1:]
		}
	}

	byIdentity := map[serverIdentity][]int{}
	for i, r := range old {
		if !claimed[i] {
			key := identityKey(r.Profile)
			byIdentity[key] = append(byIdentity[key], i)
		}
	}
	incomingCounts := map[serverIdentity]int{}
	for i, p := range incoming {
		if !matched[i] {
			incomingCounts[identityKey(p)]++
		}
	}
	for i, p := range incoming {
		if matched[i] {
			continue
		}
		key := identityKey(p)
		if candidates := byIdentity[key]; len(candidates) == 1 && incomingCounts[key] == 1 {
			servers[i].ID, claimed[candidates[0]] = old[candidates[0]].ID, true
			update.Changed++
			continue
		}
		servers[i].ID = newID()
		update.Added++
		if len(update.AddedNames) < maxChangeNames {
			update.AddedNames = append(update.AddedNames, servers[i].view("").Name)
		}
	}
	// The provider's current profiles have priority over retained ones.
	seen := map[string]bool{}
	if gs.KeepWorking && gs.RemoveDuplicates {
		for _, p := range incoming {
			seen[sameServerKey(p)] = true
		}
	}
	for i, r := range old {
		if claimed[i] {
			continue
		}
		if gs.KeepWorking && e.latencyOf(r.ID) > 0 && acceptsProfile(gs, r.Profile, seen) {
			servers = append(servers, r)
			continue
		}
		update.Removed++
		if len(update.RemovedNames) < maxChangeNames {
			update.RemovedNames = append(update.RemovedNames, r.view("").Name)
		}
	}
	return servers, update
}

func contentKey(p profile.Profile) string {
	data, _ := json.Marshal(p)
	return string(data)
}

type serverIdentity struct {
	kind, host string
	port       int
	account    [3]string
}

// identityKey keeps account fields separate even when a username or password contains a colon.
func identityKey(p profile.Profile) serverIdentity {
	var account [3]string
	switch {
	case p.VLESS != nil:
		account[0] = p.VLESS.UUID
	case p.VMess != nil:
		account[0] = p.VMess.UUID
	case p.Trojan != nil:
		account[0] = p.Trojan.Password
	case p.Shadowsocks != nil:
		account = [3]string{p.Shadowsocks.Method, p.Shadowsocks.Password}
	case p.Hysteria2 != nil:
		account[0] = p.Hysteria2.Password
	case p.TUIC != nil:
		account = [3]string{p.TUIC.UUID, p.TUIC.Password}
	case p.SOCKS != nil:
		account = [3]string{p.SOCKS.Username, p.SOCKS.Password}
	case p.HTTP != nil:
		account = [3]string{p.HTTP.Username, p.HTTP.Password}
	case p.AnyTLS != nil:
		account[0] = p.AnyTLS.Password
	case p.SSH != nil:
		account = [3]string{p.SSH.User, p.SSH.Password, p.SSH.PrivateKey}
	case p.WireGuard != nil:
		account = [3]string{p.WireGuard.PrivateKey, p.WireGuard.PeerPublicKey}
	case p.Hysteria != nil:
		account[0] = p.Hysteria.Auth
	case p.Naive != nil:
		account = [3]string{p.Naive.Username, p.Naive.Password}
	case p.Snell != nil:
		account = [3]string{p.Snell.PSK, p.Snell.UserKey}
	case p.OpenVPN != nil:
		account = [3]string{p.OpenVPN.Username, p.OpenVPN.Password, p.OpenVPN.Cert}
	case p.OpenConnect != nil:
		account = [3]string{p.OpenConnect.Username, p.OpenConnect.AuthGroup, p.OpenConnect.Cert}
	case p.MASQUE != nil:
		account = [3]string{p.MASQUE.Username, p.MASQUE.Password}
	default:
		p.Name = ""
		account[0] = contentKey(p)
	}
	return serverIdentity{p.Type, p.Server, p.ServerPort, account}
}

// flagCountry reads the first flag in a name, two regional indicator letters, as an ISO 3166 code.
func flagCountry(name string) string {
	const first, last = 0x1F1E6, 0x1F1FF
	runes := []rune(name)
	for i := 0; i+1 < len(runes); i++ {
		a, b := runes[i], runes[i+1]
		if a >= first && a <= last && b >= first && b <= last {
			return string([]rune{'A' + a - first, 'A' + b - first})
		}
	}
	return ""
}
