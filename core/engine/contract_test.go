package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestAPIHandlers(t *testing.T) {
	constants := apiConstants(t, "Method")
	e := &Engine{}
	handlers, shell, methods := e.Handlers(), e.shellHandlers(), contractMethods()
	for value, name := range constants {
		if handlers[value] == nil {
			t.Errorf("%s (%s) has no handler", name, value)
		}
		if _, ok := methods[value]; !ok {
			t.Errorf("%s (%s) is missing from contractMethods", name, value)
		}
		if strings.HasPrefix(value, "vpn.browser") && shell[value] == nil {
			t.Errorf("%s (%s) must be restricted to the shell", name, value)
		}
	}
	for method := range handlers {
		if constants[method] == "" {
			t.Errorf("Handlers contains %q, which is missing from api.go", method)
		}
	}
	for method := range methods {
		if constants[method] == "" {
			t.Errorf("contractMethods contains %q, which is missing from api.go", method)
		}
	}
	internal := []string{MethodAppElevation, MethodAppHandOver, MethodBrowserLogin, MethodBrowserResult, MethodUpdatesInstall, MethodUpdatesCancelInstall}
	for _, method := range internal {
		if shell[method] == nil {
			t.Errorf("shellHandlers is missing %q", method)
		}
	}
	for method := range shell {
		if !slices.Contains(internal, method) {
			t.Errorf("unexpected shell-only method %q", method)
		}
	}
}

func TestAPIGeneratedConstants(t *testing.T) {
	src := filepath.Join("..", "..", "src")
	if _, err := os.Stat(src); os.IsNotExist(err) {
		t.Skip("the frontend source tree is absent, cannot compare api.go with core-types.ts")
	}
	data, err := os.ReadFile(filepath.Join(src, "platform", "core-types.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, prefix := range []string{"Method", "Event", "Reason"} {
		want := map[string]string{}
		for value, name := range apiConstants(t, prefix) {
			want[name] = value
		}
		for line := range strings.Lines(source) {
			decl, ok := strings.CutPrefix(strings.TrimSpace(line), "export const ")
			if !ok || !strings.HasPrefix(decl, prefix) {
				continue
			}
			name, literal, _ := strings.Cut(decl, " = ")
			expected, ok := want[name]
			if !ok {
				t.Errorf("core-types.ts: unexpected or repeated export %s", name)
				continue
			}
			value, err := strconv.Unquote(strings.TrimSuffix(literal, ";"))
			if err != nil || value != expected {
				t.Errorf("core-types.ts: %s = %s, api.go declares %q", name, literal, expected)
			}
			delete(want, name)
		}
		for name, value := range want {
			t.Errorf("core-types.ts: missing %s = %q", name, value)
		}
	}
	if t.Failed() {
		t.Log("run go tool tygo generate in core to refresh the TypeScript contract")
	}
}
