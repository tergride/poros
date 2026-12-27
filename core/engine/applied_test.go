package engine

import (
	"fmt"
	"slices"
	"testing"

	"PorosCore/profile"
)

func openRestartTest(t *testing.T) (*Engine, chan ConnectionState, ServersAdded) {
	t.Helper()
	first, _ := startTrojanServer(t)
	e, states := openConnectionTest(t)
	e.latencyURL = webPage(t)
	second := trojanTo(fmt.Sprintf("127.0.0.1:%d", freePort(t)), "Second")
	servers, err := e.AddServers(AddServers{NewGroup: "Local", Text: first + "\n" + second})
	if err != nil || len(servers.IDs) != 2 {
		t.Fatalf("adding the two servers: %v, %v", servers.IDs, err)
	}
	setSettings(t, e, func(s *Settings) { s.Server, s.Preset = servers.IDs[0], "through" })
	return e, states, servers
}

// Each save must leave the same connection running. Its last event also has to agree
// with the snapshot a newly opened window would receive, even if the save sent no event.
func startForRestartTest(t *testing.T, e *Engine, states chan ConnectionState) func(bool) {
	t.Helper()
	if _, err := e.StartConnection(); err != nil {
		t.Fatal(err)
	}
	last := waitState(t, states)
	if last.State != ConnectionRunning || last.Error != "" || last.RestartRequired {
		t.Fatalf("start: %+v", last)
	}
	server, box := last.ServerID, e.conn.box.Load()
	check := func(want bool) {
		t.Helper()
		state := e.ConnectionState()
		for len(states) > 0 {
			last = <-states
			if last.State != ConnectionRunning || last.ServerID != server {
				t.Fatalf("saving interrupted the connection: %+v", last)
			}
		}
		if state.State != ConnectionRunning || state.ServerID != server || e.conn.box.Load() != box {
			t.Fatalf("saving replaced the connection: %+v", state)
		}
		if state.RestartRequired != want || last.RestartRequired != want {
			t.Fatalf("restartRequired: snapshot %t, event %t, want %t", state.RestartRequired, last.RestartRequired, want)
		}
	}
	check(false)
	return check
}

func changeServerPort(t *testing.T, e *Engine, id string) {
	t.Helper()
	server, err := e.Server(ByID{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	server.Profile.ServerPort++
	if _, err := e.SaveServer(SaveServer{ID: id, Profile: server.Profile}); err != nil {
		t.Fatal(err)
	}
}

func TestRestartRequiredSettingsAndSelection(t *testing.T) {
	e, states, servers := openRestartTest(t)
	check := startForRestartTest(t, e, states)
	setSettings(t, e, func(s *Settings) { s.TunMTU-- })
	check(true)
	setSettings(t, e, func(s *Settings) { s.TunMTU++ })
	check(false)

	setSettings(t, e, func(s *Settings) { s.Server = servers.IDs[1] })
	check(false)
	changeServerPort(t, e, servers.IDs[1])
	check(false)
	setSettings(t, e, func(s *Settings) { s.TunMTU-- })
	check(true)
	if body, err := fetchThrough(e, e.latencyURL); err != nil || body != "through the server" {
		t.Fatalf("the original server no longer carries traffic: %q, %v", body, err)
	}
	if _, err := e.StopConnection(); err != nil {
		t.Fatal(err)
	}
	stopped := waitState(t, states)
	state := e.ConnectionState()
	if stopped.State != ConnectionIdle || stopped.RestartRequired || state.State != ConnectionIdle || state.RestartRequired {
		t.Fatalf("stop: event %+v, snapshot %+v", stopped, state)
	}
}

func TestRestartRequiredAppliedPreset(t *testing.T) {
	e, states, _ := openRestartTest(t)
	save := func(id, name string) string {
		t.Helper()
		preset, err := e.SavePreset(PresetCopy{
			ID: id, Name: name, BasedOn: "all", Rules: []PresetRule{rule(CondSuffix, name+".example", ActionBlock)},
		})
		if err != nil {
			t.Fatal(err)
		}
		return preset.ID
	}
	first, second := save("", "first"), save("", "second")
	setSettings(t, e, func(s *Settings) { s.Preset = first })
	check := startForRestartTest(t, e, states)

	setSettings(t, e, func(s *Settings) { s.Preset = second })
	check(true)
	save(second, "other")
	setSettings(t, e, func(s *Settings) { s.Preset = first })
	check(false)

	setSettings(t, e, func(s *Settings) { s.Preset = second })
	save(first, "applied")
	setSettings(t, e, func(s *Settings) { s.Preset = first })
	check(true)
	check = startForRestartTest(t, e, states)
	save(first, "updated")
	check(true)
}

func TestRestartRequiredChainLink(t *testing.T) {
	e, states, servers := openRestartTest(t)
	chain, err := e.SaveServer(SaveServer{GroupID: servers.Group.ID, Profile: chainProfile(servers.IDs...)})
	if err != nil {
		t.Fatal(err)
	}
	setSettings(t, e, func(s *Settings) { s.Server = chain.ID })
	check := startForRestartTest(t, e, states)
	changeServerPort(t, e, servers.IDs[1])
	check(true)
}

func TestRestartRequiredChainEditedDuringLogin(t *testing.T) {
	e, states := openConnectionTest(t)
	useServer(t, e, profile.PorosLink(profile.Profile{
		Type: profile.TypeOpenConnect, Name: "F5", Server: "127.0.0.1", ServerPort: 443,
		OpenConnect: &profile.OpenConnect{Flavor: "f5", SAML: true},
	}))
	hops, err := e.AddServers(AddServers{NewGroup: "Hops", Text: trojanTo("127.0.0.1:10001", "A") + "\n" +
		trojanTo("127.0.0.1:10002", "B") + "\n" + trojanTo("127.0.0.1:10003", "C")})
	if err != nil || len(hops.IDs) != 3 {
		t.Fatalf("adding three hops: %v, %v", hops.IDs, err)
	}
	a, b, c := hops.IDs[0], hops.IDs[1], hops.IDs[2]
	chain, err := e.SaveServer(SaveServer{GroupID: hops.Group.ID, Profile: chainProfile(a, b)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.StartConnection(); err != nil {
		t.Fatal(err)
	}
	waitBrowserLogin(t, states)

	// Take over the next start once the canceled one releases the lifecycle lock.
	e.conn.mu.Lock()
	e.nextRequest()
	e.setState(ConnectionState{State: ConnectionStarting})
	e.conn.mu.Unlock()
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	if state := e.ConnectionState(); state.State != ConnectionStarting || state.Login != nil || state.Error != "" {
		t.Fatalf("the canceled login overwrote the new start: %+v", state)
	}
	settings := DefaultSettings()
	settings.Server = chain.ID
	e.beginApplied(t.Context(), settings)
	plan, err := e.readConnectionPlan(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	state := e.ConnectionState()
	state.Login = &BrowserLogin{ID: "login", Gateway: "127.0.0.1"}
	e.conn.mu.Lock()
	e.setState(state)
	e.conn.mu.Unlock()
	if _, err := e.SaveServer(SaveServer{ID: chain.ID, Profile: chainProfile(a, c)}); err != nil {
		t.Fatal(err)
	}
	e.conn.mu.Lock()
	state.Login = &BrowserLogin{ID: "login", Gateway: "127.0.0.1", Opened: true}
	e.setState(state)
	state.Login = nil
	e.setState(state)
	e.conn.mu.Unlock()
	for len(states) > 0 {
		if got := <-states; got.State != ConnectionStarting || got.RestartRequired {
			t.Fatalf("unexpected state before the start completed: %+v", got)
		}
	}
	e.conn.mu.Lock()
	state.State, state.ServerID, state.Servers = ConnectionRunning, chain.ID, plan.route.ids
	e.setState(state)
	e.conn.mu.Unlock()
	for _, got := range []ConnectionState{waitState(t, states), e.ConnectionState()} {
		if got.State != ConnectionRunning || got.Login != nil || !got.RestartRequired || !slices.Equal(got.Servers, []string{chain.ID, a, b}) {
			t.Fatalf("the connection lost the route read before login or its pending edit: %+v", got)
		}
	}
}

func TestRestartRequiredEndpoints(t *testing.T) {
	office := openVPNOffice(t, "pw")
	e, states, _ := openRestartTest(t)
	useOffice(t, e, office)
	check := startForRestartTest(t, e, states)
	ids := e.ConnectionState().Endpoints
	if len(ids) != 1 {
		t.Fatalf("running endpoints: %v", ids)
	}
	entry, err := e.EndpointEntry(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	save := func(on bool) {
		t.Helper()
		entry.On = on
		if _, err := e.SaveEndpoint(entry); err != nil {
			t.Fatal(err)
		}
	}
	save(false)
	check(true)
	check = startForRestartTest(t, e, states)
	entry.Profile.Name = "Lab"
	save(false)
	check(false)
	save(true)
	check(true)
}
