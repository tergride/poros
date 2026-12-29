package engine

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"PorosCore/profile"
)

func TestCatalogChangePublishesCommittedChoice(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	remaining := vless("b.example", "B") + "\n" + vless("c.example", "C")
	feed := feedTransport{"/sub": []byte(vless("a.example", "A") + "\n" + remaining)}
	e.client.Transport = feed
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid/sub"})
	if err != nil {
		t.Fatal(err)
	}
	id := added.Group.ID
	query := ServersQuery{GroupID: id}
	before, err := e.Servers(query)
	if err != nil || len(before) != 3 {
		t.Fatalf("expected three subscription servers: %v", err)
	}
	other, err := e.AddServers(AddServers{NewGroup: "Local", Text: vless("d.example", "D")})
	if err != nil || len(other.IDs) != 1 {
		t.Fatalf("expected a fallback server: %v", err)
	}
	choose(t, e, before[0].ID)

	var seen string
	var events []string
	e.notify = func(method string, params any) {
		switch method {
		case EventGroupsChanged:
			seen = chosenServer(t, e)
		case EventServersChanged:
			if params != (ServersChanged{GroupID: id}) {
				t.Error("announced the wrong server group")
			}
		case EventSettingsChanged:
			if view, ok := params.(SettingsView); !ok || view.Server != seen {
				t.Error("settings.changed disagrees with the choice visible at groups.changed")
			}
		default:
			return
		}
		events = append(events, method)
	}
	check := func(want string, order ...string) {
		t.Helper()
		if !slices.Equal(events, order) {
			t.Fatalf("events %v, want %v", events, order)
		}
		if final := chosenServer(t, e); seen != want || final != want {
			t.Fatalf("choice at groups.changed %q, after the change %q, want %q", seen, final, want)
		}
		events = nil
	}

	delete(feed, "/sub")
	if _, err := e.UpdateSubscription(t.Context(), id); reason(err) != ReasonFetchFailed {
		t.Fatalf("expected a provider failure: %v", err)
	}
	check(before[0].ID, EventGroupsChanged)
	if groups, err := e.Groups(); err != nil || len(groups) != 2 || groups[0].Error != ReasonFetchFailed || groups[0].ErrorText == "" {
		t.Fatalf("the provider failure was not saved: %v", err)
	}
	if after, err := e.Servers(query); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("the failed refresh changed the servers: %v", err)
	}

	feed["/sub"] = []byte(vlessPath("a.example", "A", "/changed") + "\n" + remaining)
	if _, err := e.UpdateSubscription(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	check(before[0].ID, EventGroupsChanged, EventServersChanged)

	moved := []string{EventGroupsChanged, EventServersChanged, EventSettingsChanged}
	feed["/sub"] = []byte(remaining)
	if _, err := e.UpdateSubscription(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	check(before[1].ID, moved...)
	if err := e.RemoveServers(ServerIDs{IDs: []string{before[1].ID}}); err != nil {
		t.Fatal(err)
	}
	check(before[2].ID, moved...)
	if err := e.RemoveGroup(id); err != nil {
		t.Fatal(err)
	}
	check(other.IDs[0], moved...)
}

func TestCatalogChangeOnlyRewritesSelection(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	added, err := e.AddServers(AddServers{NewGroup: "Local", Text: vless("a.example", "A")})
	if err != nil {
		t.Fatal(err)
	}
	setSettings(t, e, func(s *Settings) {
		s.Server = added.IDs[0]
		s.ProxyPassword = proxySecret
	})
	otherFields := func() map[string]json.RawMessage {
		t.Helper()
		var data map[string]json.RawMessage
		if err := e.db.View(func(tx *profileTx) error {
			return json.Unmarshal(tx.raw.Bucket(bucketSettings).Get(keySettings), &data)
		}); err != nil {
			t.Fatal(err)
		}
		delete(data, "server")
		return data
	}
	before := otherFields()
	if err := e.RemoveGroup(added.Group.ID); err != nil {
		t.Fatal(err)
	}
	if chosenServer(t, e) != "" || !reflect.DeepEqual(before, otherFields()) {
		t.Fatal("repairing the choice must leave all other fields intact")
	}
}

func TestCatalogCreatesGroupWithItsServers(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	source, err := e.AddServers(AddServers{NewGroup: "Local", Text: vless("a.example", "A")})
	if err != nil {
		t.Fatal(err)
	}
	id := source.IDs[0]
	server, err := e.Server(ByID{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	choose(t, e, id)
	*events = nil
	if _, err := e.MoveServers(MoveServers{IDs: []string{id, "missing"}, NewGroup: "Invalid"}); reason(err) != ReasonNotFound {
		t.Fatalf("missing source: %v", err)
	}
	if _, err := e.MoveServers(MoveServers{NewGroup: "Empty"}); reason(err) != ReasonInvalidValue {
		t.Fatalf("empty move: %v", err)
	}
	if _, err := e.MoveServers(MoveServers{IDs: source.IDs, GroupID: source.Group.ID, NewGroup: "Other"}); reason(err) != ReasonInvalidValue {
		t.Fatalf("ambiguous move: %v", err)
	}
	if _, err := e.SaveServer(SaveServer{ID: id, NewGroup: "Other", Profile: server.Profile}); reason(err) != ReasonInvalidValue {
		t.Fatalf("a server update cannot create a group: %v", err)
	}
	if _, err := e.SaveServer(SaveServer{NewGroup: "  ", Profile: server.Profile}); reason(err) != ReasonInvalidValue {
		t.Fatalf("missing group name: %v", err)
	}
	if groups, err := e.Groups(); err != nil || len(groups) != 1 || groups[0].Servers != 1 || len(*events) != 0 {
		t.Fatalf("rejected changes modified the catalog: %v, %v", groups, err)
	}

	saved, err := e.SaveServer(SaveServer{NewGroup: " Saved ", Profile: server.Profile})
	if err != nil || saved.GroupID == source.Group.ID || saved.ID == id {
		t.Fatalf("save to a new group: %v", err)
	}
	if len(*events) != 2 || (*events)[0].method != EventGroupsChanged || (*events)[1].params != (ServersChanged{saved.GroupID}) {
		t.Fatalf("expected one catalog update for the save: %v", *events)
	}
	*events = nil
	moved, err := e.MoveServers(MoveServers{IDs: []string{id, saved.ID}, NewGroup: " Local "})
	if err != nil || !slices.Equal(moved.IDs, []string{id, saved.ID}) || chosenServer(t, e) != id {
		t.Fatalf("move should preserve the IDs and choice: %v", err)
	}
	if len(*events) != 4 || (*events)[0].method != EventGroupsChanged {
		t.Fatalf("expected one catalog update and three group changes: %v", *events)
	}
	groups, ok := (*events)[0].params.([]Group)
	if !ok || len(groups) != 3 {
		t.Fatal("expected the committed groups in the first event")
	}
	for _, group := range groups {
		switch group.ID {
		case source.Group.ID, saved.GroupID:
			if group.Servers != 0 || (group.ID == saved.GroupID && group.Name != "Saved") {
				t.Fatal("incorrect source after the move")
			}
		default:
			rows, err := e.Servers(ServersQuery{GroupID: group.ID})
			if err != nil || group.Name != "Local" || group.Servers != 2 || !slices.Equal(ids(rows), moved.IDs) {
				t.Fatal("new group missing servers at publication")
			}
		}
	}
}

func TestCatalogChangeRollsBackOnWriteFailure(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	for _, name := range []string{"one", "two"} {
		if _, err := e.AddServers(AddServers{NewGroup: name, Text: vless(name+".example", name)}); err != nil {
			t.Fatal(err)
		}
	}
	before, err := e.Servers(ServersQuery{})
	if err != nil || len(before) != 2 {
		t.Fatalf("expected two servers: %v", err)
	}
	first, second := before[0], before[1]
	choose(t, e, first.ID)
	*events = nil
	err = e.changeServers(func(s *serverStore) error {
		s.servers[first.GroupID] = []serverRecord{}
		s.edited[first.ID] = true
		// The second group cannot be encoded after the first has been written.
		s.servers[second.GroupID][0].Profile.Custom = &profile.Custom{JSON: []byte("{")}
		s.changed[first.GroupID], s.changed[second.GroupID] = true, true
		return nil
	})
	if err == nil || len(*events) != 0 || chosenServer(t, e) != first.ID {
		t.Fatalf("a failed write must preserve the choice and send no events: %v", err)
	}
	if groups, err := e.Groups(); err != nil || len(groups) != 2 || groups[0].Servers != 1 {
		t.Fatalf("a failed write changed the first group's server count: %v", err)
	}
	if after, err := e.Servers(ServersQuery{}); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("a failed write changed the servers: %v", err)
	}
}
