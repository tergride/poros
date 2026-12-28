package engine

import (
	"testing"
	"time"
)

func TestMobileSelectionPreservesStoredSettings(t *testing.T) {
	e, _ := openSecretsTest(t, tempDir(t), profileTestKeyring{})
	want := installUnreadableSettings(t, e)
	preview, err := e.PreviewMobile(t.Context(), "text", vless("a.example", "A")+"\n"+vless("b.example", "B"), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := preview.Confirm(preview.Token, false); err != nil {
		t.Fatal(err)
	}
	lib, err := e.MobileLibrary()
	if err != nil || len(lib.Servers) != 2 {
		t.Fatalf("mobile catalog: %v", err)
	}
	want.Server = lib.Servers[0].ID
	if settingsOnDisk(t, e) != want {
		t.Error("initial selection overwrote unrelated settings")
	}
	want = installUnreadableSettings(t, e)
	want.Server = lib.Servers[1].ID
	if err := e.ChooseMobile(want.Server, ""); err != nil {
		t.Fatal(err)
	}
	if settingsOnDisk(t, e) != want {
		t.Error("changing the mobile selection overwrote unrelated settings")
	}
}

func TestMobileUpdatePreviewAfterChange(t *testing.T) {
	for _, change := range []string{BackupProfiles, "configure", "refresh", BackupSettings} {
		t.Run(change, func(t *testing.T) {
			e, events := openTest(t, tempDir(t))
			// A second update can replace the servers within the same millisecond.
			e.now = func() time.Time { return time.UnixMilli(1_000_000) }
			feed := feedTransport{"/sub": []byte(vless("original.example", "Original"))}
			e.client.Transport = feed
			added, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid/sub"})
			if err != nil {
				t.Fatal(err)
			}
			id := added.Group.ID
			feed["/sub"] = []byte(vless("preview.example", "Reviewed"))
			preview, err := e.PreviewMobile(t.Context(), "update", "", "", "", id)
			if err != nil {
				t.Fatal(err)
			}
			snapshot := func() string {
				t.Helper()
				file, err := e.CreateBackup(BackupParts{Parts: []string{BackupProfiles, BackupSettings}})
				if err != nil {
					t.Fatal(err)
				}
				return file.Text
			}
			switch change {
			case BackupProfiles, BackupSettings:
				_, err = e.RestoreBackup(BackupRestore{Text: snapshot(), Parts: []string{change}})
			case "configure":
				_, err = e.ConfigureGroup(ConfigureGroup{ID: id, Settings: GroupSettings{Update: GroupUpdateNever}})
			case "refresh":
				feed["/sub"] = []byte(vless("newer.example", "Newer"))
				_, err = e.UpdateSubscription(t.Context(), id)
			}
			if err != nil {
				t.Fatal(err)
			}

			before := snapshot()
			*events = nil
			err = preview.Confirm(preview.Token, false)
			if change == BackupSettings {
				if err != nil {
					t.Fatal(err)
				}
				servers, err := e.Servers(ServersQuery{GroupID: id})
				if err != nil || len(servers) != 1 || servers[0].Name != "Reviewed" {
					t.Fatal("the reviewed update was not applied after restoring settings", err)
				}
				return
			}
			if reason(err) != "preview_expired" {
				t.Errorf("expected preview_expired, got %v", err)
			}
			if snapshot() != before || len(*events) != 0 {
				t.Fatal("confirming a stale preview changed data or published events")
			}
		})
	}
}
