package engine

import (
	"net/http"
	"slices"
	"testing"
)

func TestAddSubscriptionSelectIfEmpty(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	e.client.Transport = feedTransport{"/sub": []byte(vless("a.example", "A") + "\n" + vless("b.example", "B"))}
	var seen string
	var events []string
	e.notify = func(method string, params any) {
		switch method {
		case EventGroupsChanged:
			seen = chosenServer(t, e)
		case EventServersChanged:
		case EventSettingsChanged:
			if view, ok := params.(SettingsView); !ok || view.Server != seen {
				t.Error("settings disagree with the choice visible at groups.changed")
			}
		default:
			return
		}
		events = append(events, method)
	}

	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid/sub", SelectIfEmpty: true})
	if err != nil {
		t.Fatal(err)
	}
	servers, err := e.Servers(ServersQuery{GroupID: added.Group.ID})
	if err != nil || len(servers) != 2 {
		t.Fatalf("expected two servers: %v", err)
	}
	if seen != servers[0].ID || chosenServer(t, e) != seen {
		t.Fatal("the first catalog event could not see the selected server")
	}
	if !slices.Equal(events, []string{EventGroupsChanged, EventServersChanged, EventSettingsChanged}) {
		t.Fatalf("unexpected event order: %v", events)
	}
}

func TestAddSubscriptionPreservesConcurrentChoice(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	local, err := e.AddServers(AddServers{NewGroup: "Local", Text: vless("local.example", "Local")})
	if err != nil || len(local.IDs) != 1 {
		t.Fatalf("add local server: %v", err)
	}
	choose(t, e, "")
	feed := feedTransport{"/sub": []byte(vless("a.example", "A"))}
	e.client.Transport = auditTransport(func(r *http.Request) (*http.Response, error) {
		choose(t, e, local.IDs[0])
		*events = nil
		return feed.RoundTrip(r)
	})
	if _, err = e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid/sub", SelectIfEmpty: true}); err != nil {
		t.Fatal(err)
	}
	if chosenServer(t, e) != local.IDs[0] || len(*events) != 2 {
		t.Fatal("adding the subscription replaced a selection made during download")
	}
}

func TestAddSubscriptionRollsBackOnSelectionError(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	feed := feedTransport{"/sub": []byte(vless("a.example", "A"))}
	e.client.Transport = auditTransport(func(r *http.Request) (*http.Response, error) {
		if err := e.db.Update(func(tx *profileTx) error {
			return putJSON(tx, bucketSettings, keySettings, map[string]string{"logLines": "invalid"})
		}); err != nil {
			t.Fatal(err)
		}
		return feed.RoundTrip(r)
	})
	if _, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid/sub", SelectIfEmpty: true}); err == nil {
		t.Fatal("committed subscription with unreadable settings")
	}
	if groups, err := e.Groups(); err != nil || len(groups) != 0 || len(*events) != 0 {
		t.Fatalf("failed selection left a group or published events: %v", err)
	}
}
