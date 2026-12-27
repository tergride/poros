package engine

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/config"
	"PorosCore/internal/boxbox"
	"PorosCore/internal/boxmain"
	"PorosCore/internal/netmon"
	"PorosCore/internal/probe"
	"PorosCore/internal/xray"
	"PorosCore/profile"
)

const (
	// latencyURL answers quickly from everywhere; a server's delay is how long a request through it takes.
	latencyURL                = "http://cp.cloudflare.com/"
	defaultLatencyTimeout     = 3 * time.Second
	defaultLatencyConcurrency = 10
	// latencyBudget bounds a whole test of many servers.
	latencyBudget = 3 * time.Minute
	// pingFirst lets a new connection settle before its delay is measured, and pingInterval spaces the measures.
	pingFirst    = 2 * time.Second
	pingInterval = 30 * time.Second
)

type latencyTest struct {
	network atomic.Uint64
	mu      sync.Mutex
	results map[string]int
	// A running connection still uses the previous profile until it is restarted. Guarded by conn.mu.
	changedSerial uint64
	// A manual reset also discards a periodic measurement already in flight.
	pingEpoch uint64
}

// Kinds of tests: a newer test of a kind replaces one that runs.
const (
	testLatency = iota
	testSpeed
	testIP
	testKinds
)

// testRuns holds the tests that run, one of each kind.
type testRuns struct {
	mu      sync.Mutex
	current [testKinds]context.Context
	cancel  [testKinds]context.CancelFunc
	// A nil map during a run discards the entire snapshot after restoring profiles.
	ignored [testKinds]map[string]bool
	running *sync.WaitGroup
	stopMu  sync.Mutex
	closed  bool
}

// start cancels the test of the kind that runs and gives the context of the new one, which done ends.
func (t *testRuns) start(kind int, budget time.Duration) (context.Context, func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, nil
	}
	if t.cancel[kind] != nil {
		t.cancel[kind]()
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	t.current[kind] = ctx
	t.cancel[kind] = cancel
	t.ignored[kind] = map[string]bool{}
	if t.running == nil {
		t.running = &sync.WaitGroup{}
	}
	running := t.running
	running.Add(1)
	return ctx, func() {
		cancel()
		t.mu.Lock()
		if t.current[kind] == ctx {
			t.current[kind], t.cancel[kind], t.ignored[kind] = nil, nil, nil
		}
		t.mu.Unlock()
		running.Done()
	}
}

// stopAll cancels every test and waits for them to end.
func (t *testRuns) stopAll() {
	t.stopMu.Lock()
	defer t.stopMu.Unlock()
	t.mu.Lock()
	for _, cancel := range t.cancel {
		if cancel != nil {
			cancel()
		}
	}
	clear(t.current[:])
	clear(t.cancel[:])
	clear(t.ignored[:])
	// A new request may start while canceled workers wind down. It belongs to
	// the next batch, and must not extend or race this Wait.
	running := t.running
	t.running = nil
	t.mu.Unlock()
	if running != nil {
		running.Wait()
	}
}

func (t *testRuns) publish(kind int, ctx context.Context, report func(ignored map[string]bool)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.current[kind] == ctx {
		report(t.ignored[kind])
	}
}

func (e *Engine) latencyOf(id string) int {
	e.latency.mu.Lock()
	defer e.latency.mu.Unlock()
	return e.latency.results[id]
}

// TestServers measures the servers asked for in the background; a newer test replaces one that runs. Each result
// comes with servers.tested.
func (e *Engine) TestServers(query ServersQuery) (any, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return e.testServers(query, nil)
}

// The caller holds writeMu so no edit can fall between taking the snapshot and registering the run.
func (e *Engine) testServers(query ServersQuery, onDone func(context.Context, map[string]int)) (any, error) {
	servers, err := e.testServersOf(query)
	if err != nil {
		return nil, err
	}
	settings, err := e.Settings()
	if err != nil {
		return nil, err
	}
	ctx, done := e.tests.start(testLatency, latencyBudget)
	if done == nil {
		return nil, context.Canceled
	}
	go func() {
		defer done()
		servers, live := e.takeLive(servers)
		results := e.runLatencyTest(ctx, servers, settings, live)
		if onDone != nil && results != nil && ctx.Err() == nil {
			onDone(ctx, results)
		}
	}()
	return nil, nil
}

// liveServer is the server of the running connection, which a test measures through that connection: a second
// tunnel with the same certificate or key may push the connection off its server.
type liveServer struct {
	id  string
	box *boxbox.Box
}

// takeLive takes the server of the running connection out of the servers of a test.
func (e *Engine) takeLive(servers []config.TestServer) ([]config.TestServer, *liveServer) {
	e.conn.mu.Lock()
	box := e.conn.box.Load()
	state := e.conn.state
	e.conn.mu.Unlock()
	if box == nil || state.State != ConnectionRunning {
		return servers, nil
	}
	i := slices.IndexFunc(servers, func(s config.TestServer) bool { return s.Tag == state.ServerID })
	if i < 0 {
		return servers, nil
	}
	return slices.Delete(slices.Clone(servers), i, i+1), &liveServer{id: state.ServerID, box: box}
}

func (e *Engine) stillLive(live *liveServer) bool {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	return e.conn.state.State == ConnectionRunning && e.conn.state.ServerID == live.id && e.conn.box.Load() == live.box &&
		(e.latency.changedSerial == 0 || e.latency.changedSerial != e.conn.serial)
}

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
			// another client may hold or answer with fake addresses. The links after the first are dialled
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
	for _, host := range hosts {
		if seen[host] {
			continue
		}
		seen[host] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			lookupCtx, cancel := context.WithTimeout(ctx, defaultLatencyTimeout+dohTimeout)
			defer cancel()
			if addr, err := lookupPast(lookupCtx, resolver, host, ipv4Only); err == nil {
				mu.Lock()
				resolved[host] = addr
				mu.Unlock()
			}
		}()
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

// A failed shared startup says nothing about reachability. If Xray failed,
// give the independent sing-box servers one attempt in the same time budget.
func openLatencyBox(ctx context.Context, in config.TestInput) (*testBox, bool) {
	box, err := openTestBox(in)
	if err == nil {
		return box, true
	}
	// openTestBox has already closed any partially started Xray instance.
	if ctx.Err() != nil || !box.xrayFailed {
		return box, false
	}
	retry := in
	retry.Servers = nil
	for _, s := range in.Servers {
		if !config.RunsOnXray(config.Entry(s.Server, s.Links), in.RealityOnXray) {
			retry.Servers = append(retry.Servers, s)
		}
	}
	if len(retry.Servers) == 0 {
		return box, false
	}
	// Keep individual build errors, including those from Xray profiles.
	fallback, err := openTestBox(retry)
	if err != nil {
		fallback.close()
		return box, false
	}
	fallback.failed = box.failed
	return fallback, false
}

func (e *Engine) runLatencyTest(ctx context.Context, servers []config.TestServer, settings Settings, live *liveServer) map[string]int {
	generation := e.latency.network.Load()
	offline := netmon.Offline()
	unreliable := func() bool { return offline || generation != e.latency.network.Load() || netmon.Offline() }
	all := make(map[string]int, len(servers)+1)
	for _, s := range servers {
		all[s.Tag] = 0
	}
	if live != nil {
		all[live.id] = 0
	}
	// Delay failures until the network has been checked at the end. Publishing
	// them sooner would let manual cleanup remove servers after a disconnect.
	publish := func(id string, ms int) {
		e.tests.publish(testLatency, ctx, func(ignored map[string]bool) {
			if ignored == nil || ignored[id] {
				return
			}
			all[id] = ms
			if ms <= 0 {
				return
			}
			e.latency.mu.Lock()
			e.latency.results[id] = ms
			e.latency.mu.Unlock()
			e.notify(EventServersTested, ServersTested{Results: []ServerLatency{{ServerID: id, Latency: ms}}})
		})
	}
	url, timeout, concurrency := e.latencyTest(settings)
	// A malformed test address saved by an older version says nothing about the servers.
	complete := validHTTPURL(url)
	if complete && !offline && live != nil && e.stillLive(live) {
		if ms, measured := e.latencyThrough(ctx, live.box, url, timeout); measured && e.stillLive(live) {
			publish(live.id, ms)
		}
	}
	if complete && len(servers) > 0 && ctx.Err() == nil && !unreliable() {
		in := e.testInput(ctx, servers, settings)
		box, ok := openLatencyBox(ctx, in)
		complete = ok && len(in.Servers) == len(servers)
		defer box.close()
		for _, tag := range box.failed {
			publish(tag, -1)
		}
		if box.box != nil {
			probe.BatchURLTestTo(ctx, box.box, box.tags, url, concurrency, false, timeout, func(result *probe.URLTestResult) {
				ms := -1
				if result.Error == nil {
					ms = max(1, int(result.Duration.Milliseconds()))
				}
				publish(result.Tag, ms)
			})
		}
	}
	var confirmed map[string]int
	e.tests.publish(testLatency, ctx, func(ignored map[string]bool) {
		report := ServersTested{Done: true, Results: []ServerLatency{}}
		switch {
		case unreliable():
			report.Reason = ReasonTestNetworkChanged
		case !complete || ctx.Err() != nil:
			report.Reason = ReasonTestIncomplete
		}
		e.latency.mu.Lock()
		for id, ms := range all {
			if ignored == nil || ignored[id] {
				if report.Reason == "" {
					report.Reason = ReasonTestIncomplete
				}
				continue
			}
			if ms > 0 {
				continue
			}
			if report.Reason == ReasonTestNetworkChanged || ctx.Err() != nil {
				ms = 0
			}
			if ms == 0 && report.Reason == "" {
				report.Reason = ReasonTestIncomplete
			}
			e.latency.results[id] = ms
			report.Results = append(report.Results, ServerLatency{ServerID: id, Latency: ms})
		}
		e.latency.mu.Unlock()
		if report.Reason == "" {
			confirmed = all
		}
		e.notify(EventServersTested, report)
	})
	return confirmed
}

// latencyThrough measures the delay through the running connection, the way a delay test measures through each
// server; names are found as for the rest of its traffic. measured is false when ctx ended first.
func (e *Engine) latencyThrough(ctx context.Context, box *boxbox.Box, url string, timeout time.Duration) (latency int, measured bool) {
	latency = -1
	probe.BatchURLTestTo(probe.LiveInstance(ctx), box, []string{config.TagProxy}, url, 1, false, timeout, func(result *probe.URLTestResult) {
		if result.Error == nil {
			latency = max(1, int(result.Duration.Milliseconds()))
		}
	})
	return latency, ctx.Err() == nil
}

// pingConnection keeps the delay of the server in use current: now and then it measures through the running
// connection until ctx ends with the connection.
func (e *Engine) pingConnection(ctx context.Context, box *boxbox.Box, serverID string) {
	live := &liveServer{id: serverID, box: box}
	timer := time.NewTimer(pingFirst)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		settings, err := e.Settings()
		url, timeout, _ := e.latencyTest(settings)
		if err != nil || !validHTTPURL(url) {
			timer.Reset(pingInterval)
			continue
		}
		generation := e.latency.network.Load()
		offline := netmon.Offline()
		e.latency.mu.Lock()
		epoch := e.latency.pingEpoch
		e.latency.mu.Unlock()
		latency, measured := e.latencyThrough(ctx, box, url, timeout)
		if !measured || !e.stillLive(live) {
			return
		}
		if latency < 0 && (offline || netmon.Offline() || generation != e.latency.network.Load()) {
			latency = 0
		}
		// Keep the event ordered with a concurrent edit or reset, just as a batch report is.
		e.tests.mu.Lock()
		e.latency.mu.Lock()
		if epoch != e.latency.pingEpoch {
			e.latency.mu.Unlock()
			e.tests.mu.Unlock()
			timer.Reset(pingInterval)
			continue
		}
		e.latency.results[serverID] = latency
		e.latency.mu.Unlock()
		e.notify(EventServersTested, ServersTested{Results: []ServerLatency{{ServerID: serverID, Latency: latency}}})
		e.tests.mu.Unlock()
		timer.Reset(pingInterval)
	}
}

func (e *Engine) closeLatencyTests() {
	e.tests.mu.Lock()
	e.tests.closed = true
	e.tests.mu.Unlock()
	e.tests.stopAll()
}
