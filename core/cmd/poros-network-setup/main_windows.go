//go:build windows && amd64 && poros_tun_service

package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"PorosCore/internal/tunpkg"

	"golang.org/x/sys/windows"
)

func main() {
	if len(os.Args) != 2 || windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32) != nil {
		os.Exit(1)
	}
	if os.Args[1] == "worker" {
		if err := worker(os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	var err error
	if action, check := strings.CutPrefix(os.Args[1], "check-"); check {
		err = tunpkg.CheckMaintenance(action)
	} else {
		err = tunpkg.Maintain(os.Args[1])
	}
	if err != nil {
		if errors.Is(err, tunpkg.ErrDowngrade) {
			os.Exit(3)
		}
		if errors.Is(err, tunpkg.ErrMaintenanceBusy) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

// Keep both verified packages pinned until the shell has started the worker.
// Only the fixed, authenticated installation path is sent to the shell.
func worker(lifetime io.Reader, reply io.Writer) error {
	source, err := tunpkg.OpenBundle()
	if err != nil {
		return err
	}
	defer source.Close()
	p, err := tunpkg.OpenWorker()
	if err != nil {
		return err
	}
	defer p.Close()
	if !source.Compatible(p) {
		return errors.New("incompatible tunnel worker")
	}
	if _, err := io.WriteString(reply, p.Core()+"\n"); err != nil {
		return err
	}
	timer := time.AfterFunc(45*time.Second, func() { os.Exit(1) })
	defer timer.Stop()
	var b [1]byte
	_, err = lifetime.Read(b[:])
	if err == io.EOF {
		return nil
	}
	return err
}
