//go:build darwin && cgo && !ios

package sysproxy

import (
	"maps"
	"path/filepath"
	"testing"
)

type fakeMac struct {
	macProxy
	values  map[string]desktopSettings
	commits int
}

func (m *fakeMac) read() (map[string]desktopSettings, error) {
	return maps.Clone(m.values), nil
}

func (m *fakeMac) write(changes map[string]desktopChange) error {
	m.commits++
	for service, change := range changes {
		m.values[service] = maps.Clone(change.After)
	}
	return nil
}

func TestMacNetworkServices(t *testing.T) {
	m := &fakeMac{}
	wifi, wired := m.target(8080), m.target(3128)
	wifi["ProxyAutoConfigEnable"] = "1"
	wired["SOCKSProxy"] = "office.example"
	m.values = map[string]desktopSettings{"wifi": wifi, "wired": wired}
	path := filepath.Join(t.TempDir(), "system-proxy.json")
	p := newProxy(path, nil)
	p.desktop = m
	if err := p.Apply("127.0.0.1", 2080); err != nil || m.commits != 1 {
		t.Fatalf("apply services in one commit: %v", err)
	}
	m.values["wired"]["HTTPProxy"] = "changed.example"
	next := newProxy(path, nil)
	next.desktop = m
	if err := next.Recover(); err != nil || !maps.Equal(m.values["wifi"], wifi) || m.commits != 2 {
		t.Fatalf("restore Wi-Fi and automatic configuration: %v", err)
	}
	if m.values["wired"]["HTTPProxy"] != "changed.example" || m.values["wired"]["SOCKSProxy"] != "office.example" {
		t.Fatal("did not preserve the new HTTP proxy and restore the old SOCKS proxy")
	}
}
