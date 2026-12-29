//go:build windows

package logontask

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// Name is the task of the copy of Poros whose core is at core: every portable copy had its own.
func Name(core string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(filepath.Dir(core)))))
	return "Poros core at sign-in " + hex.EncodeToString(sum[:4])
}

type taskRunner func(args ...string) (uint32, error)

// Remove deletes the task of this copy. A failed query must preserve the marker.
func Remove(core, dataDir string) error {
	return remove(Name(core), dataDir, schtasks)
}

func remove(name, dataDir string, run taskRunner) error {
	present, err := query(name, run)
	if err != nil {
		return err
	}
	if present {
		code, err := run("/Delete", "/TN", name, "/F")
		if err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("schtasks /Delete: exit code %d", code)
		}
	}
	return clearRemoval(dataDir)
}

func Exists(core string) (bool, error) {
	return query(Name(core), schtasks)
}

func query(name string, run taskRunner) (bool, error) {
	// Only the scheduler's HRESULT confirms absence. Failure to launch
	// schtasks.exe itself can also be reported as a missing file.
	code, err := run("/Query", "/TN", name, "/HRESULT")
	if err != nil {
		return false, err
	}
	switch code {
	case 0:
		return true, nil
	case 0x80070002: // HRESULT_FROM_WIN32(ERROR_FILE_NOT_FOUND)
		return false, nil
	case 0x80070005:
		return false, windows.ERROR_ACCESS_DENIED
	default:
		return false, fmt.Errorf("schtasks /Query: HRESULT 0x%08x", code)
	}
}

func schtasks(args ...string) (uint32, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(system, "schtasks.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return uint32(exit.ExitCode()), nil
		}
		return 0, err
	}
	return 0, nil
}
