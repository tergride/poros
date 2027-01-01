package engine

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"PorosCore/config"
	"PorosCore/internal/boxbox"
)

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

func (e *Engine) closeLatencyTests() {
	e.tests.mu.Lock()
	e.tests.closed = true
	e.tests.mu.Unlock()
	e.tests.stopAll()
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
	current, edited := e.liveRoute(live)
	return current && !edited
}

func (e *Engine) liveRoute(live *liveServer) (current, edited bool) {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	return e.matchesLive(live), e.latency.changedSerial != 0 && e.latency.changedSerial == e.conn.serial
}

// The caller holds conn.mu.
func (e *Engine) matchesLive(live *liveServer) bool {
	return e.conn.state.State == ConnectionRunning && e.conn.state.ServerID == live.id && e.conn.box.Load() == live.box
}

// An updated subscription can reuse the same ID while the previous route
// still carries traffic. Keep its delay out of the saved profile's results.
func (e *Engine) publishRouteLatency(live *liveServer, ms int) bool {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if !e.matchesLive(live) || e.latency.changedSerial == 0 || e.latency.changedSerial != e.conn.serial {
		return false
	}
	if state := e.conn.state; state.LiveLatency != ms {
		state.LiveLatency = ms
		e.setState(state)
	}
	return true
}

// serverResults holds the speed and IP tests of the servers, by ID, until they are cleared or Poros closes.
type serverResults struct {
	mu    sync.Mutex
	speed map[string]ServerSpeed
	ip    map[string]ServerIP
}

func (r *serverResults) speedOf(id string) ServerSpeed {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.speed[id]
}

func (r *serverResults) ipOf(id string) ServerIP {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ip[id]
}

// The current run can outlive the connection it measured. Check the identity
// while publishing, under the same lock as profile changes and result resets.
func (e *Engine) skipMeasurement(ignored map[string]bool, live *liveServer, id string) bool {
	return ignored == nil || ignored[id] || live != nil && live.id == id && !e.stillLive(live)
}

func (e *Engine) reportSpeed(ctx context.Context, live *liveServer, results []ServerSpeed, last bool) {
	e.tests.publish(testSpeed, ctx, func(ignored map[string]bool) {
		results = slices.DeleteFunc(results, func(r ServerSpeed) bool { return e.skipMeasurement(ignored, live, r.ServerID) })
		if len(results) == 0 && !last {
			return
		}
		e.results.mu.Lock()
		for _, result := range results {
			e.results.speed[result.ServerID] = result
		}
		e.results.mu.Unlock()
		e.notify(EventServersSpeedTested, ServersSpeedTested{Results: results, Done: last})
	})
}

func (e *Engine) finishIPTest(ctx context.Context, live *liveServer, results []ServerIP) {
	e.tests.publish(testIP, ctx, func(ignored map[string]bool) {
		results = slices.DeleteFunc(results, func(r ServerIP) bool { return e.skipMeasurement(ignored, live, r.ServerID) })
		e.results.mu.Lock()
		for _, result := range results {
			e.results.ip[result.ServerID] = result
		}
		e.results.mu.Unlock()
		e.notify(EventServersIPTested, ServersIPTested{Results: results, Done: true})
	})
}

// A reset skips one sample. A replaced connection ends the periodic worker.
func (e *Engine) publishPing(live *liveServer, epoch uint64, latency int) bool {
	e.tests.mu.Lock()
	defer e.tests.mu.Unlock()
	if e.tests.closed || e.conn.box.Load() != live.box {
		return false
	}
	e.latency.mu.Lock()
	reset := epoch != e.latency.pingEpoch
	e.latency.mu.Unlock()
	// A pending replacement can be canceled and return to the same worker.
	if reset || e.publishRouteLatency(live, latency) || !e.stillLive(live) {
		return true
	}
	e.latency.mu.Lock()
	e.latency.results[live.id] = latency
	e.latency.mu.Unlock()
	e.notify(EventServersTested, ServersTested{Results: []ServerLatency{{ServerID: live.id, Latency: latency}}})
	return true
}

// Drop late measurements of the same profiles as well. A restore replaces all profiles (nil ids).
func (e *Engine) forgetResults(ids map[string]bool, edited bool) {
	all := ids == nil
	if !all && len(ids) == 0 {
		return
	}
	e.tests.mu.Lock()
	defer e.tests.mu.Unlock()
	for kind, ignored := range e.tests.ignored {
		if all {
			e.tests.ignored[kind] = nil
		} else if ignored != nil {
			maps.Copy(ignored, ids)
		}
	}
	e.conn.mu.Lock()
	a := e.conn.applied
	active := all || ids[e.conn.state.ServerID] || a != nil && len(a.servers) != 0 && ids[a.settings.Server]
	if active && edited {
		e.latency.changedSerial = e.conn.serial
	}
	if old := e.conn.replacing; old != nil && (all || ids[old.state.ServerID]) {
		old.routeEdited = old.routeEdited || edited
		if !edited {
			old.state.LiveLatency = 0
		}
		active = true
	}
	if state := e.conn.state; active && !edited && state.LiveLatency != 0 {
		state.LiveLatency = 0
		e.setState(state)
	}
	e.conn.mu.Unlock()
	e.latency.mu.Lock()
	e.results.mu.Lock()
	if active {
		e.latency.pingEpoch++
	}
	if all {
		clear(e.latency.results)
		clear(e.results.speed)
		clear(e.results.ip)
	}
	for id := range ids {
		delete(e.latency.results, id)
		delete(e.results.speed, id)
		delete(e.results.ip, id)
	}
	e.results.mu.Unlock()
	e.latency.mu.Unlock()
}
