package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"PorosCore/config"
	"PorosCore/internal/boxbox"
	"PorosCore/internal/netmon"
	"PorosCore/internal/probe"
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
			if live != nil && live.id == id && !e.stillLive(live) {
				if !unreliable() && e.publishRouteLatency(live, ms) {
					delete(all, id)
				}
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
	if complete && !offline && live != nil {
		if current, _ := e.liveRoute(live); current {
			if ms, measured := e.latencyThrough(ctx, live.box, url, timeout); measured {
				publish(live.id, ms)
			}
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
	return e.finishLatencyTest(ctx, live, all, complete, unreliable)
}

func (e *Engine) finishLatencyTest(ctx context.Context, live *liveServer, all map[string]int, complete bool, unreliable func() bool) map[string]int {
	var confirmed map[string]int
	e.tests.publish(testLatency, ctx, func(ignored map[string]bool) {
		report := ServersTested{Done: true, Results: []ServerLatency{}}
		switch {
		case unreliable():
			report.Reason = ReasonTestNetworkChanged
		case !complete || ctx.Err() != nil:
			report.Reason = ReasonTestIncomplete
		}
		expired := false
		if live != nil {
			_, included := all[live.id]
			expired = included && !e.stillLive(live)
		}
		if expired && report.Reason == "" {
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
			if expired && id == live.id {
				// Clear a previous failure so it cannot drive cleanup. Never
				// overwrite a valid measurement from a newer connection.
				if e.latency.results[id] >= 0 || e.conn.box.Load() != nil {
					continue
				}
				ms = 0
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
		if !measured {
			return
		}
		if latency < 0 && (offline || netmon.Offline() || generation != e.latency.network.Load()) {
			latency = 0
		}
		if !e.publishPing(live, epoch, latency) {
			return
		}
		timer.Reset(pingInterval)
	}
}
