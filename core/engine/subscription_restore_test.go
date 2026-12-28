package engine

import (
	"net/http"
	"testing"
	"time"
)

func TestSubscriptionAcrossBackupRestore(t *testing.T) {
	for _, tc := range []struct {
		name string
		part string
		add  bool
		fail bool
	}{
		{name: "update", part: BackupProfiles},
		{name: "failed update", part: BackupProfiles, fail: true},
		{name: "add", part: BackupProfiles, add: true},
		{name: "settings only", part: BackupSettings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, events := openTest(t, tempDir(t))
			now := time.UnixMilli(1_000_000)
			e.now = func() time.Time { return now }
			feed := feedTransport{"/sub": []byte(vless("original.example", "Original"))}
			e.client.Transport = feed
			initial, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid/sub"})
			if err != nil {
				t.Fatal(err)
			}

			// Keep both exports at the same time but make a new CheckedAt detectable.
			now = now.Add(time.Hour)
			parts := BackupParts{Parts: []string{BackupProfiles, BackupSettings}}
			file, err := e.CreateBackup(parts)
			if err != nil {
				t.Fatal(err)
			}
			if tc.fail {
				delete(feed, "/sub")
			} else {
				feed["/sub"] = []byte(vless("new.example", "New"))
			}
			restored := false
			e.client.Transport = auditTransport(func(r *http.Request) (*http.Response, error) {
				if _, err := e.RestoreBackup(BackupRestore{Text: file.Text, Parts: []string{tc.part}}); err != nil {
					t.Fatal(err)
				}
				restored = true
				*events = nil
				return feed.RoundTrip(r)
			})
			if tc.add {
				_, err = e.AddSubscription(t.Context(), AddSubscription{URL: "https://second.invalid/sub"})
			} else {
				_, err = e.UpdateSubscription(t.Context(), initial.Group.ID)
			}
			if !restored {
				t.Fatalf("the request did not reach the provider: %v", err)
			}
			if tc.part == BackupSettings {
				if err != nil {
					t.Fatal(err)
				}
				servers, err := e.Servers(ServersQuery{GroupID: initial.Group.ID})
				if err != nil {
					t.Fatal(err)
				}
				if len(servers) != 1 || servers[0].Name != "New" {
					t.Fatal("the update was not applied after restoring settings")
				}
				return
			}
			if reason(err) != ReasonSubscriptionChanged {
				t.Errorf("expected %s, got %v", ReasonSubscriptionChanged, err)
			}
			if len(*events) != 0 {
				t.Errorf("the stale request published %d events", len(*events))
			}
			after, err := e.CreateBackup(parts)
			if err != nil {
				t.Fatal(err)
			}
			if after.Text != file.Text {
				t.Fatal("the stale request changed the restored data")
			}
		})
	}
}
