package engine

import (
	"slices"
	"testing"

	"github.com/sagernet/bbolt"
)

func selectPresetCopy(t *testing.T, e *Engine) Preset {
	t.Helper()
	saved, err := e.SavePreset(PresetCopy{Name: "Local", BasedOn: "hardened"})
	if err != nil {
		t.Fatal(err)
	}
	setSettings(t, e, func(s *Settings) { s.Preset = saved.ID })
	return saved
}

func TestPresetRemovalPublishesCommittedChoice(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	saved := selectPresetCopy(t, e)
	var events []string
	e.notify = func(method string, params any) {
		events = append(events, method)
		switch method {
		case EventPresetsChanged:
			settings, err := e.Settings()
			if err != nil || settings.Preset != saved.BasedOn {
				t.Errorf("choice at presets.changed %q, want %q: %v", settings.Preset, saved.BasedOn, err)
			}
			list, ok := params.([]Preset)
			if !ok || !slices.ContainsFunc(list, func(p Preset) bool { return p.ID == settings.Preset }) ||
				slices.ContainsFunc(list, func(p Preset) bool { return p.ID == saved.ID }) {
				t.Error("expected the selected base and no removed copy in presets.changed")
			}
		case EventSettingsChanged:
			if view, ok := params.(SettingsView); !ok || view.Preset != saved.BasedOn {
				t.Error("settings.changed did not announce the copy's base")
			}
		}
	}
	if err := e.RemovePreset(saved.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(events, []string{EventPresetsChanged, EventSettingsChanged}) {
		t.Fatalf("unexpected events: %v", events)
	}
}

func TestPresetRemovalRollsBackOnSettingsReadFailure(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	saved := selectPresetCopy(t, e)
	if err := e.db.Update(func(tx *bbolt.Tx) error {
		return putJSON(tx, bucketSettings, keySettings, map[string]string{"preset": saved.ID, "logLines": "invalid"})
	}); err != nil {
		t.Fatal(err)
	}
	*events = nil
	if err := e.RemovePreset(saved.ID); err == nil || len(*events) != 0 {
		t.Errorf("unreadable settings must fail the removal without events, got %d events and %v", len(*events), err)
	}
	if kept, err := e.PresetCopy(saved.ID); err != nil || kept.BasedOn != saved.BasedOn || kept.Name != saved.Name {
		t.Fatalf("failed removal did not preserve the selected copy: %v", err)
	}
}
