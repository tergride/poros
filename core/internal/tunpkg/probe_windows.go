//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"errors"
	"strconv"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// The SCM supplies the argument to ServiceMain, separate from the fixed
// image path. This mode binds the pipe but never accepts workers.
func ProbeArgument() string {
	return "check-v" + strconv.Itoa(int(ProtocolVersion))
}

func confirmService(s *mgr.Service, dir string) error {
	config, err := s.Config()
	if err != nil || !ServiceMatches(config, dir) {
		return errors.New("unexpected installed service configuration")
	}
	if err := servicePermissions(s.Handle); err != nil {
		return err
	}
	if err := s.Start(ProbeArgument()); err != nil {
		return err
	}

	// Start can return before the service has checked its signed package.
	// Wait for readiness and for the process to release its files on stop.
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		status, err := s.Query()
		if err != nil {
			return err
		}
		switch status.State {
		case svc.StartPending:
			time.Sleep(40 * time.Millisecond)
		case svc.Running:
			if status.ProcessId == 0 {
				return errors.New("missing service process")
			}
			process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, status.ProcessId)
			if err != nil {
				return err
			}
			defer windows.CloseHandle(process)
			if _, err := s.Control(svc.Stop); err != nil {
				return err
			}
			if result, err := windows.WaitForSingleObject(process, 5000); err != nil || result != windows.WAIT_OBJECT_0 {
				return errors.New("service check did not stop")
			}
			final, err := s.Query()
			if err != nil || final.State != svc.Stopped || final.Win32ExitCode != 0 || final.ServiceSpecificExitCode != 0 {
				return errors.New("service check failed to exit cleanly")
			}
			return nil
		default:
			return errors.New("service failed its installation check")
		}
	}
	return errors.New("service start timed out")
}
