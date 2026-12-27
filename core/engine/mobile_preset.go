package engine

import (
	"strings"

	"PorosCore/internal/jsonrpc"
)

// The mobile editor changes a copy's lists, never its foundation or its
// inherited rules. Read the latter from the engine again when saving.
type MobilePresetEdit struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	DNS     string            `json:"dns"`
	Default string            `json:"default"`
	Lists   map[string]string `json:"lists"`
}

type MobilePresetView struct {
	MobilePresetEdit
	Builtin  bool `json:"builtin"`
	Advanced bool `json:"advanced"`
	Hidden   int  `json:"hidden"`
}

type MobilePresetProblem struct {
	Action string `json:"action"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type MobilePresetResult struct {
	Saved   *Preset              `json:"saved,omitempty"`
	Problem *MobilePresetProblem `json:"problem,omitempty"`
}

func mobileListKind(value string) string {
	if _, ok := ruleValue(CondIP, value); ok || strings.Count(value, ".") == 3 && strings.Trim(value, "0123456789.") == "" {
		return CondIP
	}
	return CondSuffix
}

func (e *Engine) mobilePresetSource(id string) (PresetCopy, error) {
	source, err := e.PresetCopy(id)
	if err == nil && !mobileRules(copyRecord{Rules: source.Rules, DirectDNS: source.DirectDNS, Default: source.Default}) {
		return PresetCopy{}, jsonrpc.Failed("incompatible", "unsupported Android preset")
	}
	return source, err
}

func (e *Engine) MobilePreset(id string) (MobilePresetView, error) {
	source, err := e.mobilePresetSource(id)
	if err != nil {
		return MobilePresetView{}, err
	}
	text, err := WritePresetLists(PresetRules{Rules: source.Rules, Advanced: source.Advanced})
	if err != nil {
		return MobilePresetView{}, err
	}
	delete(text.Lists, ActionWARP)
	view := MobilePresetView{
		MobilePresetEdit: MobilePresetEdit{ID: id, Name: source.Name, DNS: source.DNS, Default: source.Default, Lists: text.Lists},
		Builtin:          source.Builtin, Advanced: source.Advanced,
	}
	for _, rule := range source.Rules {
		if !inList(rule) {
			view.Hidden++
		}
	}
	if !source.Advanced {
		for action, text := range view.Lists {
			lines := strings.Split(text, "\n")
			for i, line := range lines {
				if kind, value, ok := strings.Cut(line, ":"); ok && kind == mobileListKind(value) {
					lines[i] = value
				}
			}
			view.Lists[action] = strings.Join(lines, "\n")
		}
	}
	return view, nil
}

func mobileList(text string) string {
	lines := strings.Split(text, "\n")
	for i, raw := range lines {
		value := strings.TrimSpace(raw)
		if value == "" || strings.HasPrefix(value, "#") {
			continue
		}
		if kind := mobileListKind(value); kind == CondIP || !strings.Contains(value, ":") {
			lines[i] = kind + ":" + value
		}
	}
	return strings.Join(lines, "\n")
}

func (e *Engine) SaveMobilePreset(edit MobilePresetEdit) (MobilePresetResult, error) {
	var result MobilePresetResult
	source, err := e.mobilePresetSource(edit.ID)
	if err != nil {
		return result, err
	}
	if len(edit.Lists) != 3 || edit.Default == "" || strings.TrimSpace(edit.Name) == "" {
		return result, jsonrpc.Failed(ReasonInvalidValue, "incomplete preset")
	}
	input := PresetListsInput{Advanced: source.Advanced, Rules: source.Rules, Lists: map[string]string{}}
	for _, action := range []string{ActionProxy, ActionDirect, ActionBlock} {
		text, ok := edit.Lists[action]
		if !ok {
			return result, jsonrpc.Failed(ReasonInvalidValue, "missing list")
		}
		input.Lists[action] = mobileList(text)
	}
	lists, err := ReadPresetLists(input)
	if err != nil {
		return result, err
	}
	if len(lists.Problems) != 0 {
		p := lists.Problems[0]
		result.Problem = &MobilePresetProblem{Action: p.Action, Line: p.Line, Reason: p.Reason}
		return result, nil
	}
	if !mobileRules(copyRecord{Rules: lists.Rules, DirectDNS: source.DirectDNS, Default: edit.Default}) {
		return result, jsonrpc.Failed("incompatible", "unsupported Android rule")
	}
	if source.Builtin {
		source.Builtin, source.BasedOn, source.ID = false, source.ID, ""
	}
	source.Name, source.Default, source.DNS, source.Rules = edit.Name, edit.Default, edit.DNS, lists.Rules
	saved, err := e.SavePreset(source)
	if err != nil {
		return result, err
	}
	result.Saved = &saved
	return result, nil
}
