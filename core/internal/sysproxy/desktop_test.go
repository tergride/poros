package sysproxy

import (
	"errors"
	"maps"
	"strconv"
	"testing"
)

type fakeDesktop struct {
	values  map[string]desktopSettings
	blocked bool
}

func (d *fakeDesktop) read() (map[string]desktopSettings, error) {
	return maps.Clone(d.values), nil
}

func (d *fakeDesktop) target(port uint16) desktopSettings {
	return desktopSettings{"port": strconv.Itoa(int(port))}
}

func (d *fakeDesktop) restore(current, prior desktopSettings, targets []desktopSettings) desktopSettings {
	for _, target := range targets {
		if maps.Equal(current, target) {
			return prior
		}
	}
	return current
}

func (d *fakeDesktop) write(changes map[string]desktopChange) error {
	if d.blocked {
		return errors.New("refused")
	}
	for name, change := range changes {
		d.values[name] = change.After
	}
	return nil
}

func TestDesktopAdoptKeepsEachServiceTargetUntilConfirmed(t *testing.T) {
	for _, retryPort := range []uint16{2091, 2092} {
		d := &fakeDesktop{}
		wifi, wired := d.target(8080), d.target(3128)
		d.values = map[string]desktopSettings{"wifi": wifi, "wired": wired}
		p, path := testProxy(t, nil)
		p.desktop = d
		if err := p.Apply("127.0.0.1", 2090); err != nil {
			t.Fatal(err)
		}
		// Interrupt both the switch and its rollback, with only one service on the new port.
		d.blocked = true
		if err := p.Apply("127.0.0.1", 2091); err == nil {
			t.Fatal("expected a failed switch")
		}
		d.values["wired"] = d.target(2091)
		next := newProxy(path, nil)
		next.desktop = d
		if err := next.Adopt(); err != nil {
			t.Fatal(err)
		}
		if err := next.Apply("127.0.0.1", retryPort); err == nil {
			t.Fatal("expected a failed retry")
		}
		d.blocked = false
		recovery := newProxy(path, nil)
		recovery.desktop = d
		if err := recovery.Recover(); err != nil || !maps.Equal(d.values["wifi"], wifi) || !maps.Equal(d.values["wired"], wired) {
			t.Fatalf("recovery after retry on %d: %+v, %v", retryPort, d.values, err)
		}
	}
}

func TestDesktopRetiresOldPortOnlyForSwitchedServices(t *testing.T) {
	d := &fakeDesktop{}
	wired := d.target(3128)
	d.values = map[string]desktopSettings{"wifi": d.target(8080), "wired": wired}
	p, path := testProxy(t, nil)
	p.desktop = d
	if err := p.Apply("127.0.0.1", 2090); err != nil {
		t.Fatal(err)
	}
	delete(d.values, "wired")
	if err := p.Apply("127.0.0.1", 2091); err != nil {
		t.Fatal(err)
	}
	// Ethernet returns unchanged. A different client has claimed the old port on Wi-Fi.
	d.values["wired"], d.values["wifi"] = d.target(2090), d.target(2090)
	next := newProxy(path, nil)
	next.desktop = d
	if err := next.Recover(); err != nil || !maps.Equal(d.values["wifi"], d.target(2090)) || !maps.Equal(d.values["wired"], wired) {
		t.Fatalf("recovery confused two services on the same port: %+v, %v", d.values, err)
	}
}
