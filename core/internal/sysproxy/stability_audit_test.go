package sysproxy

import (
	"path/filepath"
	"testing"
)

func TestAuditRestoreAfterJournalWriteFailure(t *testing.T) {
	before := fakeSetting{flagDirect | flagProxy, "corp.example:3128"}
	b := newFake(map[string]fakeSetting{"": before}, "")
	path := filepath.Join(t.TempDir(), "missing-directory", "system-proxy.json")
	p := newProxy(path, b)
	if err := p.Apply("127.0.0.1", 2090); err == nil {
		t.Fatal("expected journal write failure")
	}
	next := newProxy(path, b)
	if err := next.Recover(); err != nil {
		t.Fatal(err)
	}
	if b.settings[""] != before {
		t.Fatalf("recovery left %s instead of %s", b.settings[""].server, before.server)
	}
}

func TestRecoverBothPortsAfterPartialProxyChange(t *testing.T) {
	original := fakeSetting{flagDirect | flagProxy, "corp.example:3128"}
	b := newFake(map[string]fakeSetting{"": original, "VPN": original}, "", "VPN")
	p, path := testProxy(t, b)
	if err := p.Apply("127.0.0.1", 2090); err != nil {
		t.Fatal(err)
	}
	b.failSet["VPN"] = true
	if err := p.Apply("127.0.0.1", 2091); err == nil {
		t.Fatal("expected failure changing one connection")
	}
	delete(b.failSet, "VPN")
	next := newProxy(path, b)
	if err := next.Recover(); err != nil {
		t.Fatal(err)
	}
	for _, name := range b.order {
		if b.settings[name] != original {
			t.Fatalf("recovery left %q on %s", name, b.settings[name].server)
		}
	}
}
