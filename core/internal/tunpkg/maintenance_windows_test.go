//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

func TestMaintenanceServiceIdentity(t *testing.T) {
	const dir = `C:\Program Files\PorosNetwork`
	c := mgr.Config{
		BinaryPathName: `"C:\Program Files\PorosNetwork\PorosNetwork.exe"`, ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, StartType: mgr.StartManual, ServiceStartName: "LocalSystem",
	}
	if !ServiceMatches(c, dir) {
		t.Fatal("valid service refused")
	}
	for _, change := range []func(*mgr.Config){
		func(c *mgr.Config) { c.BinaryPathName += " extra" },
		func(c *mgr.Config) { c.BinaryPathName = `C:\Program Files\PorosNetwork\PorosNetwork.exe` },
		func(c *mgr.Config) { c.StartType = mgr.StartAutomatic },
		func(c *mgr.Config) { c.ServiceType = windows.SERVICE_WIN32_SHARE_PROCESS },
		func(c *mgr.Config) { c.ServiceStartName = "LocalService" },
	} {
		other := c
		change(&other)
		if ServiceMatches(other, dir) {
			t.Fatal("unexpected service accepted")
		}
	}
}

func TestMaintenanceMutualExclusion(t *testing.T) {
	path := filepath.Join(t.TempDir(), ServiceName)
	h, err := maintenanceLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := maintenanceLock(path); err == nil {
		windows.CloseHandle(second)
		windows.CloseHandle(h)
		t.Fatal("duplicate maintenance lock")
	}
	if err := windows.CloseHandle(h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path + ".maintenance"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("lock survived close")
	}
}

func TestWorkerReservationsExcludeMaintenance(t *testing.T) {
	path := filepath.Join(t.TempDir(), ManifestFile)
	if err := os.WriteFile(path, make([]byte, manifestSize), 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *Package {
		p := &Package{}
		t.Cleanup(p.Close)
		f, err := p.pin(path, false)
		if err != nil {
			t.Fatal(err)
		}
		p.marker = f
		return p
	}
	first, second, setup := open(), open(), open()
	if err := first.reserve(false); err != nil {
		t.Fatal(err)
	}
	if err := second.reserve(false); err != nil {
		t.Fatal(err)
	}
	for _, reader := range []*Package{first, second} {
		if err := setup.reserve(true); !errors.Is(err, ErrMaintenanceBusy) {
			t.Fatalf("maintenance with an active reader: %v", err)
		}
		reader.Close()
	}
	if err := setup.reserve(true); err != nil {
		t.Fatal(err)
	}
	if err := open().reserve(false); !errors.Is(err, ErrMaintenanceBusy) {
		t.Fatalf("worker during maintenance: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || len(b) != manifestSize {
		t.Fatal("reservation interfered with signature validation")
	}
	setup.Close()
	if err := open().reserve(false); err != nil {
		t.Fatal(err)
	}
}

func TestMaintenancePreservesUnexpectedFiles(t *testing.T) {
	dir := t.TempDir()
	tgt := filepath.Join(dir, CoreFile)
	if err := os.WriteFile(tgt, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := move(tgt, tgt+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tgt, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := move(tgt+".old", tgt); err == nil {
		t.Fatal("overwrote a conflicting target")
	}
	if err := discard(dir); err == nil {
		t.Fatal("removed a nonempty directory")
	}
	if b, err := os.ReadFile(tgt + ".old"); err != nil || string(b) != "existing" {
		t.Fatal("removed an unexpected file")
	}
}

func TestMaintenanceAccessDescriptors(t *testing.T) {
	for _, text := range []string{"O:BA" + directoryDACL, serviceDACL} {
		sd, err := windows.SecurityDescriptorFromString(text)
		if err != nil {
			t.Fatal(err)
		}
		if acl, _, err := sd.DACL(); err != nil || acl == nil {
			t.Fatal("missing protected ACL")
		}
	}
}
