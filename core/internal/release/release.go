// Package release puts the files of a release archive into a program folder: the updater replaces the program with a
// new release, the self-extracting archive unpacks the first one.
package release

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Program is the file every release archive has.
const Program = "Poros.exe"

const (
	stageName     = "update-stage"
	backupDir     = "previous"
	committedFile = "committed"
)

var (
	// ErrDamaged is an archive that is no release of Poros.
	ErrDamaged = errors.New("the archive is no release of Poros")
	// ErrBusy is a program file that could not be replaced, most likely held by another program.
	ErrBusy = errors.New("a program file could not be replaced")
	// ErrRollback means the installation needs its preserved previous files before it can run again.
	ErrRollback = errors.New("the previous installation was not fully restored")
)

// failure keeps the message of its cause, and errors.Is finds its kind.
type failure struct{ kind, cause error }

func (f *failure) Error() string   { return f.cause.Error() }
func (f *failure) Unwrap() []error { return []error{f.kind, f.cause} }

// InstallFile installs the archive at path, see Install.
func InstallFile(path, dir string, wait time.Duration) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return &failure{ErrDamaged, err}
	}
	defer reader.Close()
	return Install(&reader.Reader, dir, wait)
}

// Install puts the files of archive into dir and creates dir when it is missing. It checks and unpacks the whole
// archive before it touches a file of dir, and puts every old file back when one of them cannot be replaced within
// wait. Everything else in dir, the data folder too, stays.
func Install(archive *zip.Reader, dir string, wait time.Duration) error {
	stage := filepath.Join(dir, stageName)
	if err := cleanStage(stage); err != nil {
		return err
	}
	incoming := filepath.Join(stage, "incoming")
	names, err := unpack(archive, incoming)
	if err != nil {
		_ = cleanStage(stage)
		return &failure{ErrDamaged, err}
	}
	err = replace(dir, incoming, names, wait)
	if !errors.Is(err, ErrRollback) {
		_ = cleanStage(stage)
	}
	if err != nil {
		return &failure{ErrBusy, err}
	}
	return nil
}

// Old versions may leave a partially copied release or a completed update.
// Only remove a known, flat staging layout, never an unrelated directory tree.
func cleanStage(stage string) error {
	info, err := os.Lstat(stage)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: unexpected staging path", ErrRollback)
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return &failure{ErrRollback, err}
	}
	var files, metadata []string
	var committed, hasBackup bool
	for _, entry := range entries {
		path := filepath.Join(stage, entry.Name())
		switch entry.Name() {
		case committedFile:
			marker, err := entry.Info()
			if err != nil || !marker.Mode().IsRegular() || marker.Size() != 0 {
				return fmt.Errorf("%w: unexpected completion marker", ErrRollback)
			}
			committed = true
		case "incoming", backupDir:
			if !entry.IsDir() {
				return fmt.Errorf("%w: expected a staging directory", ErrRollback)
			}
			children, err := os.ReadDir(path)
			if err != nil {
				return &failure{ErrRollback, err}
			}
			if entry.Name() == backupDir && len(children) > 0 {
				hasBackup = true
			}
			for _, child := range children {
				if !child.Type().IsRegular() || !releaseName(child.Name()) {
					return fmt.Errorf("%w: unexpected staged file", ErrRollback)
				}
				files = append(files, filepath.Join(path, child.Name()))
			}
			metadata = append(metadata, path)
		default:
			return fmt.Errorf("%w: unexpected item in update stage", ErrRollback)
		}
	}
	if hasBackup && !committed {
		return fmt.Errorf("%w: previous files are in %s", ErrRollback, filepath.Join(stage, backupDir))
	}
	// Keep the completion marker until all superseded backups are gone.
	if committed {
		metadata = append(metadata, filepath.Join(stage, committedFile))
	}
	for _, path := range append(files, metadata...) {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return os.Remove(stage)
}

func releaseName(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, `/\:`) &&
		name == strings.TrimRight(name, ". ") && !strings.EqualFold(name, "config") && !strings.EqualFold(name, stageName)
}

func unpack(archive *zip.Reader, stage string) ([]string, error) {
	var names []string
	seen := make(map[string]bool, len(archive.File))
	for _, file := range archive.File {
		// The same flat release must be unambiguous on Windows.
		key := strings.ToLower(file.Name)
		if !file.Mode().IsRegular() || !releaseName(file.Name) || seen[key] {
			return nil, fmt.Errorf("unexpected entry %q in the archive", file.Name)
		}
		seen[key] = true
		names = append(names, file.Name)
	}
	if !slices.Contains(names, Program) {
		return nil, fmt.Errorf("the archive has no %s", Program)
	}

	if err := os.MkdirAll(stage, 0o755); err != nil {
		return nil, err
	}
	for _, file := range archive.File {
		if err := extract(file, filepath.Join(stage, file.Name)); err != nil {
			return nil, err
		}
	}
	return names, nil
}

func extract(file *zip.File, path string) error {
	source, err := file.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	if _, err = io.Copy(target, source); err == nil {
		err = target.Sync()
	}
	return errors.Join(err, target.Close())
}

type replacedFile struct {
	target string
	backup string
	hadOld bool
	hasNew bool
}

func rollback(swapped []replacedFile, wait time.Duration) error {
	var failed []error
	for _, file := range slices.Backward(swapped) {
		err := retry(wait, func() error {
			if file.hadOld {
				return os.Rename(file.backup, file.target)
			}
			if file.hasNew {
				return removeIfPresent(file.target)
			}
			return nil
		})
		if err != nil {
			failed = append(failed, fmt.Errorf("restore %s: %w", file.target, err))
		}
	}
	if len(failed) != 0 {
		return errors.Join(append([]error{ErrRollback}, failed...)...)
	}
	return nil
}

func removeIfPresent(path string) error {
	if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// replace swaps the files one by one and puts every old file back if one of them cannot be swapped.
func replace(dir, stage string, names []string, wait time.Duration) error {
	for _, name := range names {
		info, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected a program file at %q", name)
		}
	}
	transaction := filepath.Dir(stage)
	backups := filepath.Join(transaction, backupDir)
	if err := os.Mkdir(backups, 0o755); err != nil {
		return err
	}
	var swapped []replacedFile
	for _, name := range names {
		target := filepath.Join(dir, name)
		file := replacedFile{target: target, backup: filepath.Join(backups, name)}
		err := retry(wait, func() error {
			err := os.Rename(target, file.backup)
			file.hadOld = err == nil
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		})
		if err == nil {
			err = retry(wait, func() error { return os.Rename(filepath.Join(stage, name), target) })
			file.hasNew = err == nil
			swapped = append(swapped, file)
		}
		if err != nil {
			return errors.Join(fmt.Errorf("could not replace %s: %w", name, err), rollback(swapped, wait))
		}
	}
	if err := os.WriteFile(filepath.Join(transaction, committedFile), nil, 0o600); err != nil {
		return errors.Join(err, rollback(swapped, wait))
	}
	return nil
}

func retry(wait time.Duration, step func() error) error {
	deadline := time.Now().Add(wait)
	for {
		err := step()
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
}
