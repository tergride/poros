package engine

import (
	"context"
	"net/netip"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/config"
	"PorosCore/internal/probe"
	"PorosCore/profile"
)

const (
	// speedBudget bounds a speed test of many servers, which measures them one by one.
	speedBudget  = 30 * time.Minute
	speedTimeout = 15 * time.Second
	ipBudget     = 3 * time.Minute
)

// errorText is the words of an error, "" for none.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// SpeedTestServers measures the speed of servers one by one in the background, as the settings say; a newer speed
// test replaces one that runs.
func (e *Engine) SpeedTestServers(query ServersQuery) (any, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	servers, err := e.testServersOf(query)
	if err != nil {
		return nil, err
	}
	settings, err := e.Settings()
	if err != nil {
		return nil, err
	}
	ctx, done := e.tests.start(testSpeed, speedBudget)
	if done == nil {
		return nil, context.Canceled
	}
	go func() {
		defer done()
		mode := settings.SpeedTestMode
		download := mode == SpeedTestFull || mode == SpeedTestDownload
		upload := mode == SpeedTestFull || mode == SpeedTestUpload
		servers, live := e.takeLive(servers)
		// measure tests the outbound tag of box and tells it as the server id.
		measure := func(probeCtx context.Context, box probe.Box, tag, id string) {
			results := probe.BatchSpeedTest(probeCtx, box, []string{tag}, download, upload, mode == SpeedTestSimple,
				settings.SpeedTestURL, speedTimeout, mode == SpeedTestCountry, 1)
			for _, result := range results {
				if live != nil && id == live.id && !e.stillLive(live) {
					return
				}
				if result.Error == nil && probeCtx.Err() != nil {
					continue
				}
				e.reportSpeed(ctx, live, []ServerSpeed{{
					ServerID: id, Download: result.DlSpeed, Upload: result.UlSpeed, Country: result.ServerCountry,
					Error: errorText(result.Error),
				}}, false)
				e.addTraffic(id, result.UlBytes, result.DlBytes)
			}
		}
		if live != nil && e.stillLive(live) {
			measure(probe.LiveInstance(ctx), live.box, config.TagProxy, live.id)
		}
		if len(servers) == 0 || ctx.Err() != nil {
			e.reportSpeed(ctx, live, []ServerSpeed{}, true)
			return
		}
		in := e.testInput(ctx, servers, settings)
		t, err := openTestBox(in)
		defer t.close()
		var failed []ServerSpeed
		for _, tag := range t.failed {
			failed = append(failed, ServerSpeed{ServerID: tag, Error: "the server cannot be built"})
		}
		if err != nil {
			for _, tag := range t.tags {
				failed = append(failed, ServerSpeed{ServerID: tag, Error: err.Error()})
			}
		}
		if len(failed) > 0 {
			e.reportSpeed(ctx, live, failed, false)
		}
		if err != nil || t.box == nil {
			e.reportSpeed(ctx, live, []ServerSpeed{}, true)
			return
		}
		for _, tag := range t.tags {
			if ctx.Err() != nil {
				break
			}
			measure(ctx, t.box, tag, tag)
		}
		e.reportSpeed(ctx, live, []ServerSpeed{}, true)
	}()
	return nil, nil
}

// IPTestServers finds the address sites see each server's traffic come from, in the background.
func (e *Engine) IPTestServers(query ServersQuery) (any, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	servers, err := e.testServersOf(query)
	if err != nil {
		return nil, err
	}
	settings, err := e.Settings()
	if err != nil {
		return nil, err
	}
	ctx, done := e.tests.start(testIP, ipBudget)
	if done == nil {
		return nil, context.Canceled
	}
	go func() {
		defer done()
		_, _, concurrency := e.latencyTest(settings)
		results := []ServerIP{}
		servers, live := e.takeLive(servers)
		if live != nil && e.stillLive(live) {
			for _, result := range probe.BatchIPTest(probe.LiveInstance(ctx), live.box, []string{config.TagProxy}, 1, true, 0) {
				if !e.stillLive(live) {
					break
				}
				results = append(results, ServerIP{
					ServerID: live.id, IP: result.Result.IP, Country: result.Result.CountryCode, Error: errorText(result.Error),
				})
			}
		}
		if len(servers) == 0 || ctx.Err() != nil {
			e.finishIPTest(ctx, live, results)
			return
		}
		in := e.testInput(ctx, servers, settings)
		t, err := openTestBox(in)
		defer t.close()
		for _, tag := range t.failed {
			results = append(results, ServerIP{ServerID: tag, Error: "the server cannot be built"})
		}
		switch {
		case err != nil:
			for _, tag := range t.tags {
				results = append(results, ServerIP{ServerID: tag, Error: err.Error()})
			}
		case t.box != nil:
			for _, result := range probe.BatchIPTest(ctx, t.box, t.tags, concurrency, true, 0) {
				results = append(results, ServerIP{
					ServerID: result.Tag, IP: result.Result.IP, Country: result.Result.CountryCode, Error: errorText(result.Error),
				})
			}
		}
		e.finishIPTest(ctx, live, results)
	}()
	return nil, nil
}

// ResolveServers replaces the host names of servers by the addresses they resolve to now, looked up past any TUN.
// The servers keep their names for TLS and HTTP. A chain, Direct and a custom outbound have no host to resolve.
func (e *Engine) ResolveServers(query ServersQuery) (ServersResolved, error) {
	return e.resolveServers(context.Background(), query)
}

func (e *Engine) resolveServers(parent context.Context, query ServersQuery) (ServersResolved, error) {
	ctx, cancel := context.WithTimeout(parent, ipBudget)
	defer cancel()
	settings, err := e.Settings()
	if err != nil {
		return ServersResolved{}, err
	}
	var hosts []string
	requested := map[string]string{}
	if err = e.db.View(func(tx *bbolt.Tx) error {
		store, err := loadServers(tx)
		if err != nil {
			return err
		}
		for _, id := range queryIDs(store, query) {
			g, i := store.locate(id)
			if host := store.servers[store.groups[g].ID][i].Profile.Server; resolvable(host) {
				hosts = append(hosts, host)
				requested[id] = host
			}
		}
		return nil
	}); err != nil {
		return ServersResolved{}, err
	}
	addresses := resolveEach(ctx, e.systemResolver(), hosts, !settings.IPv6)
	var resolved ServersResolved
	err = e.changeServers(func(s *serverStore) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, id := range queryIDs(s, query) {
			g, i := s.locate(id)
			groupID := s.groups[g].ID
			r := &s.servers[groupID][i]
			if addr, ok := addresses[r.Profile.Server]; ok && requested[id] == r.Profile.Server {
				r.Profile = r.Profile.WithAddress(addr.String())
				s.changed[groupID] = true
				s.edited[id] = true
				resolved.Resolved++
			}
		}
		return nil
	})
	return resolved, err
}

// resolvable is a host name, as opposed to an address or nothing.
func resolvable(host string) bool {
	if host == "" {
		return false
	}
	_, err := netip.ParseAddr(host)
	return err != nil
}

// ClearResults forgets the delay, speed and IP tests of servers.
func (e *Engine) ClearResults(query ServersQuery) error {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	groups, err := e.queryGroups(query)
	if err != nil {
		return err
	}
	cleared := map[string]bool{}
	for _, ids := range groups {
		for _, id := range ids {
			cleared[id] = true
		}
	}
	e.forgetResults(cleared, false)
	for groupID := range groups {
		e.notify(EventServersChanged, ServersChanged{GroupID: groupID})
	}
	return nil
}

// queryGroups lists the servers a query names by their groups.
func (e *Engine) queryGroups(query ServersQuery) (map[string][]string, error) {
	groups := map[string][]string{}
	err := e.db.View(func(tx *bbolt.Tx) error {
		store, err := loadServers(tx)
		if err != nil {
			return err
		}
		for _, id := range queryIDs(store, query) {
			g, _ := store.locate(id)
			groups[store.groups[g].ID] = append(groups[store.groups[g].ID], id)
		}
		return nil
	})
	return groups, err
}

// CleanServers removes the servers of a group, or of all, that did not answer their last delay test, came twice,
// or protect the traffic poorly.
func (e *Engine) CleanServers(req CleanServers) (ServerIDs, error) {
	removed := ServerIDs{IDs: []string{}}
	err := e.changeServers(func(s *serverStore) error {
		for _, group := range s.groups {
			if req.GroupID != "" && group.ID != req.GroupID {
				continue
			}
			seen := map[string]bool{}
			kept := s.servers[group.ID][:0:0]
			for _, r := range s.servers[group.ID] {
				drop := (req.Unavailable && e.latencyOf(r.ID) < 0) || (req.Insecure && r.Profile.Security() != profile.SecurityOK)
				if req.Duplicates && !drop {
					key := sameServerKey(r.Profile)
					drop = seen[key]
					seen[key] = true
				}
				if drop {
					s.edited[r.ID] = true
					removed.IDs = append(removed.IDs, r.ID)
					continue
				}
				kept = append(kept, r)
			}
			if len(kept) != len(s.servers[group.ID]) {
				s.servers[group.ID] = kept
				s.changed[group.ID] = true
			}
		}
		return nil
	})
	return removed, err
}
