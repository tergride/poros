package engine

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"PorosCore/config"
)

func TestEditedRouteRejectsLateLatency(t *testing.T) {
	var report ServersTested
	e := &Engine{latency: latencyTest{results: map[string]int{"a": -1}}, notify: func(_ string, value any) {
		report = value.(ServersTested)
	}}
	e.conn.serial = 1
	e.conn.state = ConnectionState{State: ConnectionRunning, ServerID: "a"}
	live := &liveServer{id: "a"}
	ctx, done := e.tests.start(testLatency, time.Minute)
	defer done()
	e.forgetResults(map[string]bool{"a": true}, true)
	if e.stillLive(live) || e.latencyOf("a") != 0 {
		t.Fatal("the active tunnel still uses the old profile")
	}
	e.conn.serial++
	if !e.stillLive(live) {
		t.Fatal("the next connection must be measurable")
	}
	e.latency.results["a"] = 42
	settings := DefaultSettings()
	settings.LatencyURL = "http://"
	confirmed := e.runLatencyTest(ctx, []config.TestServer{{Tag: "a"}}, settings, nil)
	if confirmed != nil || !report.Done || len(report.Results) != 0 || e.latencyOf("a") != 42 {
		t.Fatalf("the old batch overwrote a newer result: %+v", report)
	}
}

func TestServerEditsDiscardOnlyObsoleteResults(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	added, err := e.AddServers(AddServers{NewGroup: "Mine", Text: trojanLink("a.example", "A") + "\n" + trojanLink("b.example", "B")})
	if err != nil {
		t.Fatal(err)
	}
	id, other := added.IDs[0], added.IDs[1]
	s, err := e.Server(ByID{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	e.latency.results[id], e.latency.results[other] = -1, 42
	e.results.ip[id] = ServerIP{ServerID: id, IP: "192.0.2.1"}
	e.results.speed[id] = ServerSpeed{ServerID: id, Download: "10 Mbps"}
	e.addTraffic(id, 10, 20)
	s.Profile.Name = "Renamed"
	if got, err := e.SaveServer(SaveServer{ID: id, Profile: s.Profile}); err != nil || got.Latency != -1 || got.SpeedDown == "" || got.ExitIP == "" {
		t.Fatalf("a rename lost measurements: %v", err)
	}
	ctx, done := e.tests.start(testIP, time.Minute)
	defer done()
	s.Profile.Server = "new.example"
	got, err := e.SaveServer(SaveServer{ID: id, Profile: s.Profile})
	if err != nil || got.Latency != 0 || got.SpeedDown != "" || got.ExitIP != "" || got.Upload != 10 || got.Download != 20 {
		t.Fatalf("edited server: %+v, %v", got, err)
	}
	e.finishIPTest(ctx, nil, []ServerIP{{ServerID: id, IP: "192.0.2.1"}, {ServerID: other, IP: "192.0.2.2"}})
	if e.results.ipOf(id).IP != "" || e.results.ipOf(other).IP != "192.0.2.2" || e.latencyOf(other) != 42 {
		t.Fatal("a late report should only apply to unedited servers")
	}
	if removed, err := e.CleanServers(CleanServers{Unavailable: true}); err != nil || len(removed.IDs) != 0 {
		t.Fatalf("the old failure removed an edited server: %v", err)
	}
	if err := e.ClearResults(ServersQuery{IDs: []string{other}}); err != nil {
		t.Fatal(err)
	}
	e.finishIPTest(ctx, nil, []ServerIP{{ServerID: other, IP: "192.0.2.2"}})
	if e.results.ipOf(other).IP != "" {
		t.Fatal("a late report undid a manual reset")
	}
}

func TestServerTestsAndCleanup(t *testing.T) {
	var mu sync.Mutex
	var tested []ServerLatency
	var speeds []ServerSpeed
	latencyDone, speedDone := make(chan struct{}, 4), make(chan struct{}, 1)
	e, states := openConnectionTestWith(t, func(method string, params any) {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case EventServersTested:
			report := params.(ServersTested)
			tested = append(tested, report.Results...)
			if report.Done {
				latencyDone <- struct{}{}
			}
		case EventServersSpeedTested:
			report := params.(ServersSpeedTested)
			speeds = append(speeds, report.Results...)
			if report.Done {
				speedDone <- struct{}{}
			}
		}
	})
	wait := func(done chan struct{}, what string) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatalf("the %s did not finish", what)
		}
	}
	page := webPage(t)
	e.latencyURL = page
	link, _ := startTrojanServer(t)
	dead := fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=none#dead", freePort(t))
	p := newProvider(t)
	p.serve(http.StatusOK, link, dead)
	update, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatal(err)
	}
	servers, _ := e.Servers(ServersQuery{GroupID: update.Group.ID})
	alive, gone := servers[0].ID, servers[1].ID

	// A test of the servers picked alone.
	if _, err = e.TestServers(ServersQuery{IDs: []string{alive}}); err != nil {
		t.Fatal(err)
	}
	wait(latencyDone, "delay test of one server")
	mu.Lock()
	if len(tested) != 1 || tested[0].ServerID != alive || tested[0].Latency <= 0 {
		t.Errorf("a test of one server: %+v", tested)
	}
	mu.Unlock()
	if _, err = e.TestServers(ServersQuery{}); err != nil {
		t.Fatal(err)
	}
	wait(latencyDone, "delay test")

	settings, _ := e.Settings()
	settings.SpeedTestMode, settings.SpeedTestURL = SpeedTestSimple, page
	if _, err = e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err = e.SpeedTestServers(ServersQuery{IDs: []string{alive}}); err != nil {
		t.Fatal(err)
	}
	wait(speedDone, "speed test")
	if got, _ := e.Server(ByID{ID: alive}); got.Server.SpeedDown == "" || len(speeds) != 1 || speeds[0].Error != "" {
		t.Errorf("a simple speed test: %+v, reported %+v", got.Server, speeds)
	}

	removed, err := e.CleanServers(CleanServers{GroupID: update.Group.ID, Unavailable: true})
	if err != nil || len(removed.IDs) != 1 || removed.IDs[0] != gone {
		t.Fatalf("removing the server that did not answer: %+v, %v", removed, err)
	}

	settings, _ = e.Settings()
	settings.Server, settings.Preset = alive, "through"
	if _, err = e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	connectAndFetch(t, e, states, page)
	e.StopConnection()
	waitState(t, states)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got, _ := e.Server(ByID{ID: alive}); got.Server.Download > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the traffic of the connection was not counted to its server")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err = e.ResetTraffic(ServersQuery{IDs: []string{alive}}); err != nil {
		t.Fatal(err)
	}
	if err = e.ClearResults(ServersQuery{GroupID: update.Group.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.Server(ByID{ID: alive}); got.Server.Download != 0 || got.Server.Latency != 0 || got.Server.SpeedDown != "" {
		t.Errorf("after the reset and the clearing: %+v", got.Server)
	}
}

// countingFront forwards the connections to a port of its own to target on loopback and counts them.
func countingFront(t *testing.T, target uint16) (uint16, *atomic.Int32) {
	t.Helper()
	port := freePort(t)
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	accepted := new(atomic.Int32)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go func() {
				defer conn.Close()
				upstream, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(target))))
				if err != nil {
					return
				}
				defer upstream.Close()
				go io.Copy(upstream, conn)
				io.Copy(conn, upstream)
			}()
		}
	}()
	return port, accepted
}

// Tests of an OpenVPN server. With no connection the speed test waits for the handshake of its own tunnel, which
// refuses dials until then. The server in use is tested through its connection, not through a tunnel of its own, which
// a server may take for the same client coming back and push the connection off: its delay and speed come, and the
// server sees no other client.
func TestOpenVPNServerTests(t *testing.T) {
	var mu sync.Mutex
	var tested []ServerLatency
	var speeds []ServerSpeed
	latencyDone, speedDone := make(chan struct{}, 1), make(chan struct{}, 1)
	e, states := openConnectionTestWith(t, func(method string, params any) {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case EventServersTested:
			report := params.(ServersTested)
			tested = append(tested, report.Results...)
			if report.Done {
				latencyDone <- struct{}{}
			}
		case EventServersSpeedTested:
			report := params.(ServersSpeedTested)
			speeds = append(speeds, report.Results...)
			if report.Done {
				speedDone <- struct{}{}
			}
		}
	})
	wait := func(done chan struct{}, what string) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatalf("the %s did not finish", what)
		}
	}
	page := insidePage(t)
	e.latencyURL = page
	certificate, key := testCertificate(t)
	port := freePort(t)
	runServer(t, fmt.Sprintf(`{"log":{"level":"warn"},"endpoints":[{"type":"openvpn-server","tag":"ovpn-in","listen":"127.0.0.1",`+
		`"listen_port":%d,"network":"tcp","address":["10.8.0.1/24"],"users":[{"username":"u","password":"pw"}],`+
		`"tls":{"certificate":%s,"key":%s,"verify_client_certificate":"none"}}],"outbounds":[{"type":"direct","tag":"direct"}],%s}`,
		port, jsonText(t, certificate), jsonText(t, key), insideRoute))
	front, clients := countingFront(t, port)
	useServer(t, e, porosLink(t, fmt.Sprintf(`{"type":"openvpn","name":"local","server":"127.0.0.1","server_port":%d,`+
		`"openvpn":{"network":"tcp","username":"u","password":"pw","ca":%s}}`, front, jsonText(t, certificate))))
	settings, _ := e.Settings()
	settings.SpeedTestMode, settings.SpeedTestURL = SpeedTestSimple, page
	if _, err := e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SpeedTestServers(ServersQuery{IDs: []string{settings.Server}}); err != nil {
		t.Fatal(err)
	}
	wait(speedDone, "speed test with no connection")
	mu.Lock()
	if len(speeds) != 1 || speeds[0].Error != "" || speeds[0].Download == "" {
		t.Errorf("the speed with no connection: %+v", speeds)
	}
	speeds = nil
	mu.Unlock()

	connectAndFetch(t, e, states, page)
	connected := clients.Load()
	if _, err := e.TestServers(ServersQuery{IDs: []string{settings.Server, settings.Server}}); err != nil {
		t.Fatal(err)
	}
	wait(latencyDone, "delay test")
	if _, err := e.SpeedTestServers(ServersQuery{IDs: []string{settings.Server}}); err != nil {
		t.Fatal(err)
	}
	wait(speedDone, "speed test")
	mu.Lock()
	defer mu.Unlock()
	// The delay the connection measures by itself may come too.
	if len(tested) == 0 || slices.ContainsFunc(tested, func(r ServerLatency) bool { return r.ServerID != settings.Server || r.Latency <= 0 }) {
		t.Errorf("the delay of the server in use: %+v", tested)
	}
	if len(speeds) != 1 || speeds[0].ServerID != settings.Server || speeds[0].Error != "" || speeds[0].Download == "" {
		t.Errorf("the speed of the server in use: %+v", speeds)
	}
	if n := clients.Load() - connected; n != 0 {
		t.Errorf("the tests of the server in use opened %d tunnels of their own", n)
	}
}

func TestResolveServers(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	added, err := e.AddServers(AddServers{NewGroup: "Mine", Text: "trojan://pw@localhost:443?security=tls#Local\n" +
		"trojan://pw@192.0.2.1:443?security=tls#Address"})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := e.ResolveServers(ServersQuery{GroupID: added.Group.ID})
	if err != nil || resolved.Resolved != 1 {
		t.Fatalf("ResolveServers: %+v, %v", resolved, err)
	}
	local, _ := e.Server(ByID{ID: added.IDs[0]})
	if addr, err := netip.ParseAddr(local.Profile.Server); err != nil || !addr.IsLoopback() || local.Profile.Trojan.TLS.ServerName != "localhost" {
		t.Errorf("localhost resolved: %s, server name %q", local.Profile.Server, local.Profile.Trojan.TLS.ServerName)
	}
}
