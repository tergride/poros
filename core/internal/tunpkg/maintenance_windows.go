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
	if err := servicePermissions(s.Handle); err != nil {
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
	if MaintenancePending() {
		return ErrMaintenanceBusy
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	_, err = src.checkReplacement(dir, action)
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
	lock, err := maintenanceLock(dir)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(lock)
	scm, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer scm.Disconnect()
	s, err := scm.OpenService(ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			return errors.New("unregistered network directory")
		}
		if action == "remove" {
			return nil
		}
		s = nil
	} else if err != nil {
		return err
	}
	if s != nil {
		defer s.Close()
		c, err := s.Config()
		if err != nil || !ServiceMatches(c, dir) {
			return errors.New("unexpected network service configuration")
		}
		same, err := src.checkReplacement(dir, action)
		if err != nil {
			return err
		}
		if err := stopIdle(s); err != nil {
			return err
		}
		if action == "install" && same {
			return servicePermissions(s.Handle)
		}
	}
	id, err := windows.GenerateGUID()
	if err != nil {
		return err
	}
	stage, backup := dir+".new-"+id.String(), dir+".old-"+id.String()
	if action == "install" {
		if err := src.stage(stage); err != nil {
			return err
		}
	}
	if s != nil {
		if err := move(dir, backup); err != nil {
			if action == "install" {
				err = errors.Join(err, discard(stage))
			}
			return err
		}
		if action == "remove" {
			if err := s.Delete(); err != nil {
				return errors.Join(err, move(backup, dir))
			}
			return discard(backup)
		}
	}
	if err := move(stage, dir); err != nil {
		if s != nil {
			err = errors.Join(err, move(backup, dir))
		}
		return errors.Join(err, discard(stage))
	}
	if s == nil {
		if err := createService(scm, dir); err != nil {
			return errors.Join(err, discard(dir))
		}
		return nil
	}
	if err := servicePermissions(s.Handle); err != nil {
		if e := move(dir, stage); e != nil {
			return errors.Join(err, e)
		}
		return errors.Join(err, move(backup, dir), discard(stage))
	}
	return discard(backup)
}
