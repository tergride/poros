package engine

import (
	"encoding/json"
	"testing"

	"PorosCore/internal/secrets"
)

func installUnreadableSettings(t *testing.T, e *Engine) Settings {
	t.Helper()
	foreign, err := secrets.New(make([]byte, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	current, err := e.Settings()
	if err != nil {
		t.Fatal(err)
	}
	stored := sealSettings(foreign, settingsWithTestSecrets(t))
	if !secrets.Sealed(stored.ProxyPassword) || !secrets.Sealed(stored.WARPWireGuard.PrivateKey) || !secrets.Sealed(stored.WARPMASQUE.PrivateKey) {
		t.Fatal("expected three sealed credentials in the fixture")
	}
	stored.SettingsFields = current.SettingsFields
	stored.Autostart = true
	data := []byte(jsonText(t, stored))
	if err := e.db.Update(func(tx *profileTx) error {
		return tx.raw.Bucket(bucketSettings).Put(keySettings, data)
	}); err != nil {
		t.Fatal(err)
	}
	if s, err := e.Settings(); err != nil || s.ProxyPassword != "" || s.WARPWireGuard.PrivateKey != "" || s.WARPMASQUE.PrivateKey != "" {
		t.Fatalf("the local key should not open the imported credentials: %v", err)
	}
	return stored
}

func settingsOnDisk(t *testing.T, e *Engine) Settings {
	t.Helper()
	var stored Settings
	if err := e.db.View(func(tx *profileTx) error {
		return json.Unmarshal(tx.raw.Bucket(bucketSettings).Get(keySettings), &stored)
	}); err != nil {
		t.Fatal(err)
	}
	return stored
}

func TestSettingsEditsPreserveUnreadableSecrets(t *testing.T) {
	e, _ := openSecretsTest(t, tempDir(t), profileTestKeyring{})
	want := installUnreadableSettings(t, e)
	set := e.Handlers()[MethodSettingsSet]
	patch := func(text string) Settings {
		t.Helper()
		if _, err := set(t.Context(), []byte(text)); err != nil {
			t.Fatal(err)
		}
		return settingsOnDisk(t, e)
	}
	want.Language = "ru"
	if patch(`{"language":"ru"}`) != want {
		t.Fatal("changing the language touched other settings")
	}
	want.WARPWireGuard.Endpoint, want.WARPMASQUE.HTTP = "wg.example:2408", WARPHTTP2
	if patch(`{"warpWireGuard":{"endpoint":"wg.example:2408"},"warpMasque":{"http":"h2"}}`) != want {
		t.Fatal("editing WARP devices lost their credentials")
	}
	if err := e.turnOffStart(); err != nil {
		t.Fatal(err)
	}
	want.Autostart = false
	if settingsOnDisk(t, e) != want {
		t.Fatal("disabling autostart touched other settings")
	}
	want.WARPWireGuard.PrivateKey = ""
	if patch(`{"warpWireGuard":{"privateKey":""}}`) != want {
		t.Fatal("only the explicitly cleared key should be removed")
	}
	got := patch(`{"proxyPassword":"replacement"}`)
	want.ProxyPassword = got.ProxyPassword
	if !secrets.Sealed(got.ProxyPassword) || got != want {
		t.Fatal("replacing the password should seal it and leave other settings intact")
	}
	if s, err := e.Settings(); err != nil || s.ProxyPassword != "replacement" {
		t.Fatalf("the local key should open the new password: %v", err)
	}
}

func TestPartialRestorePreservesUnreadableSettingsSecrets(t *testing.T) {
	source, _ := openTest(t, tempDir(t))
	file, err := source.CreateBackup(BackupParts{Parts: []string{BackupProfiles, BackupRouting, BackupSettings}})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := openSecretsTest(t, tempDir(t), profileTestKeyring{})
	fillBackupSource(t, e)
	want := installUnreadableSettings(t, e)
	if _, err := e.RestoreBackup(BackupRestore{Text: file.Text, Parts: []string{BackupProfiles, BackupRouting}}); err != nil {
		t.Fatal(err)
	}
	want.Server, want.Preset = "", standardPreset
	if settingsOnDisk(t, e) != want {
		t.Fatal("a partial restore should only repair the missing server and preset selection")
	}
}

func TestRestoreAbortsWhenSelectedPresetUnreadable(t *testing.T) {
	source, _ := openTest(t, tempDir(t))
	file, err := source.CreateBackup(BackupParts{Parts: []string{BackupProfiles}})
	if err != nil {
		t.Fatal(err)
	}
	e, server, preset, _ := backupSource(t)
	if err := e.db.Update(func(tx *profileTx) error {
		return tx.raw.Bucket(bucketPresets).Put([]byte(preset), []byte("{"))
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RestoreBackup(BackupRestore{Text: file.Text}); err == nil {
		t.Fatal("an unreadable preset was treated as absent")
	}
	if _, found, err := e.serverProfile(server); err != nil || !found {
		t.Fatalf("the profile restore was not rolled back: %v", err)
	}
	if s, err := e.Settings(); err != nil || s.Preset != preset || s.Server != server {
		t.Fatalf("failed restore changed the selection: %v", err)
	}
}
