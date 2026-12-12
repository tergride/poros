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

// PreviousPath is where a replaced executable remains while Windows still runs it.
func PreviousPath(target string) string {
	return filepath.Join(filepath.Dir(target), stageName, backupDir, filepath.Base(target))
}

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
	if _, err := os.Stat(filepath.Join(stage, committedFile)); errors.Is(err, os.ErrNotExist) {
		backups, readErr := os.ReadDir(filepath.Join(stage, backupDir))
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return &failure{ErrRollback, readErr}
		}
		if len(backups) != 0 {
			return fmt.Errorf("%w: previous files are in %s", ErrRollback, filepath.Join(stage, backupDir))
		}
	} else if err != nil {
		return err
	}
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

func cleanStage(stage string) error {
	if err := os.RemoveAll(filepath.Join(stage, backupDir)); err != nil {
		return err
	}
	return os.RemoveAll(stage)
}

func unpack(archive *zip.Reader, stage string) ([]string, error) {
	var names []string
	for _, file := range archive.File {
		// A release is flat, so nothing in it can reach the data folder.
		if file.FileInfo().IsDir() || strings.ContainsAny(file.Name, `/\:`) || file.Name == ".." {
			return nil, fmt.Errorf("unexpected entry %q in the archive", file.Name)
		}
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
	target, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err = io.Copy(target, source); err != nil {
		target.Close()
		return err
	}
	return target.Close()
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
