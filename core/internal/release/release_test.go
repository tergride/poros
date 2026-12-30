package release

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeArchive(t *testing.T, path string, files map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	for name, text := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func programFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, Program), "old program")
	writeFile(t, filepath.Join(dir, "PorosCore.exe"), "old core")
	writeFile(t, filepath.Join(dir, "config", "poros.db"), "the user's data")
	return dir
}

func assertUntouched(t *testing.T, dir string) {
	t.Helper()
	if got := readFile(t, filepath.Join(dir, Program)); got != "old program" {
		t.Fatalf("program is %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "PorosCore.exe")); got != "old core" {
		t.Fatalf("core is %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, stageName)); !os.IsNotExist(err) {
		t.Fatalf("the stage folder stayed: %v", err)
	}
}

func TestInstallReplacesTheProgramAndLeavesTheData(t *testing.T) {
	dir := programFolder(t)
	archive := filepath.Join(t.TempDir(), "release.zip")
	writeArchive(t, archive, map[string]string{Program: "new program", "PorosCore.exe": "new core", "updater.exe": "new updater"})

	if err := InstallFile(archive, dir, 0); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{Program: "new program", "PorosCore.exe": "new core", "updater.exe": "new updater"} {
		if got := readFile(t, filepath.Join(dir, name)); got != want {
			t.Errorf("%s is %q", name, got)
		}
		if _, err := os.Stat(filepath.Join(dir, stageName, backupDir, name)); !os.IsNotExist(err) {
			t.Errorf("the backup of %s stayed: %v", name, err)
		}
	}
	if got := readFile(t, filepath.Join(dir, "config", "poros.db")); got != "the user's data" {
		t.Errorf("data is %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, stageName)); !os.IsNotExist(err) {
		t.Errorf("the stage folder stayed: %v", err)
	}
}

func TestInstallCreatesAMissingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Programs", "Poros")
	archive := filepath.Join(t.TempDir(), "release.zip")
	writeArchive(t, archive, map[string]string{Program: "new program"})

	if err := InstallFile(archive, dir, 0); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, Program)); got != "new program" {
		t.Fatalf("program is %q", got)
	}
}

func TestInstallRefusesAnArchiveThatLeavesTheFolder(t *testing.T) {
	for _, name := range []string{"../outside.exe", `..\outside.exe`, "config/poros.db", `C:\outside.exe`, ".", "..", "config", "CONFIG", "config.", "config ", stageName, "UPDATE-STAGE"} {
		t.Run(name, func(t *testing.T) {
			dir := programFolder(t)
			archive := filepath.Join(t.TempDir(), "release.zip")
			writeArchive(t, archive, map[string]string{Program: "new program", name: "bad"})

			if err := InstallFile(archive, dir, 0); !errors.Is(err, ErrDamaged) {
				t.Fatalf("the archive was accepted: %v", err)
			}
			assertUntouched(t, dir)
			if got := readFile(t, filepath.Join(dir, "config", "poros.db")); got != "the user's data" {
				t.Fatalf("data is %q", got)
			}
		})
	}
}

func TestInstallPreservesFoldersAndUnrecognizedRecoveryFiles(t *testing.T) {
	for _, path := range []string{
		"extra",
		filepath.Join(stageName, "other"),
		filepath.Join(stageName, "incoming", "nested"),
		filepath.Join(stageName, backupDir, "nested"),
		filepath.Join(stageName, committedFile),
	} {
		t.Run(path, func(t *testing.T) {
			dir := programFolder(t)
			archive := filepath.Join(t.TempDir(), "release.zip")
			protected := filepath.Join(dir, path, "keep")
			writeFile(t, protected, "untouched")
			writeArchive(t, archive, map[string]string{Program: "new program", "extra": "not a folder"})
			if err := InstallFile(archive, dir, 0); err == nil {
				t.Fatal("folder collision accepted")
			}
			if got := readFile(t, protected); got != "untouched" {
				t.Fatal("changed an unrelated file")
			}
			if got := readFile(t, filepath.Join(dir, Program)); got != "old program" {
				t.Fatal("changed the program")
			}
		})
	}
}

func TestInstallRecognizesOnlyCompletedReplacement(t *testing.T) {
	for _, content := range []string{"unexpected", ""} {
		dir := programFolder(t)
		archive := filepath.Join(t.TempDir(), "release.zip")
		stage := filepath.Join(dir, stageName)
		previous := filepath.Join(stage, backupDir, Program)
		writeFile(t, previous, "backup")
		writeFile(t, filepath.Join(stage, committedFile), content)
		writeFile(t, filepath.Join(stage, "incoming", "PorosCore.exe"), "staged")
		writeArchive(t, archive, map[string]string{Program: "next"})
		err := InstallFile(archive, dir, 0)
		if content != "" {
			if !errors.Is(err, ErrRollback) || readFile(t, previous) != "backup" {
				t.Fatal("lost backup after an invalid completion marker")
			}
			continue
		}
		if err != nil || readFile(t, filepath.Join(dir, Program)) != "next" {
			t.Fatalf("completed stage blocked the next installation: %v", err)
		}
		if _, err := os.Lstat(stage); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("completed stage remains: %v", err)
		}
	}
}

func TestInstallRejectsDuplicateProgramNames(t *testing.T) {
	dir := programFolder(t)
	archive := filepath.Join(t.TempDir(), "release.zip")
	writeArchive(t, archive, map[string]string{Program: "new program", "POROS.EXE": "duplicate"})
	if err := InstallFile(archive, dir, 0); !errors.Is(err, ErrDamaged) {
		t.Fatalf("ambiguous program accepted: %v", err)
	}
	assertUntouched(t, dir)
}

func TestInstallRefusesAnArchiveWithoutTheProgram(t *testing.T) {
	dir := programFolder(t)
	archive := filepath.Join(t.TempDir(), "release.zip")
	writeArchive(t, archive, map[string]string{"PorosCore.exe": "new core"})

	if err := InstallFile(archive, dir, 0); !errors.Is(err, ErrDamaged) {
		t.Fatalf("the archive was accepted: %v", err)
	}
	assertUntouched(t, dir)
}

func TestInstallKeepsTheProgramWhenTheArchiveIsDamaged(t *testing.T) {
	dir := programFolder(t)
	archive := filepath.Join(t.TempDir(), "release.zip")
	writeFile(t, archive, "not a zip file")

	if err := InstallFile(archive, dir, 0); !errors.Is(err, ErrDamaged) {
		t.Fatalf("the archive was accepted: %v", err)
	}
	assertUntouched(t, dir)
}

func TestReplacePutsEverythingBackWhenOneFileFails(t *testing.T) {
	dir := programFolder(t)
	stage := filepath.Join(t.TempDir(), "incoming")
	writeFile(t, filepath.Join(stage, Program), "new program")

	// The second file has nothing staged, so its swap fails after the first one went through.
	err := replace(dir, stage, []string{Program, "PorosCore.exe"}, 0)
	if err == nil {
		t.Fatal("the swap succeeded")
	}
	if got := readFile(t, filepath.Join(dir, Program)); got != "old program" {
		t.Fatalf("program is %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "PorosCore.exe")); got != "old core" {
		t.Fatalf("core is %q", got)
	}
}

func TestRollbackPreservesTheOldFileWhenItCannotReplaceTheNewOne(t *testing.T) {
	dir := programFolder(t)
	stage := filepath.Join(dir, stageName)
	backup := filepath.Join(stage, backupDir, Program)
	writeFile(t, backup, "old program")
	target := filepath.Join(dir, "in use")
	writeFile(t, filepath.Join(target, "file"), "blocking the rename")
	if err := rollback([]replacedFile{{target: target, backup: backup, hadOld: true, hasNew: true}}, 0); !errors.Is(err, ErrRollback) {
		t.Fatalf("rollback failure was not reported: %v", err)
	}
	if got := readFile(t, backup); got != "old program" {
		t.Fatalf("the previous file was lost: %q", got)
	}
	archive := filepath.Join(t.TempDir(), "release.zip")
	writeArchive(t, archive, map[string]string{Program: "new program"})
	if err := InstallFile(archive, dir, 0); !errors.Is(err, ErrRollback) {
		t.Fatalf("another install accepted a pending rollback: %v", err)
	}
	if got := readFile(t, backup); got != "old program" {
		t.Fatalf("the next install deleted the previous file: %q", got)
	}
}
