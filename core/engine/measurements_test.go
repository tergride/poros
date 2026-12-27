package engine

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"PorosCore/config"
	"PorosCore/profile"
)

func TestCanceledMeasurementSkipsPendingLookups(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// Literal addresses resolve immediately, even with a canceled lookup context.
	if got := resolveEach(ctx, nil, []string{"192.0.2.1", "2001:db8::1"}, false); len(got) != 0 {
		t.Fatal("canceled batch started new lookups")
	}
}

func TestStoppingMeasurementsWaitsOnlyForTheCanceledBatch(t *testing.T) {
	var e Engine
	old, finish := e.tests.start(testIP, time.Minute)
	stopped := make(chan struct{})
	go func() {
		e.tests.stopAll()
		close(stopped)
	}()
	select {
	case <-old.Done():
	case <-time.After(3 * time.Second):
		finish()
		t.Fatal("the old batch was not canceled")
	}
	next, finishNext := e.tests.start(testIP, time.Minute)
	finish()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		finishNext()
		t.Fatal("stop waited for a later batch")
	}
	if next.Err() != nil {
		t.Error("stop canceled a later batch")
	}
	finishNext()
	e.closeLatencyTests()
	if _, done := e.tests.start(testIP, time.Minute); done != nil {
		done()
		t.Error("accepted a measurement after shutdown")
	}
}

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
	e.runLatencyTest(current, []config.TestServer{{Tag: "a"}}, DefaultSettings(), nil)
	if len(events) != 1 || !events[0].Done || events[0].Reason != ReasonTestIncomplete || e.latencyOf("a") != 0 {
		t.Fatalf("the current deadline must still end the test: %v", events)
	}
}

func TestLatencyDoesNotConfirmAnInvalidTargetOrAnEndedConnection(t *testing.T) {
	for _, invalidURL := range []bool{true, false} {
		var report ServersTested
		e := &Engine{latency: latencyTest{results: map[string]int{"a": -1}}, notify: func(_ string, payload any) {
			report = payload.(ServersTested)
		}}
		ctx, done := e.tests.start(testLatency, time.Minute)
		settings := DefaultSettings()
		var servers []config.TestServer
		var live *liveServer
		if invalidURL {
			settings.LatencyURL = "http://"
			servers = []config.TestServer{{Tag: "a"}}
		} else {
			live = &liveServer{id: "a"}
		}
		confirmed := e.runLatencyTest(ctx, servers, settings, live)
		done()
		if confirmed != nil || !report.Done || report.Reason != ReasonTestIncomplete || e.latencyOf("a") != 0 {
			t.Errorf("invalid URL %t: confirmed %v, report %+v", invalidURL, confirmed, report)
		}
	}
}

func TestLatencyAfterNetworkLoss(t *testing.T) {
	done := make(chan ServersTested, 3)
	e, _ := openConnectionTestWith(t, func(method string, payload any) {
		if method == EventServersTested && payload.(ServersTested).Done {
			done <- payload.(ServersTested)
		}
	})
	var cut atomic.Bool
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if cut.CompareAndSwap(true, false) {
			e.onDefaultInterface(nil, 0)
			// The route is back before the batch finishes.
			e.latency.network.Add(1)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer page.Close()
	e.latencyURL = page.URL
	link, _ := startTrojanServer(t)
	dead := fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=none#dead", freePort(t))
	p := newProvider(t)
	p.serve(http.StatusOK, dead, link)
	sub, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatal(err)
	}
	group := sub.Group.ID
	q := ServersQuery{GroupID: group}
	initial, _ := e.Servers(q)
	failed, alive := initial[0].ID, initial[1].ID
	wait := func(reason string) {
		t.Helper()
		select {
		case report := <-done:
			if report.Reason != reason {
				t.Fatalf("expected %q, got %+v", reason, report)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("missing completion")
		}
	}
	if _, err = e.TestServers(q); err != nil {
		t.Fatal(err)
	}
	wait("")
	if e.latencyOf(failed) != -1 {
		t.Fatal("server failure missing")
	}
	if _, err = e.ConfigureGroup(ConfigureGroup{ID: group, Settings: GroupSettings{Test: true, RemoveUnavailable: true, SortByLatency: true}}); err != nil {
		t.Fatal(err)
	}
	cut.Store(true)
	if _, err = e.UpdateSubscription(t.Context(), group); err != nil {
		t.Fatal(err)
	}
	wait(ReasonTestNetworkChanged)
	e.tests.running.Wait()
	if e.latencyOf(failed) != 0 || e.latencyOf(alive) <= 0 {
		t.Fatal("the failed probe must be cleared and the measurement kept")
	}
	if removed, err := e.CleanServers(CleanServers{GroupID: group, Unavailable: true}); err != nil || len(removed.IDs) != 0 {
		t.Fatalf("manual cleanup: %v, %v", removed, err)
	}
	current, _ := e.Servers(q)
	if !slices.Equal(names(current), names(initial)) {
		t.Fatal("an incomplete test changed the group")
	}
	if _, err = e.UpdateSubscription(t.Context(), group); err != nil {
		t.Fatal(err)
	}
	wait("")
	e.tests.running.Wait()
	current, _ = e.Servers(q)
	if len(current) != 1 || current[0].ID != alive {
		t.Fatal("ordinary cleanup did not resume")
	}
}

func TestLatencyFallbackAfterXrayStartFailure(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	bridge := config.Bridge{Port: uint16(listener.Addr().(*net.TCPAddr).Port), Username: "test", Password: "test"}
	vless, err := profile.ParseLink(fmt.Sprintf("vless://%s@127.0.0.1:443?type=xhttp&path=%%2Fx&security=none", testUUID))
	if err != nil {
		t.Fatal(err)
	}
	trojan, err := profile.ParseLink("trojan://secret@127.0.0.1:443?security=none")
	if err != nil {
		t.Fatal(err)
	}
	in := config.TestInput{Servers: []config.TestServer{
		{Tag: "x", Server: vless, Bridge: bridge}, {Tag: "other", Server: trojan}, {Tag: "invalid"},
	}}
	box, complete := openLatencyBox(t.Context(), in)
	defer box.close()
	if complete || box.box == nil || !slices.Equal(box.tags, []string{"other"}) || !slices.Equal(box.failed, []string{"invalid"}) {
		t.Fatalf("fallback after a busy bridge: complete=%v tags=%v failed=%v", complete, box.tags, box.failed)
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
