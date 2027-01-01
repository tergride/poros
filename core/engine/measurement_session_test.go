package engine

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"PorosCore/internal/boxbox"
)

func measurementSession() (*Engine, *liveServer, *[]event) {
	var events []event
	e := &Engine{notify: func(method string, params any) {
		events = append(events, event{method, params})
	}}
	live := &liveServer{id: "a", box: &boxbox.Box{}}
	e.conn.serial = 1
	e.conn.state = ConnectionState{State: ConnectionRunning, ServerID: live.id, RequestID: e.conn.serial}
	e.conn.box.Store(live.box)
	return e, live, &events
}

func TestMeasurementsIgnoreReplacedSession(t *testing.T) {
	e, live, events := measurementSession()
	ipCtx, finishIP := e.tests.start(testIP, time.Minute)
	defer finishIP()
	speedCtx, finishSpeed := e.tests.start(testSpeed, time.Minute)
	defer finishSpeed()

	// The profile is unchanged, but the same server has already reconnected.
	e.conn.box.Store(&boxbox.Box{})
	ip := ServerIP{ServerID: live.id, IP: "192.0.2.1"}
	speed := ServerSpeed{ServerID: live.id, Download: "42 Mbps"}
	e.results.ip = map[string]ServerIP{live.id: ip}
	e.results.speed = map[string]ServerSpeed{live.id: speed}
	otherIP := ServerIP{ServerID: "b", IP: "192.0.2.2"}
	otherSpeed := ServerSpeed{ServerID: "b", Download: "12 Mbps"}
	e.finishIPTest(ipCtx, live, []ServerIP{{ServerID: live.id, IP: "192.0.2.3"}, otherIP})
	e.reportSpeed(speedCtx, live, []ServerSpeed{{ServerID: live.id, Download: "1 Mbps"}, otherSpeed}, true)

	if e.results.ipOf(live.id) != ip || e.results.speedOf(live.id) != speed {
		t.Fatal("late measurements replaced the new session's results")
	}
	if e.results.ipOf("b") != otherIP || e.results.speedOf("b") != otherSpeed {
		t.Fatal("the other server lost its measurements")
	}
	want := []event{
		{EventServersIPTested, ServersIPTested{Results: []ServerIP{otherIP}, Done: true}},
		{EventServersSpeedTested, ServersSpeedTested{Results: []ServerSpeed{otherSpeed}, Done: true}},
	}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("expected completion with only the other server: %+v", *events)
	}
}

func TestPingRejectsReplacedSession(t *testing.T) {
	e, live, events := measurementSession()
	current := &liveServer{id: live.id, box: &boxbox.Box{}}
	e.conn.box.Store(current.box)
	e.latency.results = map[string]int{}
	if !e.publishPing(current, e.latency.pingEpoch, 42) || len(*events) != 1 {
		t.Fatal("the current ping was not published")
	}
	*events = nil
	if e.publishPing(live, e.latency.pingEpoch, 7) || e.latencyOf(live.id) != 42 || len(*events) != 0 {
		t.Fatal("a late ping changed the new session's delay or announced a result")
	}
}

func TestPingKeepsEditedRouteSeparate(t *testing.T) {
	e, live, events := measurementSession()
	e.latency.results = map[string]int{live.id: 12}
	e.forgetResults(map[string]bool{live.id: true}, true)
	if !e.publishPing(live, 0, 9) || len(*events) != 0 {
		t.Fatal("late ping after an edit")
	}
	for _, ms := range []int{38, -1} {
		if !e.publishPing(live, e.latency.pingEpoch, ms) || e.ConnectionState().LiveLatency != ms || e.latencyOf(live.id) != 0 {
			t.Fatalf("edited route leaked into profile measurements: %d", ms)
		}
	}
	e.forgetResults(map[string]bool{live.id: true}, false)
	if e.ConnectionState().LiveLatency != 0 || !e.publishPing(live, 1, 23) || e.ConnectionState().LiveLatency != 0 {
		t.Fatal("result reset was undone by an in-flight measurement")
	}
	e.conn.state.State = ConnectionStarting
	if !e.publishPing(live, e.latency.pingEpoch, 22) || e.ConnectionState().LiveLatency != 0 {
		t.Fatal("a pending replacement ended the current worker or published a sample")
	}
}

func TestLatencyMeasuresRunningRouteAfterSubscriptionUpdate(t *testing.T) {
	e, states := openConnectionTest(t)
	link, _ := startTrojanServer(t)
	p := newProvider(t)
	p.serve(http.StatusOK, link)
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url, SelectIfEmpty: true})
	if err != nil {
		t.Fatal(err)
	}
	setSettings(t, e, func(s *Settings) { s.Preset = "through" })
	e.latencyURL = webPage(t)
	if _, err := e.StartConnection(); err != nil {
		t.Fatal(err)
	}
	state := waitState(t, states)
	if state.State != ConnectionRunning {
		t.Fatal("server did not start")
	}
	// The provider keeps the account and address, but the new profile requires
	// TLS, which the already running test server does not speak.
	p.serve(http.StatusOK, strings.Replace(link, "security=none", "security=tls", 1))
	update, err := e.UpdateSubscription(t.Context(), added.Group.ID)
	if err != nil || update.Changed != 1 {
		t.Fatalf("expected one profile change: %d, %v", update.Changed, err)
	}
	servers, err := e.testServersOf(ServersQuery{IDs: []string{state.ServerID}})
	if err != nil {
		t.Fatal(err)
	}
	others, live := e.takeLive(servers)
	if len(others) != 0 || live == nil || e.stillLive(live) {
		t.Fatal("the test must use the previous session without opening another tunnel")
	}
	ctx, done := e.tests.start(testLatency, time.Minute)
	defer done()
	results := e.runLatencyTest(ctx, others, DefaultSettings(), live)
	_, measured := results[state.ServerID]
	if results == nil || measured || e.ConnectionState().LiveLatency <= 0 || e.latencyOf(state.ServerID) != 0 {
		t.Fatalf("live delay=%d, profile delay=%d, confirmed=%v", e.ConnectionState().LiveLatency, e.latencyOf(state.ServerID), measured)
	}
}

func TestLatencyAfterCanceledReplacement(t *testing.T) {
	e, states, servers := openRestartTest(t)
	startForRestartTest(t, e, states)
	live := &liveServer{id: servers.IDs[0], box: e.conn.box.Load()}
	var restart ConnectionState
	func() {
		e.conn.lifecycle.Lock()
		defer e.conn.lifecycle.Unlock()
		restart = callConnectionStart(t, e, nil)
		// The profile changed while the new start was queued. A later selection
		// cancels the queued start, leaving the original route active.
		e.forgetResults(map[string]bool{live.id: true}, true)
		setSettings(t, e, func(s *Settings) { s.Server = servers.IDs[1] })
	}()
	if state := waitState(t, states); state.RequestID != restart.RequestID || state.ServerID != live.id || state.State != ConnectionRunning {
		t.Fatal("the queued start did not return to the original connection")
	}
	if !e.publishPing(live, e.latency.pingEpoch, 36) || e.ConnectionState().LiveLatency != 36 || e.latencyOf(live.id) != 0 {
		t.Fatal("old connection measured the updated profile after a canceled replacement")
	}
}

func TestLatencyPreservesReplacedSessionResult(t *testing.T) {
	e, live, events := measurementSession()
	ctx, done := e.tests.start(testLatency, time.Minute)
	defer done()
	e.conn.box.Store(&boxbox.Box{})
	e.latency.results = map[string]int{live.id: 42}
	confirmed := e.runLatencyTest(ctx, nil, DefaultSettings(), live)
	if confirmed != nil || e.latencyOf(live.id) != 42 {
		t.Fatal("the old batch confirmed a measurement or erased the new delay")
	}
	if len(*events) != 1 || (*events)[0].method != EventServersTested {
		t.Fatalf("expected a single latency report: %+v", *events)
	}
	report := (*events)[0].params.(ServersTested)
	if !report.Done || report.Reason != ReasonTestIncomplete || len(report.Results) != 0 {
		t.Fatalf("expected an incomplete batch without the old session: %+v", report)
	}
}
