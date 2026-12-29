package engine

import (
	"context"
	"net"
	"net/netip"
)

// ResolveServers replaces the host names of servers by the addresses they resolve to now, looked up past any TUN.
// The servers keep their names for TLS and HTTP. A chain, Direct and a custom outbound have no host to resolve.
func (e *Engine) ResolveServers(query ServersQuery) (ServersResolved, error) {
	return e.resolveServers(context.Background(), query)
}

func (e *Engine) resolveServers(parent context.Context, query ServersQuery) (ServersResolved, error) {
	ctx, cancel := context.WithTimeout(parent, ipBudget)
	defer cancel()
	return e.replaceServerNames(ctx, query, e.systemResolver())
}

func (e *Engine) replaceServerNames(ctx context.Context, query ServersQuery, resolver *net.Resolver) (ServersResolved, error) {
	generation := e.profileGeneration.Load()
	var ipv4Only bool
	var hosts []string
	requested := map[string]string{}
	err := e.db.View(func(tx *profileTx) error {
		settings, err := readSettings(tx)
		if err != nil {
			return err
		}
		ipv4Only = !settings.IPv6
		store, err := loadServers(tx)
		if err != nil {
			return err
		}
		for _, target := range store.targets(query) {
			if host := target.record.Profile.Server; resolvable(host) {
				hosts = append(hosts, host)
				requested[target.record.ID] = host
			}
		}
		return nil
	})
	if err != nil {
		return ServersResolved{}, err
	}
	addresses := resolveEach(ctx, resolver, hosts, ipv4Only)
	if len(addresses) == 0 {
		return ServersResolved{}, ctx.Err()
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	// A restored catalog can contain the very same IDs and host names.
	if generation != e.profileGeneration.Load() {
		return ServersResolved{}, ctx.Err()
	}
	var resolved ServersResolved
	err = e.changeServersLocked(func(s *serverStore) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, target := range s.targets(query) {
			r := target.record
			if addr, ok := addresses[r.Profile.Server]; ok && requested[r.ID] == r.Profile.Server {
				r.Profile = r.Profile.WithAddress(addr.String())
				s.changed[target.group.ID] = true
				s.edited[r.ID] = true
				resolved.Resolved++
			}
		}
		return nil
	})
	if err != nil {
		return ServersResolved{}, err
	}
	return resolved, nil
}

// resolvable is a host name, as opposed to an address or nothing.
func resolvable(host string) bool {
	if host == "" {
		return false
	}
	_, err := netip.ParseAddr(host)
	return err != nil
}
