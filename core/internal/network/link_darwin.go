//go:build darwin && !ios

package network

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
)

type GuardLink struct {
	c         *net.UnixConn
	lost      chan struct{}
	path      string
	endpoints atomic.Pointer[PFEndpoints]
}

var activeGuard atomic.Pointer[GuardLink]

func ProtectPath() string { return "" }

func (g *GuardLink) PermitServers(endpoints PFEndpoints) (func(), error) {
	if !endpoints.valid() || activeGuard.Load() != g {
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

func joinMac(path string, op byte) (*GuardLink, error) {
	c, err := macDial(path, op)
	if err != nil {
		return nil, err
	}
	if err = expect(c, 'Y'); err != nil {
		c.Close()
		return nil, err
	}
	c.SetDeadline(time.Time{})
	g := &GuardLink{c: c, path: path, lost: make(chan struct{})}
	activeGuard.Store(g)
	go func() {
		var buf [1]byte
		c.Read(buf[:])
		c.Close()
		activeGuard.CompareAndSwap(g, nil)
		close(g.lost)
	}()
	return g, nil
}

func JoinGuard(window int, start bool) (*GuardLink, error) {
	if window <= 1 || window != os.Getppid() || Status() != "ready" {
		return nil, errors.New("guard unavailable")
	}
	path := guardPath(window)
	if _, err := os.Lstat(path); err == nil {
		if g, err := joinMac(path, 'J'); err == nil {
			return g, nil
		}
	}
	if !start {
		return nil, nil
	}
	cmd, err := authorize(context.Background(), "guard", strconv.Itoa(window))
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	deadline := time.NewTimer(120 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return nil, errors.New("PF authorization canceled or unavailable")
		case <-deadline.C:
			_ = cmd.Process.Kill()
			return nil, errors.New("PF authorization timed out")
		case <-tick.C:
			if _, err := os.Lstat(path); err == nil {
				g, err := joinMac(path, 'A')
				if err == nil {
					return g, nil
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
		return nil
	case <-time.After(12 * time.Second):
		return errors.New("PF cleanup timed out")
	}
}

func guardedSocket() (*net.UnixConn, error) {
	g := activeGuard.Load()
	if g == nil {
		return nil, nil
	}
	endpoints := g.endpoints.Swap(nil)
	if endpoints == nil {
		return nil, errors.New("guarded session missing VPN endpoint")
	}
	c, err := macDial(g.path, 'T')
	if err != nil {
		return nil, err
	}
	if err = json.NewEncoder(c).Encode(*endpoints); err == nil {
		err = expect(c, 'Y')
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
