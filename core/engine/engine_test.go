package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/logontask"
)

type event struct {
	method string
	params any
}

// tempDir is a temporary folder of a test, removed after it as t.TempDir does, but tried again for a few seconds.
// An antivirus that scans a file the test wrote may still hold it: Windows deletes such a file only once the last
// handle goes, and until then its folder is not empty, which t.TempDir reports as a failure at once.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "poros-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(10 * time.Second)
		for {
			err := os.RemoveAll(dir)
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("the folder of the test stays: %v", err)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	return dir
}

func openTest(t *testing.T, dir string) (*Engine, *[]event) {
	t.Helper()
	events := &[]event{}
	e, err := Open(Config{DataDir: dir, Version: "0.1.0", Notify: func(method string, params any) {
		*events = append(*events, event{method, params})
	}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { e.Close() })
	return e, events
}

func reason(err error) string {
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc.CodeFailed {
		return ""
	}
	switch data := rpcErr.Data.(type) {
	case map[string]string:
		return data["reason"]
	case RuleProblem:
		return data.Reason
	case FakeIPProblem:
		return data.Reason
	case OTPFailure:
		return data.Reason
	}
	return ""
}

func TestSettingsStartFromDefaultsAndPersist(t *testing.T) {
	dir := tempDir(t)
	e, events := openTest(t, dir)

	got, err := e.Settings()
	if err != nil || got != DefaultSettings() {
		t.Fatalf("a new folder must start from the defaults, got %+v, %v", got, err)
	}
	if got.Tun || got.SystemProxy {
		t.Fatal("TUN and System must both start off: the first Start asks")
	}

	want := DefaultSettings()
	want.Tun, want.Preset, want.Language, want.SubscriptionUpdateHours = true, "hardened", "ru", 24
	if _, err = e.SetSettings(want); err != nil {
		t.Fatalf("SetSettings: %v", err)
	}
	if len(*events) != 1 || (*events)[0].method != EventSettingsChanged || (*events)[0].params != want.view() {
		t.Fatalf("SetSettings must announce the new settings, got %+v", *events)
	}

	e.Close()
	reopened, _ := openTest(t, dir)
	if got, _ = reopened.Settings(); got != want {
		t.Fatalf("settings did not survive a restart: %+v", got)
	}
}

func TestSettingsRejectUnknownValues(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	for name, change := range map[string]func(*Settings){
		"combined modes":   func(s *Settings) { s.Tun, s.SystemProxy = true, true },
		"ui mode":          func(s *Settings) { s.UIMode = "expert" },
		"language":         func(s *Settings) { s.Language = "de" },
		"preset":           func(s *Settings) { s.Preset = "nope" },
		"negative hours":   func(s *Settings) { s.SubscriptionUpdateHours = -1 },
		"more than weekly": func(s *Settings) { s.SubscriptionUpdateHours = maxUpdateHours + 1 },
	} {
		settings := DefaultSettings()
		change(&settings)
		if _, err := e.SetSettings(settings); reason(err) == "" {
			t.Errorf("%s: expected a failed request, got %v", name, err)
		}
	}
	if len(*events) != 0 {
		t.Fatalf("a rejected change must not be announced: %+v", *events)
	}
}

func TestBuiltinPresets(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	presets, err := e.Presets()
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(presets))
	for i, p := range presets {
		ids[i] = p.ID
		if !p.Builtin || p.Name == "" {
			t.Errorf("preset %+v must be builtin and named", p)
		}
	}
	if !slices.Equal(ids, []string{"all", "hardened"}) {
		t.Fatalf("builtin presets: %v", ids)
	}
}

func TestOneEnginePerDataFolder(t *testing.T) {
	dir := tempDir(t)
	openTest(t, dir)
	started := time.Now()
	if second, err := Open(Config{DataDir: dir}); err == nil {
		second.Close()
		t.Fatal("a second engine on the same folder must not open")
	}
	if waited := time.Since(started); waited > 5*time.Second {
		t.Fatalf("the second Open waited %v instead of giving up", waited)
	}
}

func TestHandlersDecodeParamsStrictly(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	_, err := e.Handlers()[MethodSubscriptionsAdd](t.Context(), json.RawMessage(`{"link":"https://a.example"}`))
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("an unknown field must be rejected, got %v", err)
	}
}

func TestFirstRunShortcutMigration(t *testing.T) {
	dir := tempDir(t)
	e, _ := openTest(t, dir)
	if err := e.db.Update(func(tx *profileTx) error {
		return tx.raw.Bucket(bucketSettings).Put(keySettings, []byte(`{
			"onboardingDone":true,"uiMode":"advanced",
			"menuKeys":{"wizard":"F6","logs":"F7","other":"F8"}
		}`))
	}); err != nil {
		t.Fatal(err)
	}
	e.Close()
	e, _ = openTest(t, dir)
	got, err := e.Settings()
	if err != nil || !got.OnboardingDone || got.UIMode != "advanced" || got.MenuKeys.Logs != "F7" || e.Info().KillSwitchMigrated {
		t.Fatal("removing the shortcut changed other settings or repeated first run")
	}
	if err := e.db.View(func(tx *profileTx) error {
		raw := tx.raw.Bucket(bucketSettings).Get(keySettings)
		if bytes.Contains(raw, []byte(`"wizard"`)) || !bytes.Contains(raw, []byte(`"other":"F8"`)) {
			t.Error("only the obsolete shortcut should be removed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFirstRunSurvivesStaleSettings(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	settings := DefaultSettings()
	settings.OnboardingDone = true
	if _, err := e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	settings.OnboardingDone = false
	settings.UIMode = "advanced"
	updated, err := e.SetSettings(settings)
	if err != nil || !updated.OnboardingDone || updated.UIMode != "advanced" {
		t.Fatal("a stale write must apply other preferences without repeating first run")
	}
}

func TestConnectionModeMigration(t *testing.T) {
	dir := tempDir(t)
	e, _ := openTest(t, dir)
	want := DefaultSettings()
	want.Tun, want.KillSwitch, want.ProxyPassword = true, KillSwitchOff, "test-secret"
	if _, err := e.SetSettings(want); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Handlers()[MethodSettingsSet](t.Context(), json.RawMessage(`{"systemProxy":true}`)); reason(err) != ReasonInvalidValue {
		t.Fatalf("allowed a combined mode through a partial update: %v", err)
	}
	if err := e.db.Update(func(tx *profileTx) error {
		data, err := tx.get(bucketSettings, keySettings)
		if err != nil {
			return err
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(data, &fields); err != nil {
			return err
		}
		fields["systemProxy"] = json.RawMessage("true")
		fields["future"] = json.RawMessage(`{"preserve":true}`)
		data, err = json.Marshal(fields)
		if err != nil {
			return err
		}
		return tx.put(bucketSettings, keySettings, data)
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		e.Close()
		e, _ = openTest(t, dir)
		if got, err := e.Settings(); err != nil || got != want {
			t.Fatalf("migration changed the profile on open %d: %v", i, err)
		}
		if info := e.Info(); info.ConnectionModeMigrated != (i < 2) || info.KillSwitchMigrated {
			t.Fatalf("unexpected migration notice on open %d", i)
		}
		if err := e.db.View(func(tx *profileTx) error {
			data, err := tx.get(bucketSettings, keySettings)
			if !bytes.Contains(data, []byte(`"preserve":true`)) {
				t.Error("migration lost an unknown setting")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			if _, err := e.Handlers()[MethodAppAcknowledgeConnectionMode](t.Context(), nil); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestKillSwitchMigration(t *testing.T) {
	dir := tempDir(t)
	e, _ := openTest(t, dir)
	want := DefaultSettings()
	want.ProxyAuth, want.ProxyUsername, want.ProxyPassword = true, "user", "migration-test-secret"
	if _, err := e.SetSettings(want); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Update(func(tx *profileTx) error {
		bucket := tx.raw.Bucket(bucketSettings)
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(bucket.Get(keySettings), &fields); err != nil {
			return err
		}
		fields["killSwitch"] = json.RawMessage(`"always"`)
		fields["unknown"] = json.RawMessage(`{"kept":true}`)
		data, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		return bucket.Put(keySettings, data)
	}); err != nil {
		t.Fatal(err)
	}
	e.Close()
	e, _ = openTest(t, dir)
	if got, err := e.Settings(); err != nil || got != want || got.KillSwitch != KillSwitchConnected {
		t.Fatal("migration changed unrelated settings or secrets")
	}
	if err := e.db.View(func(tx *profileTx) error {
		data := tx.raw.Bucket(bucketSettings).Get(keySettings)
		if !bytes.Contains(data, []byte(`"kept":true`)) || bytes.Contains(data, []byte(want.ProxyPassword)) != (tx.fields == nil) {
			t.Error("migration lost an unknown field or changed the protection mode")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if info := e.Info(); !info.KillSwitchMigrated || info.ResumeServer != "" {
		t.Fatal("missing migration notice or an unexpected connection")
	}
	e.Close()
	e, _ = openTest(t, dir)
	if !e.Info().KillSwitchMigrated {
		t.Fatal("an unacknowledged notice was lost on restart")
	}
	if _, err := e.Handlers()[MethodAppAcknowledgeKillSwitch](t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	e.Close()
	e, _ = openTest(t, dir)
	if e.Info().KillSwitchMigrated {
		t.Fatal("the notice was shown twice")
	}
}

// Earlier versions stored rights at sign-in: the setting goes from the data, other settings keep their
// protection mode, and a task of the setting that may be there is marked for removal.
func TestRightsAtSignInGoFromStoredSettings(t *testing.T) {
	for _, previous := range []string{"true", "false", ""} {
		on := previous == "true"
		dir := tempDir(t)
		e, _ := openTest(t, dir)
		want := DefaultSettings()
		want.ProxyAuth, want.ProxyUsername, want.ProxyPassword, want.TextSize = true, "user", "secret-of-proxy", "large"
		if _, err := e.SetSettings(want); err != nil {
			t.Fatal(err)
		}
		err := e.db.Update(func(tx *profileTx) error {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(tx.raw.Bucket(bucketSettings).Get(keySettings), &fields); err != nil {
				return err
			}
			if previous != "" {
				fields["adminAutostart"] = json.RawMessage(previous)
			}
			fields["runAsAdmin"] = json.RawMessage(strconv.FormatBool(!on))
			fields["futureSetting"] = json.RawMessage("42")
			data, err := json.Marshal(fields)
			if err != nil {
				return err
			}
			return tx.raw.Bucket(bucketSettings).Put(keySettings, data)
		})
		if err != nil {
			t.Fatal(err)
		}
		e.Close()

		reopened, _ := openTest(t, dir)
		if got, err := reopened.Settings(); err != nil || got != want {
			t.Fatalf("adminAutostart %t: the settings after the migration %+v, %v", on, got, err)
		}
		err = reopened.db.View(func(tx *profileTx) error {
			data := tx.raw.Bucket(bucketSettings).Get(keySettings)
			if bytes.Contains(data, []byte("adminAutostart")) || bytes.Contains(data, []byte("runAsAdmin")) ||
				!bytes.Contains(data, []byte(`"futureSetting":42`)) || bytes.Contains(data, []byte(want.ProxyPassword)) != (tx.fields == nil) {
				t.Errorf("adminAutostart %t: migration left the old flag or changed credential protection", on)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if logontask.RemovalMarked(dir) != on {
			t.Errorf("adminAutostart %t: the task of the setting is marked for removal: %t", on, !on)
		}
	}
}
