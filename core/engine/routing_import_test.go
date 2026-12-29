package engine

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
)

func TestConcurrentRoutingImports(t *testing.T) {
	e, err := Open(Config{DataDir: tempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	preset, err := json.Marshal(presetLink{Kind: presetLinkKind, Version: 1, Name: " Office "})
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := json.Marshal(endpointFile{
		Kind: endpointFileKind, Version: 1, Profile: testEndpoint(t, " Office ").Profile,
	})
	if err != nil {
		t.Fatal(err)
	}

	check := func(t *testing.T, importOne func() (string, error)) {
		t.Helper()
		want := []string{"Office", "Office 2", "Office 3", "Office 4", "Office 5", "Office 6"}
		names := make([]string, len(want))
		start := make(chan struct{})
		var group sync.WaitGroup
		for i := range names {
			group.Go(func() {
				<-start
				name, err := importOne()
				if err != nil {
					t.Errorf("import %d: %v", i, err)
				}
				names[i] = name
			})
		}
		close(start)
		group.Wait()
		slices.Sort(names)
		if !slices.Equal(names, want) {
			t.Errorf("imported names = %q, want %q", names, want)
		}
	}
	t.Run("presets", func(t *testing.T) {
		check(t, func() (string, error) {
			p, err := e.ImportPreset(PresetLink{Link: string(preset)})
			return p.Name, err
		})
	})
	t.Run("endpoints", func(t *testing.T) {
		check(t, func() (string, error) {
			p, err := e.ImportEndpoint(EndpointText{Text: string(endpoint)})
			return p.Name, err
		})
	})
}
