package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRoutingFileRequiresOneValue(t *testing.T) {
	const preset = `{"kind":"poros-preset","v":1,"name":"Office"}`
	const endpoint = `{"kind":"poros-endpoint","v":1,"profile":{}}`
	for _, suffix := range []string{" {}", " false", " !"} {
		for _, text := range []string{preset + suffix, presetLinkPrefix + encodeLink(preset+suffix)} {
			if _, err := decodePresetText(text); reason(err) != ReasonInvalidLink {
				t.Errorf("preset with trailing %q: %v", suffix, err)
			}
		}
		if _, err := readEndpointFile(endpoint + suffix); reason(err) != ReasonInvalidLink {
			t.Errorf("endpoint with trailing %q: %v", suffix, err)
		}
	}
	if _, err := readEndpointFile(endpoint + "\n\t"); err != nil {
		t.Fatal(err)
	}
}

func TestPlainPresetLinkSizeLimit(t *testing.T) {
	prefix := `{"kind":"poros-preset","v":1,"name":"`
	const tail = `"}`
	name := strings.Repeat("x", maxRoutingFile-len(prefix)-len(tail))
	link := func(name string) string { return presetLinkPrefix + encodeLink(prefix+name+tail) }
	if _, err := decodePresetLink(link(name)); err != nil {
		t.Fatal(err)
	}
	if _, err := decodePresetLink(link(name + "x")); reason(err) != ReasonInvalidLink {
		t.Fatalf("oversized uncompressed preset: %v", err)
	}
}

func TestEndpointFileSizeLimit(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	entry := testEndpoint(t, "Office")
	data, err := json.Marshal(endpointFile{
		Kind: endpointFileKind, Version: 1, Profile: entry.Profile, Rules: linkRules(entry.Rules),
	})
	if err != nil {
		t.Fatal(err)
	}
	entry.Profile.OpenVPN.Username += strings.Repeat("x", maxRoutingFile-len(data))
	saved, err := e.SaveEndpoint(entry)
	if err != nil {
		t.Fatal(err)
	}
	request := EndpointExport{ID: saved.ID, SignIn: true}
	file, err := e.ExportEndpoint(request)
	if err != nil || len(file.Text) != maxRoutingFile {
		t.Fatalf("file size=%d, want %d: %v", len(file.Text), maxRoutingFile, err)
	}
	if _, err := e.ImportEndpoint(EndpointText{Text: file.Text}); err != nil {
		t.Fatalf("reading a file at the limit: %v", err)
	}
	entry.ID = saved.ID
	entry.Profile.OpenVPN.Username += "x"
	if _, err := e.SaveEndpoint(entry); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ExportEndpoint(request); reason(err) != ReasonInvalidValue {
		t.Fatalf("oversized export: %v", err)
	}
	request.SignIn = false
	if _, err := e.ExportEndpoint(request); err != nil {
		t.Fatalf("excluded credentials counted toward the limit: %v", err)
	}
}
