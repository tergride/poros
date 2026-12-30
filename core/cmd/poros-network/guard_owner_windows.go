//go:build windows && amd64 && poros_tun_service

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"time"

	"PorosCore/internal/guard"
	"PorosCore/internal/marker"
	"PorosCore/internal/network"
	"PorosCore/internal/tunpkg"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
)

type independentGuard struct {
	window *tunpkg.Window
	marker *marker.Marker
	block  *guard.ServiceBlock
}

func runGuard() error {
	pkg, err := tunpkg.OpenReserved()
	if err != nil {
		return err
	}
	defer pkg.Close()
	listener, err := winio.ListenPipe(guardPipe, &winio.PipeConfig{
		SecurityDescriptor: "D:P(D;;GA;;;AN)(D;;GA;;;NU)(A;;GA;;;SY)",
		InputBufferSize:    256, OutputBufferSize: 64,
	})
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	context.AfterFunc(ctx, func() { listener.Close() })
	startup := time.AfterFunc(guardTimeout, cancel)
	defer startup.Stop()
	var g independentGuard
	defer g.close()
	for {
		c, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if !verifiedService(c) {
			c.Close()
			continue
		}
		startup.Stop()
		done := g.serve(ctx, c, cancel, pkg.Core())
		c.Close()
		if done || g.block == nil {
			return nil
		}
		// A disconnected service no longer owns a live tunnel. Keep the
		// block, but remove interface permits before accepting a new owner.
		_ = g.block.SetTunnel(windows.GUID{})
	}
}

func (g *independentGuard) close() {
	if g.block != nil {
		_ = g.block.Disarm()
	}
	g.marker.Release()
	if g.window != nil {
		g.window.Close()
	}
}

func (g *independentGuard) attach(ctx context.Context, cancel context.CancelFunc, id tunpkg.WindowID, image string) error {
	if g.block != nil {
		if g.window.ID() != id {
			return network.ErrBusy
		}
		if !g.window.Alive() {
			return network.ErrService
		}
		if err := g.block.SetTunnel(windows.GUID{}); err != nil {
			return err
		}
		return g.block.Verify()
	}
	w, err := tunpkg.OpenWindow(id)
	if err != nil {
		return err
	}
	g.window = w
	g.marker, err = marker.Hold(marker.Block)
	if err != nil {
		return errors.Join(network.ErrBusy, err)
	}
	g.block, err = guard.ArmWorker(image, w.User())
	if err != nil {
		cancel()
		return err
	}
	go watchWindow(ctx, cancel, w, g.block.Lost())
	return nil
}

func watchWindow(ctx context.Context, cancel context.CancelFunc, w *tunpkg.Window, lost <-chan struct{}) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-lost:
			cancel()
			return
		case <-tick.C:
			if !w.Alive() {
				cancel()
				return
			}
		}
	}
}

func (m guardCommand) valid(first bool) bool {
	if first {
		return m.Action == guardJoin && m.Window.PID > 1 && m.Window.Created != 0 && m.Interface == (windows.GUID{})
	}
	if m.Window != (tunpkg.WindowID{}) {
		return false
	}
	switch m.Action {
	case guardTunnel:
		return true
	case guardCheck, guardStop:
		return m.Interface == (windows.GUID{})
	}
	return false
}

func guardReply(c net.Conn, err error) error {
	if e := c.SetWriteDeadline(time.Now().Add(guardTimeout)); e != nil {
		return e
	}
	code := guardOK
	if errors.Is(err, network.ErrBusy) {
		code = guardBusy
	} else if err != nil {
		code = guardFailed
	}
	_, e := c.Write([]byte{code})
	return e
}

func (g *independentGuard) serve(ctx context.Context, c net.Conn, cancel context.CancelFunc, image string) bool {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if c.SetReadDeadline(time.Now().Add(guardTimeout)) != nil {
		return false
	}
	for first := true; ; first = false {
		var cmd guardCommand
		if binary.Read(c, binary.LittleEndian, &cmd) != nil || !cmd.valid(first) {
			return false
		}
		var err error
		switch cmd.Action {
		case guardJoin:
			err = g.attach(ctx, cancel, cmd.Window, image)
			if err == nil {
				err = c.SetReadDeadline(time.Time{})
			}
		case guardCheck:
			err = g.block.Verify()
		case guardTunnel:
			err = g.block.SetTunnel(cmd.Interface)
		case guardStop:
			// Disarm closes Lost too. Keep the pipe until the release
			// result has been sent to the service.
			if !stop() {
				return true
			}
			err = g.block.Disarm()
			if err == nil {
				g.block = nil
				g.marker.Release()
			}
			_ = guardReply(c, err)
			return true
		}
		if guardReply(c, err) != nil || err != nil {
			return false
		}
	}
}
