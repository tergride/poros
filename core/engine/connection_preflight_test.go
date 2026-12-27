package engine

import (
	"reflect"
	"testing"

	"PorosCore/internal/marker"
)

func TestConnectionPreflightKeepsProxy(t *testing.T) {
	if !windowsTun {
		t.Skip("only Windows has a system-wide TUN marker")
	}
	for _, want := range []string{ReasonTunTaken, ReasonNoServer} {
		t.Run(want, func(t *testing.T) {
			// Register first so the marker outlives the engine even if a start unexpectedly proceeds.
			held, err := marker.Hold(marker.Tun)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(held.Release)
			e, states, servers := openRestartTest(t)
			setSettings(t, e, func(s *Settings) { s.KillSwitch, s.CheckIP = KillSwitchOff, false })
			check := startForRestartTest(t, e, states)
			target := ConnectionTarget{RequestID: e.ConnectionState().RequestID, Server: servers.IDs[1], Preset: "through", Tun: true}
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
			if saved, err := e.Settings(); err != nil || !target.matches(saved) {
				t.Fatalf("preflight lost the saved selection: %v", err)
			}
			if body, err := fetchThrough(e, e.latencyURL); err != nil || body != "through the server" {
				t.Fatalf("the old proxy stopped carrying traffic: %q, %v", body, err)
			}
		})
	}
}
