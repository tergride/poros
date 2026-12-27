package engine

import (
	"maps"
	"reflect"
	"testing"
)

func TestMobilePresetListsAndDNS(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	base, err := e.MobilePreset("hardened")
	if err != nil || !base.Builtin || len(base.Lists) != 3 || base.Default != ActionProxy {
		t.Fatal("missing preset foundation")
	}
	edit := base.MobilePresetEdit
	edit.Name = "Personal"
	edit.DNS = "tls://192.0.2.53"
	edit.Lists = map[string]string{
		ActionProxy:  "*.Example.org\n# note\nexample.org\n2001:db8::1",
		ActionBlock:  "ads.example.org",
		ActionDirect: "192.0.2.39/24\n192.0.2.5\nsuffix:192.0.2.5",
	}
	saved, err := e.SaveMobilePreset(edit)
	if err != nil || saved.Saved == nil || saved.Saved.BasedOn != "hardened" || saved.Saved.Rules != 6 {
		t.Fatal("expected a copy with normalized rules", err, saved.Problem)
	}
	id := saved.Saved.ID
	view, err := e.MobilePreset(id)
	if err != nil || view.Builtin || view.DNS != edit.DNS || view.Lists[ActionDirect] != "192.0.2.5\n192.0.2.0/24\nsuffix:192.0.2.5" {
		t.Fatalf("unexpected mobile preset: %+v, %v", view, err)
	}
	original, err := e.MobilePreset("hardened")
	if err != nil || !reflect.DeepEqual(base, original) {
		t.Fatal("builtin changed")
	}
	selected, err := e.Settings()
	if err != nil || selected.Preset == id || e.ChooseMobile("", id) != nil {
		t.Fatal("the saved copy needs an explicit selection")
	}
	p, ok, err := e.preset(id)
	if err != nil || !ok || !p.Hardened || p.DNS != edit.DNS || len(p.Rules) != 8 || p.Rules[0].Action != "hijack-dns" ||
		p.Rules[1].Action != "reject" || len(p.Rules[1].DomainSuffix) != 1 || p.Rules[1].DomainSuffix[0] != "ads.example.org" {
		t.Fatal("missing DNS or priority for narrower rule")
	}
	edit = view.MobilePresetEdit
	edit.Name = "Revised"
	edit.Default = ActionBlock
	updated, err := e.SaveMobilePreset(edit)
	if err != nil || updated.Saved == nil || updated.Saved.ID != id || updated.Saved.Rules != 6 {
		t.Fatal("could not update the copy")
	}
	if err := e.RemovePreset(id); err != nil {
		t.Fatal(err)
	}
	selected, err = e.Settings()
	if err != nil || selected.Preset != "hardened" {
		t.Fatal("did not return to the foundation")
	}
}

func TestMobilePresetRejectsPartialEdits(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	lists := map[string]string{ActionProxy: "", ActionDirect: "", ActionBlock: ""}
	saved, err := e.SaveMobilePreset(MobilePresetEdit{ID: "all", Name: "Initial", Default: ActionProxy, Lists: lists})
	if err != nil || saved.Saved == nil {
		t.Fatal("missing initial copy")
	}
	before, err := e.MobilePreset(saved.Saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		value  string
		reason string
	}{
		{"ok.example\nnot a domain", ReasonInvalidEntry},
		{"ok.example\n999.0.2.1", ReasonInvalidEntry},
		{"ok.example\nblocked.example", ReasonDuplicate},
		{"ok.example\nport:80", ReasonAdvancedOnly},
		{"ok.example\nprocessName:ignored.exe", ""},
		{"ok.example\nprocessPath:C:/ignored.exe", ""},
		{"ok.example", ""},
	} {
		edit := before.MobilePresetEdit
		edit.Name = "Wrong"
		edit.Lists = maps.Clone(lists)
		edit.Lists[ActionBlock] = test.value
		edit.Lists[ActionProxy] = "blocked.example"
		if test.value == "ok.example" {
			edit.DNS = "file:///not-dns"
		}
		result, err := e.SaveMobilePreset(edit)
		if result.Saved != nil || (test.reason == "" && err == nil) {
			t.Fatal("invalid edit accepted", test.value)
		}
		if test.reason != "" && (result.Problem == nil || result.Problem.Action != ActionBlock || result.Problem.Line != 2 || result.Problem.Reason != test.reason) {
			t.Fatalf("expected a line error for %q: %+v", test.value, result.Problem)
		}
	}
	for _, bad := range []map[string]string{nil, {ActionProxy: ""}, {ActionProxy: "", ActionBlock: "", ActionWARP: "example.org"}} {
		edit := before.MobilePresetEdit
		edit.Lists = bad
		if _, err := e.SaveMobilePreset(edit); err == nil {
			t.Fatal("accepted incomplete or unknown actions")
		}
	}
	after, err := e.MobilePreset(before.ID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("saved partial edits")
	}
	incompatible, err := e.SavePreset(PresetCopy{Name: "Desktop", Advanced: true, DirectDNS: "192.0.2.53"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.MobilePreset(incompatible.ID); err == nil {
		t.Fatal("opened an unsupported source")
	}
	edit := before.MobilePresetEdit
	edit.ID = incompatible.ID
	if _, err := e.SaveMobilePreset(edit); err == nil {
		t.Fatal("replaced an unsupported source")
	}
}

func TestMobileListsPreserveAdvancedRules(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	complex := PresetRule{Name: "Combined", Action: ActionBlock, Conditions: []RuleCondition{
		{Kind: CondSuffix, Values: []string{"example.org"}}, {Kind: CondNetwork, Values: []string{"tcp"}},
	}}
	inactive := PresetRule{Off: true, Name: "Later", Action: ActionDirect, Conditions: []RuleCondition{{Kind: CondPort, Values: []string{"8080"}}}}
	p, err := e.SavePreset(PresetCopy{Name: "Advanced", Advanced: true, Rules: []PresetRule{complex, inactive}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := e.MobilePreset(p.ID)
	if err != nil || !view.Advanced || view.Hidden != 1 || view.Lists[ActionDirect] != "port:8080" {
		t.Fatal("incorrect list view")
	}
	view.Lists[ActionProxy] = "example.test"
	result, err := e.SaveMobilePreset(view.MobilePresetEdit)
	if err != nil || result.Saved == nil {
		t.Fatal("save failed", err)
	}
	after, err := e.PresetCopy(p.ID)
	if err != nil || len(after.Rules) != 3 || !reflect.DeepEqual(complex, after.Rules[0]) || !reflect.DeepEqual(inactive, after.Rules[1]) {
		t.Fatal("lost rules or metadata")
	}
}
