package engine

import (
	"reflect"
	"testing"

	"PorosCore/internal/marker"
)

func TestInterfaceChangeFollowsTheObservedSession(t *testing.T) {
	e, states, servers := openRestartTest(t)
	setSettings(t, e, func(s *Settings) { s.KillSwitch, s.CheckIP = KillSwitchOff, false })
	check := startForRestartTest(t, e, states)
	first := e.conn.box.Load()
	generation := e.latency.network.Add(1)
	markBound := func() {
		e.conn.lifecycle.Lock()
		e.conn.running.iface = "old"
		e.conn.lifecycle.Unlock()
	}
	markBound()
	setSettings(t, e, func(s *Settings) { s.Server = servers.IDs[1] })
	e.refreshInterface(generation, "new", first)
	check(false)
	setSettings(t, e, func(s *Settings) { s.Server, s.Preset = servers.IDs[0], standardPreset })
	e.refreshInterface(generation, "new", first)
	check(true)
	setSettings(t, e, func(s *Settings) { s.Preset = "through" })
	check(false)
	setSettings(t, e, func(s *Settings) { s.SpoofSNI = "changed.example.com" })
	e.refreshInterface(generation, "new", first)
	check(true)
	setSettings(t, e, func(s *Settings) { s.SpoofSNI = "" })
	check(false)
	before := e.ConnectionState()
	e.refreshInterface(generation-1, "new", first)
	e.refreshInterface(generation, "old", first)
	if got := e.ConnectionState(); !reflect.DeepEqual(got, before) {
		t.Fatal("an outdated or unchanged interface restarted the connection")
	}
	e.refreshInterface(generation, "new", first)
	current := waitState(t, states)
	if current.State != ConnectionRunning || current.RequestID != before.RequestID+1 || e.conn.box.Load() == first {
		t.Fatalf("the observed connection did not rebind: %+v", current)
	}
	markBound()
	e.refreshInterface(generation, "new", first)
	if got := e.ConnectionState(); !reflect.DeepEqual(got, current) {
		t.Fatal("a delayed interface notification replaced a newer session")
	}
	if _, err := e.StopConnection(); err != nil {
		t.Fatal(err)
	}
	if state := waitState(t, states); state.State != ConnectionIdle {
		t.Fatalf("stop: %+v", state)
	}
	e.refreshInterface(generation, "another", first)
	if e.ConnectionState().State != ConnectionIdle {
		t.Fatal("an interface notification reversed Stop")
	}
}

func TestConcurrentTunRequestsShareOneReservation(t *testing.T) {
	if !windowsTun {
		t.Skip("only Windows has a system-wide TUN marker")
	}
	type result struct {
		port uint16
		held marks
		err  error
	}
	start := make(chan struct{})
	requests := make(chan result, 2)
	for _, port := range []uint16{2090, 2091} {
		go func() {
			<-start
			held, err := holdMarks(port, true)
			requests <- result{port, held, err}
		}()
	}
	close(start)
	owner, other := <-requests, <-requests
	if owner.err != nil {
		owner, other = other, owner
	}
	t.Cleanup(owner.held.release)
	t.Cleanup(other.held.release)
	busy, ok := other.err.(connError)
	if owner.err != nil || !ok || busy.reason != ReasonTunTaken {
		t.Fatalf("expected one TUN owner and one busy result, got %v and %v", owner.err, other.err)
	}

	// Refusing the TUN must leave the other user's local port available.
	proxy, err := holdMarks(other.port, false)
	if err != nil {
		t.Fatalf("the other proxy could not reserve its port: %v", err)
	}
	proxy.release()
	owner.held.release()
	next, err := holdMarks(other.port, true)
	if err != nil {
		t.Fatalf("TUN still busy after its owner disconnected: %v", err)
	}
	next.release()
}

func TestConnectionPreflightKeepsProxy(t *testing.T) {
	if !windowsTun {
		t.Skip("only Windows has a system-wide TUN marker")
	}
	// Even with service support, this test binary is outside the protected installation.
	reasons := []string{ReasonTunUnavailable, ReasonNoServer}
	if serviceTun {
		reasons = append(reasons, ReasonTunTaken)
	}
	for _, want := range reasons {
		t.Run(want, func(t *testing.T) {
			// Register first so the marker outlives the engine even if a start unexpectedly proceeds.
			if want != ReasonTunUnavailable {
				held, err := marker.Hold(marker.Tun)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(held.Release)
			}
			e, states, servers := openRestartTest(t)
			setSettings(t, e, func(s *Settings) { s.KillSwitch, s.CheckIP = KillSwitchOff, false })
			check := startForRestartTest(t, e, states)
			target := ConnectionTarget{RequestID: e.ConnectionState().RequestID, Server: servers.IDs[0], Preset: "through", Tun: true}
			if want == ReasonNoServer {
				target.Server = ""
			}
			setSettings(t, e, func(s *Settings) { s.Server, s.Tun = target.Server, true })
			check(true)
			before := e.ConnectionState()
			unchanged := func() {
				t.Helper()
				check(true)
				if got := e.ConnectionState(); !reflect.DeepEqual(got, before) {
					t.Fatalf("preflight changed the running proxy: before %+v, after %+v", before, got)
				}
			}

			if serviceTun && want == ReasonTunTaken {
				if _, err := e.networkHelper(t.Context(), NetworkAction{Action: "check"}); reason(err) != want {
					t.Fatalf("helper check: want %s, got %v", want, err)
				}
				unchanged()
			}
			stale := target
			stale.RequestID--
			if got, err := e.requestConnection(ConnectionStart{Target: &stale}); err != nil || !reflect.DeepEqual(got, before) {
				t.Fatalf("stale target reached preflight: %+v, %v", got, err)
			}
			unchanged()
			if _, err := e.StartConnection(); reason(err) != want {
				t.Fatalf("explicit start: want %s, got %v", want, err)
			}
			unchanged()
			if _, err := e.requestConnection(ConnectionStart{Target: &target}); reason(err) != want {
				t.Fatalf("targeted start: want %s, got %v", want, err)
			}
			unchanged()
			e.conn.lifecycle.Lock()
			e.conn.running.iface = "old"
			e.conn.lifecycle.Unlock()
			e.refreshInterface(e.latency.network.Add(1), "new", e.conn.box.Load())
			unchanged()
			if saved, err := e.Settings(); err != nil || !target.matches(saved) {
				t.Fatalf("preflight lost the saved selection: %v", err)
			}
			if body, err := fetchThrough(e, e.latencyURL); err != nil || body != "through the server" {
				t.Fatalf("the old proxy stopped carrying traffic: %q, %v", body, err)
			}
		})
	}
}
