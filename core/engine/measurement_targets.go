package engine

import (
	"context"
	"net"
	"net/netip"
	"sync"

	"github.com/sagernet/bbolt"

	"PorosCore/config"
	"PorosCore/internal/boxbox"
	"PorosCore/internal/boxmain"
	"PorosCore/internal/netmon"
	"PorosCore/internal/probe"
	"PorosCore/internal/xray"
	"PorosCore/profile"
)

// testServersOf picks the servers of a query with what they connect with, as resolveServer gives it.
func (e *Engine) testServersOf(query ServersQuery) ([]config.TestServer, error) {
	var servers []config.TestServer
	err := e.db.View(func(tx *bbolt.Tx) error {
		store, err := loadServers(tx)
		if err != nil {
			return err
		}
		entries, err := loadOTP(tx)
		if err != nil {
			return err
		}
		codes := &otpCodes{entries: entries, now: e.now(), test: true}
		for _, id := range queryIDs(store, query) {
			p, links, _, err := resolveServer(store, id)
			if err == nil {
				p, links, err = codes.fillServer(p, links)
			}
			if err != nil {
				// A server of a chain, or a proxy of the group, is gone, or a code of OTP: an empty profile fails
				// the test, as the start would fail.
				p, links = profile.Profile{}, nil
			}
			servers = append(servers, config.TestServer{Tag: id, Server: p, Links: links})
		}
		return nil
	})
	return servers, err
}

// queryIDs lists the servers a query names: IDs that exist, else a group's, else all, in the order of the groups.
func queryIDs(store *serverStore, query ServersQuery) []string {
	var ids []string
	if len(query.IDs) > 0 {
		seen := make(map[string]bool)
		for _, id := range query.IDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			if g, _ := store.locate(id); g >= 0 {
				ids = append(ids, id)
			}
		}
		return ids
	}
	for _, group := range store.groups {
		if query.GroupID != "" && group.ID != query.GroupID {
			continue
		}
		for _, r := range store.servers[group.ID] {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// testInput gives the servers of a test the bridges to Xray they need and the addresses of their names.
func (e *Engine) testInput(ctx context.Context, servers []config.TestServer, settings Settings) config.TestInput {
	in := config.TestInput{RealityOnXray: settings.RealityOnXray, Tuning: tuningOf(settings)}
	if iface := netmon.DefaultInterface(); iface != nil {
		in.Interface = iface.Name
	}
	var hosts []string
	for _, server := range servers {
		entry := config.Entry(server.Server, server.Links)
		if config.RunsOnXray(entry, settings.RealityOnXray) {
			bridge, err := newBridge()
			if err != nil {
				continue
			}
			server.Bridge = bridge
			hosts = append(hosts, config.XrayHosts(entry, settings.RealityOnXray)...)
		} else if entry.Server != "" {
			// sing-box gets the addresses too: its own lookup would go to the system's DNS, which a TUN of
			// another client may hold or answer with fake addresses. The links after the first are dialed
			// through it, which resolves their names.
			hosts = append(hosts, entry.Server)
		}
		in.Servers = append(in.Servers, server)
	}
	in.Resolved = resolveEach(ctx, e.systemResolver(), hosts, !settings.IPv6)
	return in
}

// resolveEach looks up what it can; a server whose name does not resolve fails its own test.
func resolveEach(ctx context.Context, resolver *net.Resolver, hosts []string, ipv4Only bool) map[string]netip.Addr {
	resolved := map[string]netip.Addr{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, defaultLatencyConcurrency)
	seen := map[string]bool{}
hostsLoop:
	for _, host := range hosts {
		if seen[host] {
			continue
		}
		seen[host] = true
		if ctx.Err() != nil {
			break
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break hostsLoop
		}
		wg.Go(func() {
			defer func() { <-slots }()
			lookupCtx, cancel := context.WithTimeout(ctx, defaultLatencyTimeout+dohTimeout)
			defer cancel()
			if addr, err := lookupPast(lookupCtx, resolver, host, ipv4Only); err == nil {
				mu.Lock()
				resolved[host] = addr
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return resolved
}

// testBox runs the servers of a test: sing-box and, for the servers on it, Xray. tags are the servers it runs,
// failed those that could not be built.
type testBox struct {
	xrayFailed bool
	box        *boxbox.Box
	tags       []string
	failed     []string
	close      func()
}

// openTestBox separates invalid profiles from errors starting a shared core.
func openTestBox(in config.TestInput) (*testBox, error) {
	t := &testBox{close: func() {}}
	configs, err := config.BuildTest(in)
	if err != nil {
		return t, err
	}
	for _, server := range in.Servers {
		if configs.Failed[server.Tag] != nil {
			t.failed = append(t.failed, server.Tag)
		} else {
			t.tags = append(t.tags, server.Tag)
		}
	}
	if len(t.tags) == 0 {
		return t, nil
	}
	probe.LimitWireGuardWorkers(&configs.SingBox)
	singBox, err := configs.SingBoxJSON()
	if err != nil {
		return t, err
	}
	var instance interface{ Close() error }
	if configs.Xray != nil {
		created, err := xray.CreateXrayInstance(string(configs.Xray))
		if err == nil {
			// A start that failed on one inbound leaves those before it listening.
			if err = created.Start(); err != nil {
				created.Close()
			}
		}
		if err != nil {
			t.xrayFailed = true
			return t, err
		}
		instance = created
	}
	box, cancelBox, err := boxmain.Create(singBox, nil)
	if err != nil {
		if instance != nil {
			instance.Close()
		}
		return t, err
	}
	t.box = box
	t.close = func() {
		cancelBox()
		box.Close()
		if instance != nil {
			instance.Close()
		}
	}
	return t, nil
}
