package engine

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"PorosCore/internal/jsonrpc"
)

// The limit applies to a whole file or the uncompressed JSON of a preset link.
const maxRoutingFile = 1 << 20

// linkRule is a PresetRule as a link carries it, without the fields the rule leaves unset.
type linkRule struct {
	Name       string          `json:"name,omitempty"`
	Conditions []RuleCondition `json:"conditions"`
	Invert     bool            `json:"invert,omitempty"`
	Off        bool            `json:"off,omitempty"`
	Action     string          `json:"action"`
}

func linkRules(rules []PresetRule) []linkRule {
	out := make([]linkRule, len(rules))
	for i, r := range rules {
		out[i] = linkRule(r)
	}
	return out
}

func rulesFromLink(rules []linkRule) []PresetRule {
	out := make([]PresetRule, len(rules))
	for i, r := range rules {
		out[i] = PresetRule(r)
	}
	return out
}

// Losing an unknown rule condition could make it match more traffic.
func readRoutingJSON(data []byte, target any) bool {
	if len(data) > maxRoutingFile {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && decoder.Decode(new(struct{})) == io.EOF
}

func compactRoutingJSON(value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if len(data) > maxRoutingFile {
		return nil, jsonrpc.Failed(ReasonInvalidValue, "the file exceeds %d KB", maxRoutingFile>>10)
	}
	return data, nil
}

func routingFileText(value any) (string, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", err
	}
	if len(data) >= maxRoutingFile {
		data, err = compactRoutingJSON(value)
		if err != nil {
			return "", err
		}
	}
	if len(data) < maxRoutingFile {
		data = append(data, '\n')
	}
	return string(data), nil
}

// fileName makes a name fit for a file on every system: the characters Windows refuses become «_», and the dots and
// spaces it drops at the end go.
func fileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if name == "" {
		return "preset"
	}
	return name
}
