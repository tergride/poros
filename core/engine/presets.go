package engine

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"slices"
	"strings"

	"PorosCore/config"
	"PorosCore/internal/jsonrpc"
)

//go:embed presets/*.json
var presetFiles embed.FS

// The built-in presets in the order they are shown: everything, then the hardened one.
var builtinPresetIDs = []string{"all", "hardened"}

type presetRecord struct {
	ID      string
	Builtin bool
	Preset  config.Preset
}

func builtinPresets() ([]presetRecord, error) {
	presets := make([]presetRecord, 0, len(builtinPresetIDs))
	for _, id := range builtinPresetIDs {
		data, err := presetFiles.ReadFile("presets/" + id + ".json")
		if err != nil {
			return nil, err
		}
		preset, err := config.ParsePreset(data)
		if err != nil {
			return nil, fmt.Errorf("preset %s: %w", id, err)
		}
		presets = append(presets, presetRecord{ID: id, Builtin: true, Preset: preset})
	}
	return presets, nil
}

// standardPreset gives the rules of a preset made from scratch, which has no base: all traffic through the server
// and local networks direct.
const standardPreset = "all"

// copyRecord is a user's preset as stored: its own rules in the order they are checked. BasedOn is the built-in
// preset it is a copy of, "" for one made from scratch.
type copyRecord struct {
	ID        string       `json:"id"`
	BasedOn   string       `json:"basedOn"`
	Name      string       `json:"name"`
	Advanced  bool         `json:"advanced"`
	Rules     []PresetRule `json:"rules"`
	DNS       string       `json:"dns"`
	DirectDNS string       `json:"directDns"`
	Default   string       `json:"default,omitempty"`
	AddedAt   int64        `json:"addedAt"`
}

func (r copyRecord) view() Preset {
	return Preset{ID: r.ID, Name: r.Name, BasedOn: r.BasedOn, Advanced: r.Advanced, Rules: len(r.Rules)}
}

// foundation is the built-in preset whose rules a user's preset adds to.
func (e *Engine) foundation(basedOn string) (presetRecord, bool) {
	if basedOn == "" {
		basedOn = standardPreset
	}
	return e.builtin(basedOn)
}

func (e *Engine) builtin(id string) (presetRecord, bool) {
	for _, record := range e.presets {
		if record.ID == id {
			return record, true
		}
	}
	return presetRecord{}, false
}

func (e *Engine) copies() (list []copyRecord, err error) {
	err = e.db.View(func(tx *profileTx) error {
		list, err = presetCopies(tx)
		return err
	})
	return list, err
}

func presetCopies(tx *profileTx) ([]copyRecord, error) {
	var list []copyRecord
	for key := range tx.keys(bucketPresets) {
		var record copyRecord
		if _, err := getJSON(tx, bucketPresets, key, &record); err != nil {
			return nil, err
		}
		list = append(list, record)
	}
	slices.SortStableFunc(list, func(a, b copyRecord) int { return cmp.Compare(a.AddedAt, b.AddedAt) })
	return list, nil
}

func (e *Engine) copyRecord(id string) (copyRecord, bool, error) {
	var record copyRecord
	var found bool
	err := e.db.View(func(tx *profileTx) error {
		var err error
		found, err = getJSON(tx, bucketPresets, []byte(id), &record)
		return err
	})
	return record, found, err
}

// Presets lists the built-in presets, then the user's copies in the order they were made.
func (e *Engine) Presets() (list []Preset, err error) {
	err = e.db.View(func(tx *profileTx) error {
		list, err = e.presetsTx(tx)
		return err
	})
	return list, err
}

func (e *Engine) presetsTx(tx *profileTx) ([]Preset, error) {
	copies, err := presetCopies(tx)
	if err != nil {
		return nil, err
	}
	views := make([]Preset, 0, len(e.presets)+len(copies))
	for _, record := range e.presets {
		views = append(views, Preset{ID: record.ID, Name: record.Preset.Name, Builtin: true, Rules: len(record.Preset.Rules)})
	}
	for _, record := range copies {
		views = append(views, record.view())
	}
	return views, nil
}

// preset gives the preset the connection runs with: a built-in one, or a copy put together with its base.
func (e *Engine) preset(id string) (config.Preset, bool, error) {
	var preset config.Preset
	var found bool
	err := e.db.View(func(tx *profileTx) error {
		var err error
		preset, found, err = e.presetTx(tx, id)
		return err
	})
	return preset, found, err
}

func (e *Engine) presetTx(tx *profileTx, id string) (config.Preset, bool, error) {
	if record, ok := e.builtin(id); ok {
		return record.Preset, true, nil
	}
	var record copyRecord
	found, err := getJSON(tx, bucketPresets, []byte(id), &record)
	if err != nil || !found {
		return config.Preset{}, false, err
	}
	preset, err := e.compose(record)
	return preset, err == nil, err
}

// head counts the rules of a built-in preset that come before the user's: those of DNS queries.
func head(base config.Preset) int {
	n := 0
	for n < len(base.Rules) && base.Rules[n].Action == config.ActionHijackDNS {
		n++
	}
	return n
}

// compose puts a copy together: the DNS rules of its base first, then the user's rules that are on, then the rest of
// the base. The first rule that matches decides, so the user's rules win over the base.
func (e *Engine) compose(record copyRecord) (config.Preset, error) {
	base, ok := e.foundation(record.BasedOn)
	if !ok {
		return config.Preset{}, fmt.Errorf("the copy is based on %q, which is no built-in preset", record.BasedOn)
	}
	preset := base.Preset
	preset.Name, preset.DNS = record.Name, record.DNS
	if record.Advanced {
		preset.DirectDNS = record.DirectDNS
	}
	if record.Default != "" {
		preset.DefaultOutbound = record.Default
	}
	var own []config.Rule
	for _, rule := range record.Rules {
		if !rule.Off {
			own = append(own, configRule(rule, ""))
		}
	}
	n := head(base.Preset)
	preset.Rules = slices.Concat(base.Preset.Rules[:n], own, base.Preset.Rules[n:])
	return preset, preset.Validate()
}

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

func inherited(base config.Preset) []InheritedRule {
	n := head(base)
	rules := []InheritedRule{}
	for i, rule := range base.Rules {
		inherited := InheritedRule{Name: rule.Name, Action: rule.Outbound, First: i < n}
		switch rule.Action {
		case config.ActionHijackDNS:
			inherited.Action = "dns"
		case config.ActionReject:
			inherited.Action = ActionBlock
		}
		rules = append(rules, inherited)
	}
	return rules
}

// PresetCopy gives a preset for the editor: a user's one, or a built-in one to show, with Builtin set.
func (e *Engine) PresetCopy(id string) (PresetCopy, error) {
	if base, ok := e.builtin(id); ok {
		return PresetCopy{
			ID: id, Builtin: true, Name: base.Preset.Name, Rules: []PresetRule{}, Default: base.Preset.DefaultOutbound,
			Inherited: inherited(base.Preset),
		}, nil
	}
	record, found, err := e.copyRecord(id)
	if err != nil {
		return PresetCopy{}, err
	}
	if !found {
		return PresetCopy{}, jsonrpc.Failed(ReasonNotFound, "there is no preset %q", id)
	}
	return e.editorCopy(record)
}

func (e *Engine) editorCopy(record copyRecord) (PresetCopy, error) {
	base, ok := e.foundation(record.BasedOn)
	if !ok {
		return PresetCopy{}, jsonrpc.Failed(ReasonUnknownPreset, "the copy is based on %q, which is no built-in preset", record.BasedOn)
	}
	return PresetCopy{
		ID: record.ID, BasedOn: record.BasedOn, Name: record.Name, Advanced: record.Advanced,
		Rules: nonNil(record.Rules), DNS: record.DNS, DirectDNS: record.DirectDNS,
		Default: cmp.Or(record.Default, base.Preset.DefaultOutbound), Inherited: inherited(base.Preset),
	}, nil
}

// SavePreset stores a user's preset, a new one when it has no ID. An advanced preset stays advanced.
func (e *Engine) SavePreset(c PresetCopy) (Preset, error) {
	record, err := e.checkedCopy(c)
	if err != nil {
		return Preset{}, err
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return e.storeCopy(record, rejectDuplicate)
}

// checkedCopy is a preset as it is stored, once it passes the checks that need no other preset.
func (e *Engine) checkedCopy(c PresetCopy) (copyRecord, error) {
	if c.Builtin {
		return copyRecord{}, jsonrpc.Failed(ReasonInvalidValue, "a built-in preset does not change")
	}
	record := copyRecord{
		ID: c.ID, BasedOn: c.BasedOn, Name: strings.TrimSpace(c.Name), Advanced: c.Advanced,
		DNS: strings.TrimSpace(c.DNS), DirectDNS: strings.TrimSpace(c.DirectDNS), Default: c.Default,
	}
	if record.Name == "" {
		return copyRecord{}, jsonrpc.Failed(ReasonInvalidValue, "the preset needs a name")
	}
	if !slices.Contains([]string{"", ActionProxy, ActionDirect, ActionBlock}, record.Default) {
		return copyRecord{}, jsonrpc.Failed(ReasonInvalidValue, "the default must be proxy, direct or block, not %q", record.Default)
	}
	if !record.Advanced && record.DirectDNS != "" {
		return copyRecord{}, jsonrpc.Failed(ReasonAdvancedOnly, "a simple preset has no direct DNS")
	}
	if _, ok := e.foundation(record.BasedOn); !ok {
		return copyRecord{}, jsonrpc.Failed(ReasonUnknownPreset, "there is no built-in preset %q", record.BasedOn)
	}
	rules, err := checkRules(ruleSetOf(record.Advanced, false), c.Rules)
	if err != nil {
		return copyRecord{}, err
	}
	record.Rules = rules
	if _, err := e.compose(record); err != nil {
		var rpcErr *jsonrpc.Error
		if !errors.As(err, &rpcErr) {
			err = jsonrpc.Failed(ReasonInvalidValue, "%v", err)
		}
		return copyRecord{}, err
	}
	return record, nil
}

// The caller holds writeMu through publication of the updated list.
func (e *Engine) storeCopy(record copyRecord, policy duplicateNamePolicy) (Preset, error) {
	if err := e.db.Update(func(tx *profileTx) error {
		copies, err := presetCopies(tx)
		if err != nil {
			return err
		}
		name, ok := policy.resolve(record.Name, func(name string) bool {
			return e.presetNameTaken(copies, name, record.ID)
		})
		if !ok {
			return jsonrpc.Failed(ReasonPresetNameTaken, "there is a preset named %q already", record.Name)
		}
		record.Name = name
		if record.ID == "" {
			record.ID, record.AddedAt = newID(), e.now().UnixMilli()
			if len(copies) != 0 {
				record.AddedAt = max(record.AddedAt, copies[len(copies)-1].AddedAt+1)
			}
		} else {
			i := slices.IndexFunc(copies, func(other copyRecord) bool { return other.ID == record.ID })
			if i < 0 {
				return jsonrpc.Failed(ReasonNotFound, "there is no preset %q", record.ID)
			}
			if copies[i].Advanced && !record.Advanced {
				return jsonrpc.Failed(ReasonInvalidValue, "an advanced preset does not become simple")
			}
			record.AddedAt = copies[i].AddedAt
		}
		return putJSON(tx, bucketPresets, []byte(record.ID), record)
	}); err != nil {
		return Preset{}, err
	}
	e.presetEdited(record.ID)
	e.announcePresets()
	return record.view(), nil
}

// RemovePreset deletes a user's preset; a connection that used it goes back to its base, or to the standard
// preset.
func (e *Engine) RemovePreset(id string) error {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	var before, after Settings
	err := e.db.Update(func(tx *profileTx) error {
		var record copyRecord
		if found, err := getJSON(tx, bucketPresets, []byte(id), &record); err != nil {
			return err
		} else if !found {
			return jsonrpc.Failed(ReasonNotFound, "there is no preset %q", id)
		}
		var err error
		if before, err = readSettings(tx); err != nil {
			return err
		}
		if err := tx.remove(bucketPresets, []byte(id)); err != nil {
			return err
		}
		after = before
		if before.Preset != id {
			return nil
		}
		after.Preset = cmp.Or(record.BasedOn, standardPreset)
		if err := e.validateSettingsTx(tx, after); err != nil {
			return err
		}
		return storeSelection(tx, before, after)
	})
	if err != nil {
		return err
	}
	e.presetEdited(id)
	e.announcePresets()
	if after.Preset != before.Preset {
		e.settingsChanged(before, after)
	}
	return nil
}

func (e *Engine) announcePresets() {
	if presets, err := e.Presets(); err == nil {
		e.notify(EventPresetsChanged, presets)
	}
}

func (e *Engine) presetNameTaken(copies []copyRecord, name, id string) bool {
	for _, record := range e.presets {
		if strings.EqualFold(record.Preset.Name, name) {
			return true
		}
	}
	return slices.ContainsFunc(copies, func(c copyRecord) bool { return c.ID != id && c.named(name) })
}

func (r copyRecord) named(name string) bool {
	return strings.EqualFold(strings.TrimSpace(r.Name), name)
}
