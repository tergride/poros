package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdatesUnavailablePreservesPortableCache(t *testing.T) {
	releases := newReleaseServer(t, "0.2.0")
	dir := tempDir(t)
	download := openUpdatesTest(t, dir, releases.url, "0.1.0", true)
	if _, err := download.CheckUpdates(); err != nil {
		t.Fatal(err)
	}
	if got := waitUpdates(t, download, settled); got.State != UpdateReady {
		t.Fatalf("download: %+v", got)
	}
	download.Close()

	for _, version := range []string{"0.1.0", "dev"} {
		bare := openUpdatesTest(t, dir, releases.url, version, version == "dev")
		if got := bare.UpdatesState(); got.Available || got.State != UpdateIdle {
			t.Fatalf("unavailable build: %+v", got)
		}
		bare.Close()
	}
	again := openUpdatesTest(t, dir, releases.url, "0.1.0", true)
	if got := again.UpdatesState(); got.State != UpdateReady || got.Version != "0.2.0" {
		t.Errorf("the portable download was lost: %+v", got)
	}
	again.Close()

	if err := os.WriteFile(filepath.Join(dir, updateFolder, installErrorFile), []byte("busy\nin use"), 0o600); err != nil {
		t.Fatal(err)
	}
	bare := openUpdatesTest(t, dir, releases.url, "0.1.0", false)
	if got := bare.UpdatesState(); got.InstallError != "" {
		t.Errorf("unavailable build consumed an install report: %+v", got)
	}
	bare.Close()
	retry := openUpdatesTest(t, dir, releases.url, "0.1.0", true)
	if got := retry.UpdatesState(); got.InstallError != InstallBusy || got.InstallVersion != "0.2.0" || got.State != UpdateIdle {
		t.Errorf("the portable failure report was lost: %+v", got)
	}
	if releases.feeds.Load() != 1 || releases.downloads.Load() != 1 {
		t.Error("restoring the cache should be local")
	}
}

func TestUpdateCacheCleansOnlyReleaseFiles(t *testing.T) {
	dir := tempDir(t)
	const old = "Poros-0.1.0-windows-amd64.zip"
	const current = "Poros-0.2.0-windows-amd64.zip"
	const folder = "Poros-0.3.0-windows-amd64.zip"
	keep := []string{current, "backup.zip", "scratch.tmp", "other.zip.tmp", "Poros-not-a-release.zip"}
	remove := []string{old, old + ".tmp", current + ".tmp", readyFile + ".tmp"}
	for _, name := range append(keep, remove...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, folder), 0o700); err != nil {
		t.Fatal(err)
	}
	dropOtherArchives(dir, current)
	for _, name := range append(keep, folder) {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("removed %q: %v", name, err)
		}
	}
	for _, name := range remove {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("left %q: %v", name, err)
		}
	}
}

func TestUpdateCachePublishesOnlyVerifiedFiles(t *testing.T) {
	dir := tempDir(t)
	path := filepath.Join(dir, "Poros-0.1.1-windows-amd64.zip")
	if err := os.WriteFile(path, []byte("complete"), 0o600); err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("incomplete")
	err := writeUpdateFile(path, strings.NewReader("broken"), func(string) error { return rejected })
	if !errors.Is(err, rejected) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "complete" {
		t.Fatalf("rejected update replaced the original: %q, %v", data, err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary archive still present: %v", err)
	}
	if err := os.WriteFile(path+".tmp", []byte("other download"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeUpdateFile(path, strings.NewReader("other"), nil); !os.IsExist(err) {
		t.Errorf("overwrote an existing partial download: %v", err)
	}
	if data, err := os.ReadFile(path + ".tmp"); err != nil || string(data) != "other download" {
		t.Fatalf("existing download changed: %q, %v", data, err)
	}
}
