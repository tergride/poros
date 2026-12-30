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
