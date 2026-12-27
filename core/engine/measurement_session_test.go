package engine

import (
	"reflect"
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
