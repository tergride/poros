package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	updateFolder     = "update"
	installErrorFile = "install-error.txt"
	readyFile        = "ready.json"
)

var archivePattern = regexp.MustCompile(`^Poros-(\d+\.\d+\.\d+)-windows-amd64\.zip$`)

func (e *Engine) updateDir() string {
	return filepath.Join(e.dataDir, updateFolder)
}

func checkUpdateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a plain folder", dir)
	}
	return nil
}

// An alternate core can share the portable data folder without an updater of its own.
func (e *Engine) loadUpdateCache() {
	if !e.upd.state.Available || checkUpdateDir(e.updateDir()) != nil {
		return
	}
	e.readInstallError()
	e.readReady()
}

func readUpdateRecord(path string) ([]byte, error) {
	file, err := openUpdateFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, feedMaxBytes+1))
	if len(data) > feedMaxBytes {
		return nil, errors.New("the local update record is too large")
	}
	return data, err
}

func openUpdateFile(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return os.Open(path)
}

// readReady takes back a release downloaded before this start, while its archive is whole and still newer. One
// that failed to install waits for the next check, as readInstallError says.
func (e *Engine) readReady() {
	path := filepath.Join(e.updateDir(), readyFile)
	data, err := readUpdateRecord(path)
	if err != nil {
		return
	}
	feed, err := parseFeed(data)
	if err != nil || e.upd.state.InstallError != "" ||
		!newerVersion(feed.Version, e.upd.state.Current) ||
		archiveIntact(filepath.Join(e.updateDir(), feed.File), feed) != nil {
		_ = os.Remove(path)
		return
	}
	e.upd.ready = feed
	e.upd.state.setReady(feed)
}

// writeReady remembers the release that is ready to install; without the file only the next check finds it again.
func (e *Engine) writeReady(feed releaseFeed) {
	data, err := json.Marshal(feed)
	if err == nil {
		err = writeUpdateFile(filepath.Join(e.updateDir(), readyFile), bytes.NewReader(data), nil)
	}
	if err != nil {
		log.Printf("update: remember the release: %v", err)
	}
}

// readInstallError takes the updater's report of a failed install: its reason, and the version from the archive it
// left. The first automatic check after it stays quiet, since the same install would only fail again.
func (e *Engine) readInstallError() {
	path := filepath.Join(e.updateDir(), installErrorFile)
	data, err := readUpdateRecord(path)
	if err != nil {
		return
	}
	_ = os.Remove(path)
	reason, details, _ := strings.Cut(string(data), "\n")
	reason = strings.TrimSpace(reason)
	if reason != InstallBusy && reason != InstallDamaged {
		reason, details = InstallFailed, string(data)
	}
	log.Printf("update: the install failed (%s): %s", reason, strings.TrimSpace(details))
	e.upd.state.InstallError = reason
	if entries, err := os.ReadDir(e.updateDir()); err == nil {
		for _, entry := range entries {
			if match := archivePattern.FindStringSubmatch(entry.Name()); match != nil && entry.Type().IsRegular() {
				e.upd.state.InstallVersion = match[1]
			}
		}
	}
	e.upd.lastTry = e.now()
}

func writeUpdateFile(path string, src io.Reader, verify func(string) error) error {
	if err := checkUpdateDir(filepath.Dir(path)); err != nil {
		return err
	}
	temp := path + ".tmp"
	file, err := os.OpenFile(temp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, src)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil && verify != nil {
		err = verify(temp)
	}
	if err == nil {
		err = os.Rename(temp, path)
	}
	if err != nil {
		_ = os.Remove(temp)
	}
	return err
}

func archiveIntact(path string, feed releaseFeed) error {
	file, err := openUpdateFile(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, feed.Size+1))
	if err != nil {
		return err
	}
	if size != feed.Size || hex.EncodeToString(hash.Sum(nil)) != feed.SHA256 {
		return errors.New("the update is damaged: its size or SHA-256 differs from the release's")
	}
	return nil
}

func dropOtherArchives(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == keep || !entry.Type().IsRegular() {
			continue
		}
		if name == readyFile+".tmp" || archivePattern.MatchString(strings.TrimSuffix(name, ".tmp")) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func (e *Engine) forgetUpdate(feed releaseFeed) {
	dir := e.updateDir()
	if checkUpdateDir(dir) != nil {
		return
	}
	for _, name := range []string{feed.File, readyFile} {
		path := filepath.Join(dir, name)
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			_ = os.Remove(path)
		}
	}
}
