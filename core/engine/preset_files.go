package engine

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"errors"
	"io"
	"slices"
	"strings"

	"PorosCore/internal/jsonrpc"
)

const (
	presetLinkPrefix = "poros://route/"
	presetLinkKind   = "poros-preset"
)

// presetLink is what a poros://route/ link carries: the copy without its ID, as JSON compressed with zlib. What is
// unset stays out, so that a preset of dozens of rules takes a few hundred characters: short enough to paste into a
// message and to read from a QR code on a picture.
type presetLink struct {
	Kind      string     `json:"kind"`
	Version   int        `json:"v"`
	BasedOn   string     `json:"based_on,omitempty"`
	Name      string     `json:"name"`
	Advanced  bool       `json:"advanced,omitempty"`
	Rules     []linkRule `json:"rules,omitempty"`
	DNS       string     `json:"dns,omitempty"`
	DirectDNS string     `json:"direct_dns,omitempty"`
	Default   string     `json:"default,omitempty"`
}

func (e *Engine) presetForExport(id string) (presetLink, error) {
	c, err := e.PresetCopy(id)
	if err != nil {
		return presetLink{}, err
	}
	if c.Builtin {
		return presetLink{}, jsonrpc.Failed(ReasonInvalidValue, "a built-in preset is in every Poros already")
	}
	return presetLink{
		Kind: presetLinkKind, Version: 1, BasedOn: c.BasedOn, Name: c.Name, Advanced: c.Advanced, Rules: linkRules(c.Rules),
		DNS: c.DNS, DirectDNS: c.DirectDNS, Default: c.Default,
	}, nil
}

func (e *Engine) ExportPreset(id string) (PresetLink, error) {
	value, err := e.presetForExport(id)
	if err != nil {
		return PresetLink{}, err
	}
	link, err := encodePresetLink(value)
	return PresetLink{Link: link}, err
}

func (e *Engine) ExportPresetFile(id string) (PresetFile, error) {
	value, err := e.presetForExport(id)
	if err != nil {
		return PresetFile{}, err
	}
	text, err := routingFileText(value)
	if err != nil {
		return PresetFile{}, err
	}
	return PresetFile{Name: fileName(value.Name) + ".json", Text: text}, nil
}

func encodePresetLink(link presetLink) (string, error) {
	data, err := compactRoutingJSON(link)
	if err != nil {
		return "", err
	}
	var packed bytes.Buffer
	w, err := zlib.NewWriterLevel(&packed, zlib.BestCompression)
	if err != nil {
		return "", err
	}
	if _, err = w.Write(data); err != nil {
		return "", err
	}
	if err = w.Close(); err != nil {
		return "", err
	}
	return presetLinkPrefix + base64.RawURLEncoding.EncodeToString(packed.Bytes()), nil
}

func unpackPresetLink(data []byte) ([]byte, error) {
	source := bytes.NewReader(data)
	r, err := zlib.NewReader(source)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	unpacked, err := io.ReadAll(io.LimitReader(r, maxRoutingFile+1))
	if err != nil {
		return nil, err
	}
	if len(unpacked) > maxRoutingFile {
		return nil, errors.New("the preset is too large")
	}
	if source.Len() != 0 {
		return nil, errors.New("unexpected data after the compressed preset")
	}
	return unpacked, nil
}

// ImportPreset makes a new copy from a link or the text of a preset file; a name that is taken gets a number:
// "Games 2".
func (e *Engine) ImportPreset(p PresetLink) (Preset, error) {
	link, err := decodePresetText(p.Link)
	if err != nil {
		return Preset{}, err
	}
	record, err := e.checkedCopy(link.copy(link.Name))
	if err != nil {
		return Preset{}, err
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return e.storeCopy(record, numberDuplicate)
}

// ReadPreset tells what an import would add, and the user's preset of the same name that it could replace instead.
func (e *Engine) ReadPreset(p PresetLink) (PresetPreview, error) {
	link, err := decodePresetText(p.Link)
	if err != nil {
		return PresetPreview{}, err
	}
	name := strings.TrimSpace(link.Name)
	preview := PresetPreview{Preset: link.copy(name)}
	copies, err := e.copies()
	if err != nil {
		return PresetPreview{}, err
	}
	preview.NewName, _ = numberDuplicate.resolve(name, func(candidate string) bool {
		return e.presetNameTaken(copies, candidate, "")
	})
	if i := slices.IndexFunc(copies, func(c copyRecord) bool { return c.named(name) }); i >= 0 {
		same, err := e.editorCopy(copies[i])
		if err != nil {
			return PresetPreview{}, err
		}
		preview.Same = &same
	}
	return preview, nil
}

// ReplacePreset saves the preset of a link or a file over the user's preset of the same name.
func (e *Engine) ReplacePreset(p PresetReplace) (Preset, error) {
	link, err := decodePresetText(p.Link)
	if err != nil {
		return Preset{}, err
	}
	name := strings.TrimSpace(link.Name)
	// Checked as an import is, by its own kind, before it takes on the kind of the old one.
	record, err := e.checkedCopy(link.copy(name))
	if err != nil {
		return Preset{}, err
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	old, found, err := e.copyRecord(p.ID)
	if err != nil {
		return Preset{}, err
	}
	// The user agreed to lose the preset of this name, not whatever has the ID by now.
	if !found || !old.named(name) {
		return Preset{}, jsonrpc.Failed(ReasonNotFound, "there is no preset %q named %q", p.ID, name)
	}
	record.ID, record.Advanced = old.ID, record.Advanced || old.Advanced
	return e.storeCopy(record, rejectDuplicate)
}

// copy is the preset a link brings, under name.
func (l presetLink) copy(name string) PresetCopy {
	return PresetCopy{
		BasedOn: l.BasedOn, Name: name, Advanced: l.Advanced, Rules: rulesFromLink(l.Rules), DNS: l.DNS,
		DirectDNS: l.DirectDNS, Default: l.Default,
	}
}

func decodePresetLink(text string) (presetLink, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(strings.ToLower(text), presetLinkPrefix) {
		return presetLink{}, jsonrpc.Failed(ReasonInvalidLink, "a preset link starts with %s", presetLinkPrefix)
	}
	encoded := strings.TrimRight(text[len(presetLinkPrefix):], "=")
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	// Plain JSON starts with «{», never the first byte of zlib: such a link reads as it is.
	if err == nil && !bytes.HasPrefix(data, []byte("{")) {
		data, err = unpackPresetLink(data)
	}
	if err != nil {
		return presetLink{}, jsonrpc.Failed(ReasonInvalidLink, "the preset link is damaged")
	}
	return readPresetJSON(data)
}

func readPresetJSON(data []byte) (presetLink, error) {
	var link presetLink
	if !readRoutingJSON(data, &link) || link.Kind != presetLinkKind || link.Version != 1 {
		return presetLink{}, jsonrpc.Failed(ReasonInvalidLink, "it holds no Poros preset")
	}
	return link, nil
}

// decodePresetText reads a poros://route/ link, or the text of a preset file, which is JSON.
func decodePresetText(text string) (presetLink, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "{") {
		return decodePresetLink(text)
	}
	if len(text) > maxRoutingFile {
		return presetLink{}, jsonrpc.Failed(ReasonInvalidLink, "the preset file is larger than %d KB", maxRoutingFile>>10)
	}
	return readPresetJSON([]byte(text))
}
