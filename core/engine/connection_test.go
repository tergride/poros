package engine

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"

	"PorosCore/config"
	"PorosCore/internal/boxmain"
	"PorosCore/internal/marker"
	"PorosCore/internal/xray"
	"PorosCore/profile"
)

// The connection tests run real cores on loopback: a server, Poros's mixed inbound on a free port, and a web
// page behind them. TUN and the system proxy stay off.

// freePort finds a port free on loopback for TCP and UDP both: Windows keeps ranges of ports of one protocol for
// itself that are free for the other, and a server on QUIC or WireGuard would fail to start on one of them. The
// port is a random one, since Windows hands out the ports of either protocol in a row and a run of them can fall
// into one such range. It lies below the ports outgoing connections take theirs from (49152 and up on Windows,
// 32768 and up on Linux) and below those of the bridges to Xray: between this check and the start of what listens
// on the port, a connection of another test would take it otherwise.
func freePort(t *testing.T) uint16 {
	t.Helper()
	var last error
	for range 200 {
		port := strconv.Itoa(10000 + rand.IntN(bridgePortLow-10000))
		packet, err := net.ListenPacket("udp", net.JoinHostPort("127.0.0.1", port))
		if err != nil {
			last = err
			continue
		}
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
		packet.Close()
		if err == nil {
			listener.Close()
			value, _ := strconv.Atoi(port)
			return uint16(value)
		}
		last = err
	}
	t.Fatalf("no port is free for both TCP and UDP: %v", last)
	return 0
}

func openConnectionTest(t *testing.T) (*Engine, chan ConnectionState) {
	return openConnectionTestWith(t, nil)
}

// openConnectionTestWith hands the events other than connection.changed to other.
func openConnectionTestWith(t *testing.T, other Notify) (*Engine, chan ConnectionState) {
	t.Helper()
	states := make(chan ConnectionState, 64)
	e, err := Open(Config{DataDir: tempDir(t), MixedPort: freePort(t), Notify: func(method string, params any) {
		switch {
		case method == EventConnectionChanged:
			states <- params.(ConnectionState)
		case other != nil:
			other(method, params)
		}
	}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { e.Close() })
	// Everything through the server, loopback included: the built-in presets send private addresses direct.
	e.presets = append(e.presets, presetRecord{ID: "through", Preset: config.Preset{Name: "Through", DefaultOutbound: config.OutboundProxy}})
	return e, states
}

// waitState waits for the connection to settle: running or idle.
func waitState(t *testing.T, states chan ConnectionState) ConnectionState {
	t.Helper()
	timeout := time.After(30 * time.Second)
	for {
		select {
		case state := <-states:
			if state.State == ConnectionRunning || state.State == ConnectionIdle {
				return state
			}
		case <-timeout:
			t.Fatal("the connection did not settle in 30 seconds")
		}
	}
}

// useServer adds a subscription with one server and picks it.
func useServer(t *testing.T, e *Engine, link string) {
	t.Helper()
	p := newProvider(t)
	p.serve(http.StatusOK, link)
	update, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatalf("AddSubscription: %v", err)
	}
	servers, err := e.Servers(ServersQuery{GroupID: update.Group.ID})
	if err != nil || len(servers) != 1 {
		t.Fatalf("servers: %v, %v", servers, err)
	}
	settings := DefaultSettings()
	settings.Server, settings.Preset = servers[0].ID, "through"
	if _, err = e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
}

func webPage(t *testing.T) string {
	t.Helper()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "through the server")
	}))
	t.Cleanup(page.Close)
	return page.URL
}

func fetchThrough(e *Engine, page string) (string, error) {
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(int(e.mixedPort)))}
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
	response, err := client.Get(page)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %s", response.Status)
	}
	body, err := io.ReadAll(response.Body)
	return string(body), err
}

func connectAndFetch(t *testing.T, e *Engine, states chan ConnectionState, page string) {
	t.Helper()
	if state, _ := e.StartConnection(); state.State != ConnectionStarting {
		t.Fatalf("connection.start answers with the starting state, got %+v", state)
	}
	if state := waitState(t, states); state.State != ConnectionRunning || state.Error != "" {
		t.Fatalf("the connection did not come up: %+v", state)
	}
	if body, err := fetchThrough(e, page); err != nil || body != "through the server" {
		t.Fatalf("fetch through Poros: %q, %v", body, err)
	}
}

func TestConnectionThroughSingBox(t *testing.T) {
	e, states := openConnectionTest(t)
	page := webPage(t)
	port := freePort(t)
	server, cancel, err := boxmain.Create([]byte(fmt.Sprintf(`{"log":{"level":"warn"},`+
		`"inbounds":[{"type":"trojan","listen":"127.0.0.1","listen_port":%d,"users":[{"password":"secret"}]}],`+
		`"outbounds":[{"type":"direct","tag":"direct"}]}`, port)), nil)
	if err != nil {
		t.Fatalf("the test server: %v", err)
	}
	useServer(t, e, fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=none#local", port))

	connectAndFetch(t, e, states, page)
	// A start while running reconnects.
	connectAndFetch(t, e, states, page)

	cancel()
	server.Close()
	if _, err = fetchThrough(e, page); err == nil {
		t.Fatal("with the server gone the page must not open: the traffic went around it")
	}
	e.StopConnection()
	if state := waitState(t, states); state.State != ConnectionIdle || state.Error != "" {
		t.Fatalf("stop: %+v", state)
	}
	if !portFree(net.JoinHostPort("127.0.0.1", strconv.Itoa(int(e.mixedPort)))) {
		t.Fatal("a stopped connection must free its port")
	}
}

// The preset is told as the start reads it, and stays the connection's whatever is chosen after.
func TestConnectionTellsItsPreset(t *testing.T) {
	e, states := openConnectionTest(t)
	useServer(t, e, fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=none#local", freePort(t)))
	if state, _ := e.StartConnection(); state.Preset != "" {
		t.Fatalf("the preset is told before it is read: %+v", state)
	}
	var told []string
	timeout := time.After(30 * time.Second)
	for settled := false; !settled; {
		select {
		case state := <-states:
			told = append(told, state.State+":"+state.Preset)
			settled = state.State == ConnectionRunning || state.State == ConnectionIdle
		case <-timeout:
			t.Fatal("the connection did not settle in 30 seconds")
		}
	}
	if want := []string{"starting:", "starting:through", "running:through"}; !slices.Equal(told, want) {
		t.Fatalf("the start told %q, want %q", told, want)
	}

	settings, err := e.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.Preset = standardPreset
	if _, err = e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if state := waitState(t, states); state.Preset != "through" || !state.RestartRequired {
		t.Errorf("choosing another preset did not leave the original in use: %+v", state)
	}
	e.StopConnection()
	if state := waitState(t, states); state.State != ConnectionIdle || state.Preset != "" {
		t.Errorf("stop: %+v", state)
	}
}

func TestXrayRestartsAfterPartialStart(t *testing.T) {
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	socks := func(port int) string {
		return fmt.Sprintf(`{"listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"auth":"noauth"}}`, port)
	}
	first := socks(int(freePort(t)))
	for i, inbounds := range []string{first + "," + socks(busy.Addr().(*net.TCPAddr).Port), first} {
		instance, err := xray.CreateXrayInstance(`{"inbounds":[` + inbounds + `],"outbounds":[{"protocol":"freedom"}]}`)
		if err != nil {
			t.Fatal(err)
		}
		err = instance.Start()
		instance.Close()
		if (i == 0) != (err != nil) {
			t.Fatalf("start %d: %v", i, err)
		}
	}
}

func TestConnectionThroughXray(t *testing.T) {
	for _, mux := range []bool{false, true} {
		t.Run(fmt.Sprintf("multiplex=%t", mux), func(t *testing.T) {
			testConnectionThroughXray(t, mux)
		})
	}
}

func testConnectionThroughXray(t *testing.T, mux bool) {
	e, states := openConnectionTest(t)
	page := webPage(t)
	port := freePort(t)
	server, err := xray.CreateXrayInstance(fmt.Sprintf(`{"log":{"loglevel":"warning"},`+
		`"inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"vless","settings":{"clients":[{"id":"%s"}],"decryption":"none"},`+
		`"streamSettings":{"network":"xhttp","xhttpSettings":{"path":"/x"}}}],`+
		// Xray's freedom refuses private targets unless told otherwise; the page is on loopback.
		`"outbounds":[{"protocol":"freedom","settings":{"firewall":[{"action":"allow","ip":["127.0.0.0/8"]}]}}]}`, port, testUUID))
	if err != nil {
		t.Fatalf("the test server: %v", err)
	}
	if err = server.Start(); err != nil {
		t.Fatalf("the test server: %v", err)
	}
	t.Cleanup(func() { server.Close() })
	if mux {
		useServer(t, e, fmt.Sprintf(`{"protocol":"vless","settings":{"address":"127.0.0.1","port":%d,"id":"%s","encryption":"none",`+
			`"multiplex":{"maxInnerConns":4,"xudpMaxInnerConns":2}},"streamSettings":{"network":"xhttp","xhttpSettings":{"path":"/x"}}}`, port, testUUID))
	} else {
		useServer(t, e, fmt.Sprintf("vless://%s@127.0.0.1:%d?type=xhttp&path=%%2Fx&security=none#xhttp", testUUID, port))
	}

	connectAndFetch(t, e, states, page)
	if body, err := fetchThrough(e, page); err != nil || body != "through the server" {
		t.Fatalf("second request through Poros: %q, %v", body, err)
	}
	checkRuntime := func(active bool) {
		t.Helper()
		e.conn.lifecycle.Lock()
		running := e.conn.running != nil
		hasXray := running && e.conn.running.xray != nil
		onXray := e.conn.onXray.Load()
		box, tracker, history := e.conn.box.Load() != nil, e.conn.tracker.Load() != nil, e.conn.history.Load() != nil
		e.conn.lifecycle.Unlock()
		if running != active || hasXray != active || onXray != active || box != active || tracker != active || history != active {
			t.Fatalf("expected active=%t, got running=%t xray=%t onXray=%t box=%t tracker=%t history=%t",
				active, running, hasXray, onXray, box, tracker, history)
		}
	}
	checkRuntime(true)
	if _, err := e.StopConnection(); err != nil {
		t.Fatal(err)
	}
	if state := waitState(t, states); state.State != ConnectionIdle || state.Error != "" {
		t.Fatalf("stop: %+v", state)
	}
	checkRuntime(false)
}

// Stop during a start that hangs, here on the lookup of the server, ends it at once instead of after the timeout.
func TestStopCancelsAStart(t *testing.T) {
	e, states := openConnectionTest(t)
	asked := make(chan struct{}, 4)
	doh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	defer doh.Close()
	servers, client := dohServers, dohClient
	t.Cleanup(func() { dohServers, dohClient = servers, client })
	dohServers, dohClient = []string{doh.URL}, doh.Client
	useServer(t, e, fmt.Sprintf("vless://%s@slow.poros-test.invalid:443?type=xhttp&path=%%2Fx&security=none#slow", testUUID))

	began := time.Now()
	e.StartConnection()
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("the start did not get to the lookup")
	}
	e.StopConnection()
	if state := waitState(t, states); state.State != ConnectionIdle || state.Error != "" {
		t.Fatalf("a cancelled start ends idle without an error: %+v", state)
	}
	if took := time.Since(began); took > resolveTimeout {
		t.Errorf("the start was not cancelled: it took %s", took)
	}
	e.conn.lifecycle.Lock()
	running := e.conn.running
	e.conn.lifecycle.Unlock()
	if running != nil {
		t.Error("a cancelled start left a connection")
	}
}

func TestStopCancelsProtectedServerSwitch(t *testing.T) {
	g := &fakeGuard{}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	settings, err := k.Settings()
	if err != nil || settings.Tun || settings.SystemProxy || settings.AllowLAN {
		t.Fatalf("expected a local proxy only: %v", err)
	}
	if _, err := k.StartConnection(); err != nil {
		t.Fatal(err)
	}
	if a := waitState(t, k.states); a.State != ConnectionRunning || a.ServerID != settings.Server || a.Error != "" {
		t.Fatalf("first server: %+v", a)
	}
	if state := k.KillSwitchState(); state != (KillSwitchState{On: true}) {
		t.Fatalf("first server is not protected: %+v", state)
	}

	// Explicit F5 sign-in pauses the switch before the second server is contacted.
	link := profile.PorosLink(profile.Profile{Type: profile.TypeOpenConnect, Name: "B", Server: "127.0.0.1", ServerPort: 443,
		OpenConnect: &profile.OpenConnect{Flavor: "f5", SAML: true}})
	added, err := k.AddServers(AddServers{NewGroup: "Mine", Text: link})
	if err != nil {
		t.Fatal(err)
	}
	settings.Server = added.IDs[0]
	if _, err := k.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := k.StartConnection(); err != nil {
		t.Fatal(err)
	}
	login := waitBrowserLogin(t, k.states)
	if _, err := k.claimBrowserLogin(ByID{ID: login.ID}); err != nil {
		t.Fatal(err)
	}
	if state := k.KillSwitchState(); state != (KillSwitchState{On: true}) || len(k.blocks) != 1 {
		t.Fatalf("protection changed during the switch: %+v", state)
	}
	if _, err := k.StopConnection(); err != nil {
		t.Fatal(err)
	}
	late := browserResult{ID: login.ID, Status: "ok", MRHSession: "test-session", F5ST: "test-token"}
	if _, err := k.finishBrowserLogin(late); reason(err) != ReasonInvalidValue {
		t.Fatalf("late sign-in after Stop: %v", err)
	}
	for _, want := range []string{ConnectionStarting, ConnectionStopping, ConnectionIdle} {
		select {
		case state := <-k.states:
			if state.State != want || state.Error != "" || state.ServerID != "" || (state.Login != nil) != (want == ConnectionStarting) {
				t.Fatalf("want %s, got %+v", want, state)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("missing %s event", want)
		}
	}
	if state := k.ConnectionState(); state.State != ConnectionIdle || len(k.states) != 0 {
		t.Fatalf("connection changed after Stop: %+v", state)
	}
	if saved, err := k.Settings(); err != nil || saved.Server != settings.Server || saved.KillSwitch != KillSwitchConnected {
		t.Fatalf("Stop changed the server or protection mode: %q, %q, %v", saved.Server, saved.KillSwitch, err)
	}
	if state := k.KillSwitchState(); state != (KillSwitchState{}) || len(k.blocks) != 2 || g.on() || refusing(k.Engine) {
		t.Fatalf("Stop left protection active: %+v", state)
	}
	if !portFree(net.JoinHostPort("127.0.0.1", strconv.Itoa(int(k.mixedPort)))) || marker.Taken(marker.Port(k.mixedPort)) {
		t.Fatal("Stop did not release the local proxy port")
	}
}

func TestConnectionRefusals(t *testing.T) {
	e, states := openConnectionTest(t)
	e.StartConnection()
	if state := waitState(t, states); state.Error != ReasonNoServer {
		t.Errorf("a start without a server: %+v", state)
	}

	useServer(t, e, fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=none#local", freePort(t)))
	busy, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(e.mixedPort))))
	if err != nil {
		t.Fatal(err)
	}
	e.StartConnection()
	if state := waitState(t, states); state.Error != ReasonPortBusy {
		t.Errorf("a start on a taken port: %+v", state)
	}
	// Only Windows has system-wide Poros markers. Other platforms see the busy socket.
	other, err := marker.Hold(marker.Port(e.mixedPort))
	if err != nil {
		t.Fatal(err)
	}
	wantPort := ReasonPortBusy
	if windowsTun {
		wantPort = ReasonPortPoros
	}
	e.StartConnection()
	if state := waitState(t, states); state.State != ConnectionIdle || state.Error != wantPort {
		t.Errorf("a start on the port of another Poros: want %s, got %+v", wantPort, state)
	}
	other.Release()
	busy.Close()

	// Windows reports the marker before rights. A core without a compatible
	// network helper must refuse TUN before trying to open an interface.
	otherTun, err := marker.Hold(marker.Tun)
	if err != nil {
		t.Fatal(err)
	}
	withTun, _ := e.Settings()
	withTun.Tun = true
	if _, err = e.SetSettings(withTun); err != nil {
		t.Fatal(err)
	}
	wantTaken := ReasonTunUnavailable
	if windowsTun {
		wantTaken = ReasonTunTaken
	}
	e.StartConnection()
	if state := waitState(t, states); state.State != ConnectionIdle || state.Error != wantTaken {
		t.Errorf("a start with the TUN of another Poros on: want %s, got %+v", wantTaken, state)
	}
	otherTun.Release()
	withTun.Tun = false
	if _, err = e.SetSettings(withTun); err != nil {
		t.Fatal(err)
	}

	// An elevated test run must not bring a TUN up.
	if elevated() {
		t.Skip("the test runs with administrator rights, with which a TUN would come up")
	}
	settings, _ := e.Settings()
	settings.Tun = true
	if _, err = e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	wantRights := ReasonTunUnavailable
	if windowsTun {
		wantRights = ReasonNeedsElevation
	}
	e.StartConnection()
	if state := waitState(t, states); state.State != ConnectionIdle || state.Error != wantRights {
		t.Errorf("TUN without rights: want %s, got %+v", wantRights, state)
	}

	// A forged handshake takes the rights of its driver, and only for a server it can forge for.
	useServer(t, e, fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=tls&sni=t.example.com#tls", freePort(t)))
	settings, _ = e.Settings()
	settings.Tun, settings.SpoofDefault, settings.SpoofSNI = false, true, "www.example.com"
	if _, err = e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	e.StartConnection()
	if state := waitState(t, states); state.Error != ReasonSpoofNeedsElevation {
		t.Errorf("a forged handshake without rights: %+v", state)
	}
}
