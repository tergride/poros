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

func Status() string {
	service, err := systemService(windows.SERVICE_QUERY_CONFIG | windows.SERVICE_QUERY_STATUS | windows.SERVICE_START)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return "missing"
	}
	if err != nil {
		return "outdated"
	}
	defer service.Close()
	config, err := service.Config()
	dir, dirErr := tunpkg.Directory()
	if err != nil || dirErr != nil || config.BinaryPathName != `"`+filepath.Join(dir, tunpkg.ServiceFile)+`"` || config.StartType == windows.SERVICE_DISABLED {
		return "outdated"
	}
	installed, err := tunpkg.OpenInstalled()
	if err != nil {
		return "outdated"
	}
	defer installed.Close()
	if exe, e := os.Executable(); e == nil && exe == installed.Core() {
		return "ready"
	}
	source, err := tunpkg.OpenBundle()
	if err != nil {
		return "outdated"
	}
	defer source.Close()
	if !installed.Matches(source) {
		return "outdated"
	}
	return "ready"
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
