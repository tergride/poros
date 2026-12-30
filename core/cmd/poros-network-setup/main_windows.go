//go:build windows && amd64 && poros_tun_service

package main

import (
	"errors"
	"os"

	"PorosCore/internal/tunpkg"
	"golang.org/x/sys/windows"
)

func main() {
	if len(os.Args) != 2 || windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32) != nil {
		os.Exit(1)
	}
	if err := tunpkg.Maintain(os.Args[1]); err != nil {
		if errors.Is(err, tunpkg.ErrDowngrade) {
			os.Exit(3)
		}
		if errors.Is(err, tunpkg.ErrMaintenanceBusy) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}
