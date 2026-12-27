//go:build (linux && !android) || (darwin && !ios)

package main

import (
	"os"

	"PorosCore/internal/network"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "direct-sockets" && os.Geteuid() != 0 {
		if network.Maintain(os.Args[1]) == nil {
			return
		}
		os.Exit(1)
	}
	if os.Geteuid() == 0 {
		if len(os.Args) == 2 && os.Args[1] == "guard" && network.ServeGuard() == nil {
			return
		}
		if len(os.Args) == 3 && os.Args[1] == "session" && network.Serve(os.Args[2]) == nil {
			return
		}
		if len(os.Args) == 2 && network.Maintain(os.Args[1]) == nil {
			return
		}
	}
	os.Exit(1)
}
