//go:build darwin && !ios

package network

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

type GuardLink struct {
	c         *net.UnixConn
	lost      chan struct{}
	released  atomic.Bool
	path      string
	endpoints atomic.Pointer[PFEndpoints]
}

var activeGuard atomic.Pointer[GuardLink]

func ProtectPath() string { return "" }

func (g *GuardLink) PermitServers(endpoints PFEndpoints) (func(), error) {
	if (endpoints != nil && !endpoints.valid()) || activeGuard.Load() != g {
		return nil, errors.New("invalid or inactive PF endpoints")
	}
	pending := slices.Clone(endpoints)
	if !g.endpoints.CompareAndSwap(nil, &pending) {
		return nil, errors.New("PF session already pending")
	}
	return func() { g.endpoints.CompareAndSwap(&pending, nil) }, nil
}

func macDial(path string, op byte) (*net.UnixConn, error) {
	conn, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, err
	}
	c := conn.(*net.UnixConn)
	c.SetDeadline(time.Now().Add(25 * time.Second))
	if err = peer(c, 0); err == nil {
		_, err = c.Write([]byte{op})
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func openMac(path string, op byte) (*net.UnixConn, error) {
	c, err := macDial(path, op)
	if err != nil {
		return nil, err
	}
	if err = expect(c, 'Y'); err != nil {
		c.Close()
		return nil, err
	}
	c.SetDeadline(time.Time{})
	return c, nil
}

func JoinGuard(window int, start bool) (*GuardLink, error) {
	op := byte('J')
	if start {
		op = 'A'
	}
	c, err := macConnect(context.Background(), window, op)
	if err != nil || c == nil {
		return nil, err
	}
	g := &GuardLink{c: c, path: guardPath(window), lost: make(chan struct{})}
	activeGuard.Store(g)
	go func() {
		g.released.Store(expect(c, 'D') == nil)
		c.Close()
		activeGuard.CompareAndSwap(g, nil)
		close(g.lost)
	}()
	return g, nil
}

func macConnect(ctx context.Context, window int, op byte) (*net.UnixConn, error) {
	if window <= 1 || window != os.Getppid() || Status() != "ready" {
		return nil, errors.New("guard unavailable")
	}
	path := guardPath(window)
	if _, err := os.Lstat(path); err == nil {
		c, err := openMac(path, op)
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, syscall.ECONNREFUSED) && !errors.Is(err, os.ErrNotExist) {
			if op == 'J' && errors.Is(err, io.EOF) {
				return nil, nil
			}
			return nil, err
		}
	}
	if op == 'J' {
		return nil, nil
	}
	cmd, err := authorize(context.Background(), "guard", strconv.Itoa(window))
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	started := time.Now()
	defer func() {
		log.Printf("network helper: authorization and startup took %s", time.Since(started).Round(time.Millisecond))
	}()
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	deadline := time.NewTimer(120 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return nil, ctx.Err()
		case <-done:
			return nil, errors.New("network authorization canceled or unavailable")
		case <-deadline.C:
			_ = cmd.Process.Kill()
			return nil, errors.New("network authorization timed out")
		case <-tick.C:
			if _, err := os.Lstat(path); err == nil {
				c, err := openMac(path, op)
				if err == nil || (!errors.Is(err, syscall.ECONNREFUSED) && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission)) {
					return c, err
				}
			}
		}
	}
}

func (g *GuardLink) Lost() <-chan struct{}    { return g.lost }
func (g *GuardLink) Changed() <-chan struct{} { return nil }
func (g *GuardLink) Reason() string {
	return "PF protection lost; traffic may leave outside the tunnel"
}
func (g *GuardLink) Compatible() bool { return false }
func (g *GuardLink) Close() error     { return g.c.Close() }
func (g *GuardLink) Disarm() error {
	activeGuard.CompareAndSwap(g, nil)
	g.c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := g.c.Write([]byte{'D'}); err != nil {
		return err
	}
	select {
	case <-g.lost:
		if !g.released.Load() {
			return errors.New("PF cleanup not confirmed")
		}
		return nil
	case <-time.After(12 * time.Second):
		return errors.New("PF cleanup timed out")
	}
}

func guardedSocket(ctx context.Context, guarded bool) (*net.UnixConn, error) {
	if !guarded {
		return macConnect(ctx, os.Getppid(), 'U')
	}
	g := activeGuard.Load()
	if g == nil {
		return nil, nil
	}
	endpoints := g.endpoints.Swap(nil)
	if endpoints == nil {
		return nil, errors.New("guarded session missing VPN endpoint")
	}
	op := byte('T')
	if len(*endpoints) == 0 {
		op = 'R'
	}
	c, err := macDial(g.path, op)
	if err != nil {
		return nil, err
	}
	if op == 'T' {
		err = json.NewEncoder(c).Encode(*endpoints)
	}
	if err == nil {
		err = expect(c, 'Y')
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
