//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// All paths are fixed siblings on the installation volume. A rename of
// the previous package to retired commits a verified upgrade. Until then
// the previous package must be restored before another operation can run.
type change struct {
	dir, work, staged, previous, removing, initial, retired string
}

func changeAt(dir string) change {
	work := dir + ".change"
	return change{
		dir: dir, work: work,
		staged:   filepath.Join(work, "staged"),
		previous: filepath.Join(work, "previous"),
		removing: filepath.Join(work, "removing"),
		initial:  filepath.Join(work, "initial"),
		retired:  filepath.Join(work, "retired"),
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}

func RepairNeeded() bool {
	dir, err := Directory()
	return err != nil || exists(changeAt(dir).work)
}

func inspectFolder(path string, allowed []string, folders bool) error {
	var pinned pinnedFiles
	defer pinned.Close()
	f, err := pinned.pin(path, true)
	if err != nil {
		return err
	}
	if err = verifyDirectory(f); err != nil {
		return err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !slices.Contains(allowed, entry.Name()) {
			return errors.New("unknown deployment file")
		}
		child, err := pinned.pin(filepath.Join(path, entry.Name()), folders)
		if err != nil {
			return err
		}
		if folders {
			if err = verifyDirectory(child); err != nil {
				return err
			}
		}
	}
	return nil
}

type recoveryPoint uint8

const (
	cleanupOnly recoveryPoint = iota
	undoInstall
	restorePrevious
	undoRemoval
)

func recoveryFor(staged, previous, removing, initial, retired bool) (recoveryPoint, error) {
	switch {
	case initial && !previous && !removing && !retired:
		return undoInstall, nil
	case previous && !initial && !removing && !retired:
		return restorePrevious, nil
	case removing && !previous && !initial && !retired && !staged:
		return undoRemoval, nil
	case !previous && !initial && !removing && !(staged && retired):
		return cleanupOnly, nil
	default:
		return cleanupOnly, errors.New("ambiguous network maintenance state")
	}
}

// Validate even partially copied or partially discarded files before
// cleanup. Only a complete, authenticated previous package may go live.
func (d change) inspect() (recoveryPoint, error) {
	if err := inspectFolder(d.work, []string{"staged", "previous", "removing", "initial", "retired"}, true); err != nil {
		return cleanupOnly, err
	}
	point, err := recoveryFor(exists(d.staged), exists(d.previous), exists(d.removing), exists(d.initial), exists(d.retired))
	if err != nil {
		return cleanupOnly, err
	}
	if point == undoInstall {
		if err := inspectFolder(d.initial, nil, false); err != nil {
			return cleanupOnly, err
		}
	}
	for _, path := range []string{d.staged, d.retired} {
		if exists(path) {
			if err := inspectFolder(path, append(imageNames[:], ManifestFile), false); err != nil {
				return cleanupOnly, err
			}
		}
	}
	return point, nil
}

func checkIdlePackage(dir string) error {
	pkg, err := openProtected(dir)
	if err != nil {
		return err
	}
	defer pkg.Close()
	return pkg.reserve(true)
}

func registeredService(scm *mgr.Mgr, dir string) (*mgr.Service, error) {
	s, err := scm.OpenService(ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := s.Config()
	if err != nil || !ServiceMatches(c, dir) {
		s.Close()
		return nil, errors.New("unexpected network service configuration")
	}
	return s, nil
}

func (d change) restore(scm *mgr.Mgr) error {
	point, err := d.inspect()
	if err != nil {
		return err
	}
	if point != cleanupOnly {
		s, err := registeredService(scm, d.dir)
		if err != nil {
			return err
		}
		if s != nil {
			defer s.Close()
			// A probe left by a dead installer stops on its own. Never
			// terminate a live service as part of crash recovery.
			deadline := time.Now().Add(10 * time.Second)
			for {
				status, err := s.Query()
				if err != nil {
					return err
				}
				if status.State == svc.Stopped {
					break
				}
				if time.Now().After(deadline) {
					return ErrMaintenanceBusy
				}
				time.Sleep(80 * time.Millisecond)
			}
		}
		if err := d.rollback(s, point); err != nil {
			return err
		}
	}
	for _, path := range []string{d.staged, d.retired} {
		if exists(path) {
			if err := discard(path); err != nil {
				return err
			}
		}
	}
	if point == undoInstall {
		if err := os.Remove(d.initial); err != nil {
			return err
		}
	}
	return os.Remove(d.work)
}

func (d change) rollback(s *mgr.Service, point recoveryPoint) error {
	if point == undoRemoval {
		if exists(d.dir) {
			return errors.New("unexpected removal target")
		}
		if err := checkIdlePackage(d.removing); err != nil {
			return err
		}
		if s == nil {
			return move(d.removing, d.retired)
		}
		return move(d.removing, d.dir)
	}
	if point == restorePrevious {
		if s == nil {
			return errors.New("missing previous service registration")
		}
		if err := checkIdlePackage(d.previous); err != nil {
			return err
		}
	}
	if exists(d.dir) {
		if exists(d.staged) {
			return errors.New("unexpected installation target")
		}
		if err := checkIdlePackage(d.dir); err != nil {
			return err
		}
		if point == undoInstall && s != nil {
			if err := s.Delete(); err != nil {
				return err
			}
		}
		if err := move(d.dir, d.staged); err != nil {
			return err
		}
	} else if point == undoInstall && s != nil {
		return errors.New("missing installation target")
	}
	if point == restorePrevious {
		return move(d.previous, d.dir)
	}
	return nil
}

func (d change) apply(src *Package, s *mgr.Service, scm *mgr.Mgr, action string) error {
	if action == "remove" {
		if err := move(d.dir, d.removing); err != nil {
			return err
		}
		if err := s.Delete(); err != nil {
			return err
		}
		return move(d.removing, d.retired)
	}
	if s == nil {
		if err := protectedDirectory(d.initial); err != nil {
			return err
		}
	}
	if err := src.stage(d.staged); err != nil {
		return err
	}
	if s != nil {
		if err := move(d.dir, d.previous); err != nil {
			return err
		}
	}
	if err := move(d.staged, d.dir); err != nil {
		return err
	}
	if s == nil {
		if err := createService(scm, d.dir); err != nil {
			return err
		}
		return os.Remove(d.initial)
	}
	if err := confirmService(s, d.dir); err != nil {
		return err
	}
	return move(d.previous, d.retired)
}
