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

func TestMaintenanceMarker(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := user.User.Sid.String()
	permissions := "O:" + sid + "D:P(A;;FA;;;" + sid + ")"
	path := filepath.Join(t.TempDir(), ServiceName)
	open := func(claim bool) *os.File {
		t.Helper()
		f, err := openMaintenance(path, claim, permissions)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if f := open(false); f != nil {
		f.Close()
		t.Fatal("preflight created a marker")
	}
	h := open(true)
	for _, claim := range []bool{false, true} {
		if second, err := openMaintenance(path, claim, permissions); err == nil {
			second.Close()
			h.Close()
			t.Fatal("live maintenance marker reused")
		}
	}
	// Cancel deletion to reproduce a marker with no owning process.
	keep := byte(0)
	if err := windows.SetFileInformationByHandle(windows.Handle(h.Fd()), windows.FileDispositionInfo, &keep, 1); err != nil {
		h.Close()
		t.Fatal(err)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if err := open(false).Close(); err != nil {
		t.Fatal(err)
	}
	if err := open(true).Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path + ".maintenance"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("lock survived close")
	}
}

func TestMaintenanceRejectsForeignMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), ServiceName)
	marker := path + ".maintenance"
	for _, content := range []string{"", "unrelated"} {
		if err := os.WriteFile(marker, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		for _, claim := range []bool{false, true} {
			if f, err := openMaintenance(path, claim, maintenanceSD); err == nil {
				f.Close()
				t.Fatal("untrusted marker accepted")
			}
			if b, err := os.ReadFile(marker); err != nil || string(b) != content {
				t.Fatal("untrusted marker changed")
			}
		}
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
	for _, text := range []string{"O:BA" + directoryDACL, serviceDACL, maintenanceSD} {
		sd, err := windows.SecurityDescriptorFromString(text)
		if err != nil {
			t.Fatal(err)
		}
		if acl, _, err := sd.DACL(); err != nil || acl == nil {
			t.Fatal("missing protected ACL")
		}
	}
}
