package engine

import (
	"testing"

	"PorosCore/internal/marker"
)

func TestQueuedStartDoesNotAdoptALaterSelection(t *testing.T) {
	e, states, servers := openRestartTest(t)
	setSettings(t, e, func(s *Settings) { s.KillSwitch, s.CheckIP = KillSwitchOff, false })
	var start ConnectionState
	func() {
		e.conn.lifecycle.Lock()
		defer e.conn.lifecycle.Unlock()
		start = callConnectionStart(t, e, nil)
		setSettings(t, e, func(s *Settings) { s.Server = servers.IDs[1] })
	}()
	if got := waitState(t, states); got.State != ConnectionIdle || got.RequestID != start.RequestID || got.Error != ReasonStartFailed {
		t.Fatalf("start used an unconfirmed selection: %+v", got)
	}
	if got, err := e.Settings(); err != nil || got.Server != servers.IDs[1] {
		t.Fatal("cancellation lost the new selection")
	}
	callConnectionStart(t, e, nil)
	if got := waitState(t, states); got.State != ConnectionRunning || got.ServerID != servers.IDs[1] {
		t.Fatalf("the next explicit start did not use the saved selection: %+v", got)
	}
}

func TestQueuedRestartPreservesTheRunningProxy(t *testing.T) {
	if !windowsTun {
		t.Skip("only Windows has a system-wide TUN marker")
	}
	held, err := marker.Hold(marker.Tun)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(held.Release)
	e, states, servers := openRestartTest(t)
	setSettings(t, e, func(s *Settings) { s.KillSwitch, s.CheckIP = KillSwitchOff, false })
	startForRestartTest(t, e, states)
	before, box := e.ConnectionState(), e.conn.box.Load()
	var start ConnectionState
	func() {
		e.conn.lifecycle.Lock()
		defer e.conn.lifecycle.Unlock()
		start = callConnectionStart(t, e, nil)
		setSettings(t, e, func(s *Settings) { s.Tun = true })
		want := ReasonTunUnavailable
		if serviceTun {
			want = ReasonTunTaken
		}
		if _, err := e.StartConnection(); reason(err) != want {
			t.Fatalf("the queued restart hid the live proxy from preflight: %v", err)
		}
	}()
	got := waitState(t, states)
	if got.State != ConnectionRunning || got.Tun || !got.RestartRequired || got.ServerID != before.ServerID ||
		got.RequestID != start.RequestID || e.conn.box.Load() != box {
		t.Fatalf("queued restart discarded the proxy: %+v", got)
	}
	if body, err := fetchThrough(e, e.latencyURL); err != nil || body != "through the server" {
		t.Fatalf("proxy stopped carrying traffic: %q, %v", body, err)
	}
	setSettings(t, e, func(s *Settings) { s.Tun = false })
	cleared := waitState(t, states)
	if cleared.RequestID != start.RequestID || cleared.RestartRequired || e.ConnectionState().RestartRequired {
		t.Fatal("the previous session lost its applied settings")
	}
	setSettings(t, e, func(s *Settings) { s.Server = servers.IDs[1] })
	target := ConnectionTarget{RequestID: start.RequestID, Server: servers.IDs[1], Preset: before.Preset}
	reply := callConnectionStart(t, e, &target)
	if reply.State != ConnectionStarting || reply.RequestID == start.RequestID {
		t.Fatalf("a new selection could not replace the retained connection: %+v", reply)
	}
	if state := waitState(t, states); state.State != ConnectionRunning || state.RequestID != reply.RequestID || state.ServerID != target.Server {
		t.Fatalf("the next selection did not connect: %+v", state)
	}
}

func TestQueuedStartYieldsToNewerCommand(t *testing.T) {
	for _, command := range []string{"apply", "cancel", "stop"} {
		t.Run(command, func(t *testing.T) {
			e, states, servers := openRestartTest(t)
			setSettings(t, e, func(s *Settings) { s.KillSwitch, s.CheckIP = KillSwitchOff, false })
			startForRestartTest(t, e, states)
			box := e.conn.box.Load()
			var last ConnectionState
			func() {
				e.conn.lifecycle.Lock()
				defer e.conn.lifecycle.Unlock()
				start := callConnectionStart(t, e, nil)
				setSettings(t, e, func(s *Settings) { s.Server = servers.IDs[1] })
				target := ConnectionTarget{RequestID: start.RequestID, Server: servers.IDs[1], Preset: "through"}
				last = callConnectionStart(t, e, &target)
				if last.RequestID == start.RequestID || last.State != ConnectionStarting {
					t.Fatalf("second start did not replace the first: %+v", last)
				}
				switch command {
				case "cancel":
					setSettings(t, e, func(s *Settings) { s.Preset = standardPreset })
				case "stop":
					var err error
					if last, err = e.StopConnection(); err != nil {
						t.Fatal(err)
					}
				}
			}()
			got := waitState(t, states)
			if got.RequestID != last.RequestID {
				t.Fatalf("stale start published its result: %+v", got)
			}
			switch command {
			case "apply":
				if got.State != ConnectionRunning || got.ServerID != servers.IDs[1] || e.conn.box.Load() == box {
					t.Fatalf("latest start did not take effect: %+v", got)
				}
			case "cancel":
				if got.State != ConnectionRunning || got.ServerID != servers.IDs[0] || !got.RestartRequired || e.conn.box.Load() != box {
					t.Fatalf("queued starts lost the original connection: %+v", got)
				}
			case "stop":
				if got.State != ConnectionIdle || e.conn.box.Load() != nil {
					t.Fatalf("stop left a queued replacement: %+v", got)
				}
			}
		})
	}
}
