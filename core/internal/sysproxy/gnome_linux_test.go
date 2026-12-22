//go:build linux && !android

package sysproxy

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeGNOME struct {
	gnome
	values         desktopSettings
	unavailable    bool
	failAfterWrite bool
}

// A private bus and dconf profile keep this test away from the desktop session.
func TestGNOMEPrivateSession(t *testing.T) {
	const child = "POROS_TEST_PRIVATE_BUS"
	if os.Getenv(child) != "1" {
		for _, name := range []string{"dbus-run-session", "gsettings", "dconf"} {
			if _, err := exec.LookPath(name); err != nil {
				t.Skip("GNOME integration tools unavailable")
			}
		}
		dir := t.TempDir()
		runtimeDir := filepath.Join(dir, "run")
		if err := os.Mkdir(runtimeDir, 0700); err != nil {
			t.Fatal(err)
		}
		profile := filepath.Join(dir, "test.profile")
		// The database name is also a D-Bus object path component.
		if err := os.WriteFile(profile, []byte("user-db:poros_test\n"), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "dbus-run-session", "--", os.Args[0], "-test.run=^TestGNOMEPrivateSession$", "-test.timeout=30s")
		cmd.Env = []string{child + "=1", "PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_CURRENT_DESKTOP=ubuntu:GNOME",
			"XDG_CONFIG_HOME=" + dir, "XDG_RUNTIME_DIR=" + runtimeDir, "DCONF_PROFILE=" + profile}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("private session: %v\n%s", err, out)
		}
		return
	}
	if os.Getenv("DCONF_PROFILE") != filepath.Join(os.Getenv("HOME"), "test.profile") ||
		os.Getenv("XDG_CONFIG_HOME") != os.Getenv("HOME") || os.Getenv("XDG_RUNTIME_DIR") != filepath.Join(os.Getenv("HOME"), "run") {
		t.Fatal("expected a private desktop session")
	}
	g := gnome{}
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/gsettings", args...).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	run("set", gnomeProxy, "mode", "'auto'")
	run("set", gnomeProxy, "autoconfig-url", "'https://example.invalid/proxy.pac'")
	run("set", gnomeProxy, "ignore-hosts", "['localhost', 'example.invalid']")
	pac := run("get", gnomeProxy, "autoconfig-url")
	bypass := run("get", gnomeProxy, "ignore-hosts")
	previous, err := g.read()
	if err != nil || previous[gnomeProxy]["mode"] != "'auto'" {
		t.Fatalf("expected automatic mode: %v", err)
	}
	path := filepath.Join(t.TempDir(), "system-proxy.json")
	p := New(path)
	if err := p.Apply("127.0.0.1", 2080); err != nil {
		t.Fatal(err)
	}
	if err := New(path).Recover(); err != nil {
		t.Fatal(err)
	}
	after, err := g.read()
	if err != nil || !maps.Equal(previous[gnomeProxy], after[gnomeProxy]) ||
		run("get", gnomeProxy, "autoconfig-url") != pac || run("get", gnomeProxy, "ignore-hosts") != bypass {
		t.Fatalf("GNOME did not restore the original settings: %v", err)
	}
}

func (f *fakeGNOME) read() (map[string]desktopSettings, error) {
	if f.unavailable {
		return nil, errors.New("no session")
	}
	return map[string]desktopSettings{gnomeProxy: maps.Clone(f.values)}, nil
}

func (f *fakeGNOME) write(changes map[string]desktopChange) error {
	change, ok := changes[gnomeProxy]
	if !ok || !maps.Equal(f.values, change.Before) {
		return errors.New("changed outside Poros")
	}
	f.values = maps.Clone(change.After)
	if f.failAfterWrite {
		f.failAfterWrite = false
		return errors.New("could not confirm changes")
	}
	return nil
}

func TestGNOMEProxyRecovery(t *testing.T) {
	g := &fakeGNOME{}
	prior := g.target(3128)
	prior["mode"] = "'auto'"
	prior["http.host"] = "'office.example'"
	prior["http.use-authentication"] = "true"
	g.values = maps.Clone(prior)
	path := filepath.Join(t.TempDir(), "system-proxy.json")
	open := func() *Proxy {
		p := newProxy(path, nil)
		p.desktop = g
		return p
	}
	p := open()
	for _, port := range []uint16{2080, 2081} {
		if err := p.Apply("127.0.0.1", port); err != nil || !maps.Equal(g.values, g.target(port)) {
			t.Fatalf("apply: %v", err)
		}
	}
	g.unavailable = true
	if err := open().Recover(); err == nil {
		t.Fatal("lost recovery state when the session was unavailable")
	}
	g.unavailable = false
	if err := open().Recover(); err != nil || !maps.Equal(g.values, prior) {
		t.Fatalf("recover previous settings after port change: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("recovery file still present")
	}
	p = open()
	g.failAfterWrite = true
	if err := p.Apply("127.0.0.1", 2080); err == nil || !maps.Equal(g.values, prior) || p.Active() {
		t.Fatal("failed write did not roll back")
	}
	if err := p.Apply("127.0.0.1", 2080); err != nil {
		t.Fatal(err)
	}
	g.values["https.host"] = "'other.example'"
	if err := p.Clear(); err != nil || g.values["https.host"] != "'other.example'" ||
		g.values["http.host"] != prior["http.host"] || g.values["socks.port"] != prior["socks.port"] {
		t.Fatal("failed to preserve an external change while removing Poros endpoints")
	}
}

func TestGNOMEValidatesRecoveryFields(t *testing.T) {
	g := gnome{}
	values := g.target(2080)
	data, err := g.keyfile(values)
	if err != nil || strings.Contains(data, "password") || strings.Contains(data, "ignore-hosts") {
		t.Fatal("unexpected proxy key file")
	}
	for field, value := range map[string]string{
		"mode": "'none'\n[http]", "socks.host": "'a'\nport=42", "http.port": "65536",
		"http.enabled": "0", "http.authentication-password": "ignored",
	} {
		bad := maps.Clone(values)
		bad[field] = value
		if _, err := g.keyfile(bad); err == nil {
			t.Errorf("accepted an invalid field %s", field)
		}
	}
}
