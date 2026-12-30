//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Keep the lock clear of buffered reads past the end of the manifest.
// Maintenance must observe no readers before it can request a service stop.
// Closing the package (including on process exit) releases the reservation.
func (p *Package) reserve(exclusive bool) error {
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(windows.Handle(p.marker.Fd()), flags, 0, 1, 0, &windows.Overlapped{Offset: 1 << 30})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrMaintenanceBusy
	}
	return err
}

func OpenWorker() (*Package, error) {
	if _, err := clientUser(windows.CurrentProcess()); err != nil {
		return nil, err
	}
	return OpenReserved()
}

// OpenReserved also keeps the independent block pinned while the worker
// or the service is restarting. Callers must check their own process role.
func OpenReserved() (*Package, error) {
	if MaintenancePending() {
		return nil, ErrMaintenanceBusy
	}
	p, err := OpenInstalled()
	if err != nil {
		return nil, err
	}
	if err = p.reserve(false); err != nil {
		p.Close()
		return nil, err
	}
	if MaintenancePending() {
		p.Close()
		return nil, ErrMaintenanceBusy
	}
	return p, nil
}
