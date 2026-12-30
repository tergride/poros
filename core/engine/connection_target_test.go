package engine

import (
	"encoding/json"
	"reflect"
	"testing"

	"PorosCore/profile"
)

func callConnectionStart(t *testing.T, e *Engine, target *ConnectionTarget) ConnectionState {
	t.Helper()
	var raw json.RawMessage
	if target != nil {
		var err error
		raw, err = json.Marshal(ConnectionStart{Target: target})
		if err != nil {
			t.Fatal(err)
		}
	}
	result, err := e.Handlers()[MethodConnectionStart](t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return result.(ConnectionState)
}

func TestConnectionStartTarget(t *testing.T) {
	e, states, servers := openRestartTest(t)
	a, b := servers.IDs[0], servers.IDs[1]
	first := callConnectionStart(t, e, nil)
	running := waitState(t, states)
	if first.State != ConnectionStarting || first.RequestID == 0 || running.RequestID != first.RequestID ||
		running.State != ConnectionRunning || running.ServerID != a {
		t.Fatalf("initial start: %+v, %+v", first, running)
	}
	ignored := func(target ConnectionTarget) {
		t.Helper()
		before, box := e.ConnectionState(), e.conn.box.Load()
		got := callConnectionStart(t, e, &target)
		if !reflect.DeepEqual(got, before) || !reflect.DeepEqual(e.ConnectionState(), before) || e.conn.box.Load() != box {
			t.Fatalf("target %+v changed the session: before %+v, reply %+v", target, before, got)
		}
	}
	toB := ConnectionTarget{RequestID: first.RequestID, Server: b, Preset: running.Preset}
	setSettings(t, e, func(s *Settings) { s.Server = b })
	ignored(ConnectionTarget{RequestID: first.RequestID, Server: b, Preset: "all"})
	ignored(ConnectionTarget{RequestID: first.RequestID, Server: b, Preset: running.Preset, Tun: true})
	ignored(ConnectionTarget{RequestID: first.RequestID, Server: b, Preset: running.Preset, SystemProxy: true})

	// Both calls arrive after the selection has already returned to A.
	setSettings(t, e, func(s *Settings) { s.Server = a })
	toA := ConnectionTarget{RequestID: first.RequestID, Server: a, Preset: running.Preset}
	ignored(toB)
	ignored(toA)

	setSettings(t, e, func(s *Settings) { s.Server = b })
	second := callConnectionStart(t, e, &toB)
	if second.State != ConnectionStarting || second.RequestID == first.RequestID {
		t.Fatalf("switch to B: %+v", second)
	}
	if got := waitState(t, states); got.State != ConnectionRunning || got.ServerID != b || got.RequestID != second.RequestID {
		t.Fatalf("running B: %+v", got)
	}
	setSettings(t, e, func(s *Settings) { s.Server = a })
	ignored(toA)
	toA.RequestID = second.RequestID
	stop, err := e.StopConnection()
	if err != nil || stop.RequestID == second.RequestID {
		t.Fatalf("stop: %+v, %v", stop, err)
	}
	if got := waitState(t, states); got.State != ConnectionIdle || got.RequestID != stop.RequestID {
		t.Fatalf("stopped: %+v", got)
	}
	ignored(toA)
	toA.RequestID = stop.RequestID
	ignored(toA)
}

func TestConnectionStartTargetAfterLogin(t *testing.T) {
	e, states, servers := openRestartTest(t)
	f5, err := e.SaveServer(SaveServer{GroupID: servers.Group.ID, Profile: profile.Profile{
		Type: profile.TypeOpenConnect, Name: "F5", Server: "127.0.0.1", ServerPort: 443,
		OpenConnect: &profile.OpenConnect{Flavor: "f5", SAML: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	setSettings(t, e, func(s *Settings) { s.Server = f5.ID })
	start := callConnectionStart(t, e, nil)
	login := waitBrowserLogin(t, states)
	same := ConnectionTarget{RequestID: start.RequestID, Server: f5.ID, Preset: "through"}
	if got := callConnectionStart(t, e, &same); got.RequestID != start.RequestID || got.Login == nil || got.Login.ID != login.ID {
		t.Fatalf("duplicate start replaced the pending login: %+v", got)
	}
	target := ConnectionTarget{RequestID: start.RequestID, Server: servers.IDs[0], Preset: "through"}
	setSettings(t, e, func(s *Settings) { s.Server = target.Server })
	if got := waitState(t, states); got.State != ConnectionIdle || got.Error != ReasonLoginCancelled || got.RequestID != start.RequestID {
		t.Fatalf("canceled login: %+v", got)
	}
	next := callConnectionStart(t, e, &target)
	if next.State != ConnectionStarting || next.RequestID == start.RequestID {
		t.Fatalf("start after canceled login: %+v", next)
	}
	if got := waitState(t, states); got.State != ConnectionRunning || got.ServerID != target.Server || got.RequestID != next.RequestID {
		t.Fatalf("replacement connection: %+v", got)
	}
}
