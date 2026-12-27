package engine

import (
	"slices"
	"testing"
)

func checkBackupSensitivity(t *testing.T, e *Engine, want ...string) {
	t.Helper()
	got, err := e.BackupSensitiveParts()
	if err != nil || got == nil || !slices.Equal(got, want) {
		t.Fatalf("sensitive parts: got %v, %v, want %v", got, err, want)
	}
	for _, part := range backupParts {
		file, err := e.CreateBackup(BackupParts{Parts: []string{part}, RequireNoSecrets: true})
		if slices.Contains(want, part) {
			if reason(err) != ReasonBackupChanged || file != (BackupFile{}) {
				t.Fatalf("expected refusal for %s, got %v", part, err)
			}
		} else if err != nil || file.Text == "" {
			t.Fatalf("expected plaintext for %s, got %v", part, err)
		}
	}
}

func TestBackupSensitiveParts(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	if _, err := e.AddGroup(AddGroup{Name: "Empty"}); err != nil {
		t.Fatal(err)
	}
	checkBackupSensitivity(t, e)
	group := groupRecord{ID: newID(), Kind: GroupSubscription, URL: "https://example.org/subscription"}
	if err := e.storeGroup(group, []serverRecord{}); err != nil {
		t.Fatal(err)
	}
	checkBackupSensitivity(t, e, BackupProfiles)

	source, _, _, code := backupSource(t)
	checkBackupSensitivity(t, source, BackupProfiles, BackupOTP)
	endpoint, err := source.SaveEndpoint(testEndpoint(t, "Disabled"))
	if err != nil {
		t.Fatal(err)
	}
	setSettings(t, source, func(s *Settings) { s.ProxyPassword = proxySecret })
	checkBackupSensitivity(t, source, BackupProfiles, BackupRouting, BackupSettings, BackupOTP)
	if err := source.RemoveEndpoint(endpoint.ID); err != nil {
		t.Fatal(err)
	}
	if err := source.RemoveOTP(code); err != nil {
		t.Fatal(err)
	}
	checkBackupSensitivity(t, source, BackupProfiles, BackupSettings)
}

func TestBackupRechecksSelectedSnapshot(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	checkBackupSensitivity(t, e)
	p := BackupParts{Parts: []string{BackupSettings}, RequireNoSecrets: true}
	setSettings(t, e, func(s *Settings) { s.ProxyPassword = proxySecret })
	if file, err := e.CreateBackup(p); reason(err) != ReasonBackupChanged || file != (BackupFile{}) {
		t.Fatalf("a password added after preview should prevent plaintext export: %v", err)
	}
	p.Password = "test password"
	file, err := e.CreateBackup(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.InspectBackup(BackupText{Text: file.Text}); reason(err) != ReasonBackupPassword {
		t.Fatalf("expected a sealed backup: %v", err)
	}
}

func TestBackupChecksServersDespiteStaleCount(t *testing.T) {
	e, _, _, _ := backupSource(t)
	groups, err := e.groups()
	if err != nil || len(groups) != 1 {
		t.Fatalf("expected one manual group: %v", err)
	}
	groups[0].Servers = 0
	if err := e.storeGroup(groups[0], nil); err != nil {
		t.Fatal(err)
	}
	checkBackupSensitivity(t, e, BackupProfiles, BackupOTP)
}

func TestBackupSensitiveSettings(t *testing.T) {
	for name, settings := range map[string]Settings{
		"WireGuard off": {WARPWireGuard: WARPDevice{PrivateKey: warpKey}},
		"MASQUE off":    {WARPMASQUE: WARPDevice{PrivateKey: "test key"}},
		"custom DNS":    {SettingsFields: SettingsFields{DNSObject: `{"servers":[{"type":"https","headers":{"Authorization":"test"}}]}`}},
		"latency":       {SettingsFields: SettingsFields{LatencyURL: "https://test:pw@example.org/"}},
		"speed":         {SettingsFields: SettingsFields{SpeedTestURL: "https://test:pw@example.org/"}},
	} {
		if !sensitiveSettings(&settings) {
			t.Errorf("no warning for %s", name)
		}
	}
}
