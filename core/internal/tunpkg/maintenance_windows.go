//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

var ErrDowngrade = errors.New("network package replacement would downgrade or reuse a sequence")

// Only local administrators and the system may modify or stop this service.
// Authenticated clients can query its configuration and status and start it.
const serviceDACL = "D:P(D;;GA;;;AN)(D;;GA;;;NU)(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x15;;;AU)"

func servicePermissions(h windows.Handle) error {
	sd, err := windows.SecurityDescriptorFromString(serviceDACL)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(h, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func ServiceMatches(c mgr.Config, dir string) bool {
	return c.ServiceType == windows.SERVICE_WIN32_OWN_PROCESS && c.StartType == mgr.StartManual &&
		c.BinaryPathName == syscall.EscapeArg(filepath.Join(dir, ServiceFile)) && c.ServiceStartName == "LocalSystem"
}

func createService(scm *mgr.Mgr, dir string) error {
	s, err := scm.CreateService(ServiceName, filepath.Join(dir, ServiceFile), mgr.Config{
		DisplayName: "Poros Network", StartType: mgr.StartManual, ServiceType: windows.SERVICE_WIN32_OWN_PROCESS,
		ServiceStartName: "LocalSystem", ErrorControl: mgr.ErrorNormal,
	})
	if err != nil {
		return err
	}
	defer s.Close()
	if err := confirmService(s, dir); err != nil {
		return errors.Join(err, s.Delete())
	}
	return nil
}

func stopIdle(s *mgr.Service) error {
	status, err := s.Query()
	if err != nil {
		return err
	}
	if status.State == svc.Stopped {
		return nil
	}
	if status.State != svc.Running {
		return ErrMaintenanceBusy
	}
	if _, err := s.Control(StopIfIdle); err != nil {
		return err
	}
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		status, err = s.Query()
		if err != nil {
			return err
		}
		if status.State == svc.Stopped {
			return nil
		}
		time.Sleep(80 * time.Millisecond)
	}
	return ErrMaintenanceBusy
}

// CheckMaintenance runs without elevation so a damaged package or an active
// worker can be reported before prompting. Maintain repeats the checks under
// the machine-wide lock and never relies on this result.
func CheckMaintenance(action string) error {
	if action != "install" && action != "remove" {
		return errors.New("invalid network action")
	}
	dir, err := Directory()
	if err != nil {
		return err
	}
	src, err := OpenBundle()
	if err != nil {
		return err
	}
	defer src.Close()
	marker, err := openMaintenance(dir, false, maintenanceSD)
	if err != nil {
		return err
	}
	if marker != nil {
		defer marker.Close()
	}
	return src.checkChange(changeAt(dir), action)
}

func (src *Package) checkChange(d change, action string) error {
	dir := d.dir
	if exists(d.work) {
		point, err := d.inspect()
		if err != nil {
			return err
		}
		switch point {
		case restorePrevious:
			dir = d.previous
		case undoRemoval:
			dir = d.removing
		}
	}
	if !exists(dir) {
		return nil
	}
	_, err := src.checkReplacement(dir, action)
	return err
}

func (src *Package) checkReplacement(dir, action string) (bool, error) {
	old, err := openProtected(dir)
	if err != nil {
		return false, err
	}
	defer old.Close()
	if action == "install" && !src.CanReplace(old) {
		return false, ErrDowngrade
	}
	if err := old.reserve(true); err != nil {
		return false, err
	}
	return src.Matches(old), nil
}

func Maintain(action string) error {
	if action != "install" && action != "remove" {
		return errors.New("invalid network action")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return windows.ERROR_ACCESS_DENIED
	}
	dir, err := Directory()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil || filepath.Base(exe) != SetupFile || filepath.Dir(exe) == dir {
		return errors.New("expected the portable maintenance program")
	}
	src, err := OpenBundle()
	if err != nil {
		return err
	}
	defer src.Close()
	lock, err := openMaintenance(dir, true, maintenanceSD)
	if err != nil {
		return err
	}
	defer lock.Close()
	scm, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer scm.Disconnect()
	d := changeAt(dir)
	if exists(d.work) {
		if err := src.checkChange(d, action); err != nil {
			return err
		}
		if err := d.restore(scm); err != nil {
			return err
		}
	}
	return d.maintain(src, scm, action)
}

func (d change) maintain(src *Package, scm *mgr.Mgr, action string) (err error) {
	s, err := registeredService(scm, d.dir)
	if err != nil {
		return err
	}
	installed := exists(d.dir)
	if !installed && s == nil && action == "remove" {
		return nil
	}
	started := false
	defer func() {
		if s != nil {
			s.Close()
		}
		if started {
			err = errors.Join(err, d.restore(scm))
		}
	}()
	if installed || s != nil {
		same, err := src.checkReplacement(d.dir, action)
		if err != nil {
			return err
		}
		// If Windows lost the registration, always stage a fresh copy
		// from the signed source before creating a LocalSystem service.
		if s != nil {
			if err = stopIdle(s); err != nil {
				return err
			}
			if action == "install" && same {
				return confirmService(s, d.dir)
			}
		}
	}
	if err = protectedDirectory(d.work); err != nil {
		return err
	}
	started = true
	return d.apply(src, s, scm, action, installed)
}
