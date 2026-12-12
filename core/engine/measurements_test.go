package engine

import (
	"context"
	"testing"
	"time"

	"PorosCore/config"
)

func TestLatencyOnlyPublishesTheCurrentRun(t *testing.T) {
	var events []ServersTested
	e := &Engine{latency: latencyTest{results: map[string]int{"a": 42}}, notify: func(method string, payload any) {
		if method == EventServersTested {
			events = append(events, payload.(ServersTested))
		}
	}}
	old, finish := e.tests.start(testLatency, time.Minute)
	defer finish()
	current, finishNext := e.tests.start(testLatency, 0)
	defer finishNext()
	if old.Err() == nil {
		t.Fatal("old test still running")
	}
	// The empty profile is the actual input used for an unavailable chain link.
	e.runLatencyTest(old, []config.TestServer{{Tag: "a"}}, DefaultSettings(), nil)
	if len(events) > 0 || e.latencyOf("a") != 42 {
		t.Errorf("superseded run changed latency to %d and delivered %v", e.latencyOf("a"), events)
	}
	<-current.Done()
	e.runLatencyTest(current, nil, DefaultSettings(), nil)
	if len(events) != 1 || !events[0].Done {
		t.Fatalf("the current deadline must still end the test: %v", events)
	}
}

func TestResetActiveServerTraffic(t *testing.T) {
	dir := tempDir(t)
	e, _ := openTest(t, dir)
	added, err := e.AddServers(AddServers{NewGroup: "Mine", Text: trojanLink("a.example.com", "A") + "\n" + trojanLink("b.example.com", "B")})
	if err != nil || len(added.IDs) != 2 {
		t.Fatalf("need two servers: %v", err)
	}
	id := added.IDs[0]
	e.addTraffic(id, 200, 300)
	counter := &trafficCounter{serverID: id}
	e.traffic.active = counter
	counter.upload.Store(50)
	counter.download.Store(100)
	reset := func(server string) {
		t.Helper()
		if err := e.ResetTraffic(ServersQuery{IDs: []string{server}}); err != nil {
			t.Fatal(err)
		}
	}
	reset(id)
	counter.upload.Add(3)
	counter.download.Add(10)
	e.traffic.collect(counter, false)
	e.saveTraffic()
	if got := e.trafficOf(id); got != (trafficTotal{Upload: 3, Download: 10}) {
		t.Fatalf("after the periodic save: %+v", got)
	}
	counter.download.Add(100)
	reset(id)
	reset(id)
	counter.upload.Add(4)
	counter.download.Add(10)
	reset(added.IDs[1])
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	e.reportTraffic(ctx, counter)
	if e.traffic.active != nil {
		t.Fatal("stopped session still active")
	}
	e.Close()
	reopened, _ := openTest(t, dir)
	if got := reopened.trafficOf(id); got != (trafficTotal{Upload: 4, Download: 10}) {
		t.Fatalf("after stopping and reopening: %+v", got)
	}
}
