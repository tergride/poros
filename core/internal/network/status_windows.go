//go:build windows && amd64 && poros_tun_service

package network

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"PorosCore/internal/tunpkg"

	"golang.org/x/sys/windows"
)

// PinWorker keeps the installed images in place even between connections.
// Ordinary portable sessions have no dependency on the service.
func PinWorker(replacing bool) (func(), error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := tunpkg.Directory()
	if err != nil || exe != filepath.Join(dir, tunpkg.CoreFile) {
		return nil, nil
	}
	p, err := tunpkg.OpenWorker()
	if err != nil {
		return nil, err
	}
	if replacing {
		if err := CheckService(context.Background()); err != nil {
			p.Close()
			return nil, err
		}
	}
	return p.Close, nil
}

// WorkerRole describes the running process, not a choice supplied by the window.
func WorkerRole() string {
	exe, err := os.Executable()
	dir, dirErr := tunpkg.Directory()
	if err == nil && dirErr == nil && exe == filepath.Join(dir, tunpkg.CoreFile) {
		return "installed"
	}
	return "portable"
}

func repairStatus() string {
	err := tunpkg.CheckMaintenance("install")
	switch {
	case errors.Is(err, tunpkg.ErrDowngrade):
		return "newer"
	case err != nil:
		return "unavailable"
	default:
		return "repair"
	}
}

func Status() string {
	if tunpkg.MaintenancePending() {
		return repairStatus()
	}
	service, err := systemService(windows.SERVICE_QUERY_CONFIG | windows.SERVICE_QUERY_STATUS | windows.SERVICE_START)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		dir, dirErr := tunpkg.Directory()
		if dirErr != nil {
			return "unavailable"
		}
		if _, statErr := os.Lstat(dir); errors.Is(statErr, os.ErrNotExist) {
			return "missing"
		}
		return repairStatus()
	}
	if err != nil {
		return "unavailable"
	}
	defer service.Close()
	config, err := service.Config()
	dir, dirErr := tunpkg.Directory()
	if err != nil || dirErr != nil || !tunpkg.ServiceMatches(config, dir) {
		return "unavailable"
	}
	// The installed worker already holds a verified package for its lifetime.
	if WorkerRole() == "installed" {
		return "ready"
	}
	source, err := tunpkg.OpenBundle()
	if err != nil {
		return "unavailable"
	}
	defer source.Close()
	compatible, canReplace, err := source.CheckInstalled()
	switch {
	case err != nil:
		return "unavailable"
	case compatible:
		return "ready"
	case canReplace:
		return "outdated"
	default:
		return "newer"
	}
}

// Only the shell can request an elevated maintenance action. An ordinary
// engine RPC must never launch an installer or alter a machine-wide service.
func Manage(context.Context, string) error { return ErrUnsupported }

// CheckService probes a live owner before replacing an active proxy. Prepare
// repeats the availability check under the service's exclusive reservation.
func CheckService(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pipe, err := dialService(ctx)
	if err != nil {
		return err
	}
	defer pipe.Close()
	c := &channel{conn: pipe}
	_, err = c.call(ctx, hello, nil)
	return err
}
