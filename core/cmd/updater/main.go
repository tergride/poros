// The updater of the portable build: replaces the program files next to it with a release archive, then starts Poros
// again. Poros runs a copy named updater.old, so the archive can replace updater.exe as well.
package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"PorosCore/internal/release"
)

const (
	// Poros reads this next to the archive on its next start and tells the user: a reason on the first line, the
	// details after it.
	errorFile = "install-error.txt"
	exitWait  = 30 * time.Second
	// PorosCore.exe outlives Poros for a moment, and a virus scanner holds a new file for a while.
	lockWait = 30 * time.Second
)

// Reasons of a failed install.
const (
	// reasonDamaged is an archive that is no release this updater installs.
	reasonDamaged = "damaged"
	// reasonBusy is a file of Poros that could not be replaced, most likely held by another program.
	reasonBusy   = "busy"
	reasonFailed = "failed"
)

func reasonOf(err error) string {
	switch {
	case errors.Is(err, release.ErrDamaged):
		return reasonDamaged
	case errors.Is(err, release.ErrBusy):
		return reasonBusy
	}
	return reasonFailed
}

func main() {
	pid := flag.Int("pid", 0, "the Poros process to wait for")
	archive := flag.String("archive", "", "the release archive")
	dir := flag.String("dir", "", "the program folder")
	flag.Parse()
	if *archive == "" || *dir == "" {
		os.Exit(2)
	}

	if *pid <= 0 || !approved(os.Stdin, time.Minute) || !waitForExit(*pid) {
		os.Exit(1)
	}
	if err := release.InstallFile(*archive, *dir, lockWait); err != nil {
		report := reasonOf(err) + "\n" + err.Error()
		path := filepath.Join(filepath.Dir(*archive), errorFile)
		_ = os.WriteFile(path, []byte(report), 0o644)
		if errors.Is(err, release.ErrRollback) {
			showRollbackError(path, err.Error())
			os.Exit(1)
		}
	} else {
		_ = os.Remove(*archive)
	}

	start := exec.Command(filepath.Join(*dir, release.Program), flag.Args()...)
	start.Dir = *dir
	if err := start.Start(); err != nil {
		os.Exit(1)
	}
}

func approved(input io.Reader, timeout time.Duration) bool {
	result := make(chan bool, 1)
	go func() {
		var command [8]byte
		_, err := io.ReadFull(input, command[:])
		result <- err == nil && string(command[:]) == "install\n"
	}()
	select {
	case ok := <-result:
		return ok
	case <-time.After(timeout):
		return false
	}
}

func waitForExit(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		// The shell may already have exited after approving the install.
		return true
	}
	done := make(chan bool, 1)
	go func() {
		_, err := process.Wait()
		done <- err == nil
	}()
	select {
	case ok := <-done:
		return ok
	case <-time.After(exitWait):
		return false
	}
}
