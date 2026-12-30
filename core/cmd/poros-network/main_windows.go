//go:build windows && amd64 && poros_tun_service

package main

import (
	"context"
	"net"
	"os"
	"sync"
	"time"

	"PorosCore/internal/network"
	"PorosCore/internal/tunpkg"
	"PorosCore/internal/wintunring"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

func main() {
	if windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32) != nil {
		os.Exit(1)
	}
	switch {
	case len(os.Args) == 1:
		if svc.Run(tunpkg.ServiceName, new(service)) != nil {
			os.Exit(1)
		}
	case len(os.Args) == 2 && os.Args[1] == "guard":
		if !systemImage(windows.CurrentProcess()) || runGuard() != nil {
			os.Exit(1)
		}
	default:
		os.Exit(1)
	}
}

type service struct {
	sessions   network.Server
	protection protection
}

func (s *service) Execute(args []string, controls <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 20000}
	probe := len(args) == 2 && args[1] == tunpkg.ProbeArgument()
	if (len(args) != 1 && !probe) || args[0] != tunpkg.ServiceName {
		return true, 1
	}
	if !systemImage(windows.CurrentProcess()) {
		return true, 2
	}
	if tunpkg.MaintenancePending() != probe {
		return true, 8
	}
	pkg, err := tunpkg.OpenInstalled()
	if err != nil {
		return true, 4
	}
	// FILE_WRITE_DATA without FILE_CREATE_PIPE_INSTANCE. Network and
	// anonymous logons are denied before the process identity check.
	ln, err := winio.ListenPipe(network.PipeName, &winio.PipeConfig{
		SecurityDescriptor: "D:P(D;;GA;;;AN)(D;;GA;;;NU)(A;;GA;;;SY)(A;;0x12019b;;;AU)",
		InputBufferSize:    8192, OutputBufferSize: 1024,
	})
	if err != nil {
		pkg.Close()
		return true, 5
	}
	if probe {
		defer pkg.Close()
		defer ln.Close()
		return confirmStartup(controls, changes)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer ln.Close()
	done := make(chan struct{})
	go func() { defer close(done); defer pkg.Close(); s.serve(ctx, cancel, ln, pkg) }()
	running := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	changes <- running
	for {
		select {
		case <-done:
			return true, 6
		case cmd, ok := <-controls:
			if ok && cmd.Cmd == svc.Interrogate {
				changes <- running
				continue
			}
			if ok && cmd.Cmd == tunpkg.StopIfIdle {
				if s.protection.busy() || !s.sessions.ReserveMaintenance() {
					changes <- running
					continue
				}
			} else if ok && cmd.Cmd != svc.Stop && cmd.Cmd != svc.Shutdown {
				continue
			}
			changes <- svc.Status{State: svc.StopPending, WaitHint: 15000}
			cancel()
			ln.Close()
			select {
			case <-done:
				return false, 0
			case <-time.After(14 * time.Second):
				return true, 7
			}
		}
	}
}

// Check the endpoint while setup still owns the maintenance lock. Never
// accept connections, and do not outlive an interrupted installation.
func confirmStartup(controls <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	ready := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	changes <- ready
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case cmd, ok := <-controls:
			if !ok || cmd.Cmd == svc.Stop || cmd.Cmd == svc.Shutdown {
				changes <- svc.Status{State: svc.StopPending, WaitHint: 2000}
				return false, 0
			}
			if cmd.Cmd == svc.Interrogate {
				changes <- ready
			}
		case <-deadline.C:
			return true, 9
		}
	}
}

func (s *service) serve(ctx context.Context, cancel context.CancelFunc, ln net.Listener, pkg *tunpkg.Package) {
	var clients sync.WaitGroup
	defer clients.Wait()
	defer cancel()
	clients.Go(func() { s.protection.watch(ctx) })
	slots := make(chan struct{}, 8)
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			clients.Go(func() {
				defer func() { <-slots }()
				defer c.Close()
				stop := context.AfterFunc(ctx, func() { c.Close() })
				defer stop()
				peer, err := pkg.Authenticate(c)
				if err != nil {
					return
				}
				defer peer.Close()
				_ = s.sessions.Serve(c, func(r network.TunnelRequest) (network.Lease, wintunring.Grant, error) {
					return s.protection.prepare(ctx, pkg, peer, r)
				}, func(start bool) (network.GuardLease, error) { return s.protection.join(ctx, pkg, peer, start) })
			})
		default:
			c.Close()
		}
	}
}
