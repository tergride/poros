//go:build linux && !android

package network

import (
	"context"
	"errors"
	"net"
	"os"
	"sync/atomic"
	"time"
)

type GuardLink struct {
	c    *net.UnixConn
	lost chan struct{}
	path string
}

var activeGuard atomic.Pointer[GuardLink]

func ProtectPath() string {
	if g := activeGuard.Load(); g != nil {
		return g.path + ".fd"
	}
	return ""
}

func dialGuard(path string, op byte) (*net.UnixConn, error) {
	conn, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, err
	}
	c := conn.(*net.UnixConn)
	c.SetDeadline(time.Now().Add(4 * time.Second))
	if err = peer(c, 0); err == nil {
		_, err = c.Write([]byte{op})
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func JoinGuard(window int, start bool) (*GuardLink, error) {
	if window <= 1 || window != os.Getppid() || Status() != "ready" {
		return nil, errors.New("guard unavailable")
	}
	path := guardPath(window)
	join := func() *GuardLink {
		c, err := dialGuard(path, 'J')
		if err != nil {
			return nil
		}
		if expect(c, 'Y') != nil {
			c.Close()
			return nil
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
		return g
	}
	if g := join(); g != nil || !start {
		return g, nil
	}
	cmd, err := authorize(context.Background(), "guard", "")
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
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return nil, errors.New("guard authorization canceled or unavailable")
		case <-deadline.C:
			_ = cmd.Process.Kill()
			return nil, errors.New("guard authorization timed out")
		case <-tick.C:
			if _, err := os.Stat(path + ".fd"); err == nil {
				if g := join(); g != nil {
					return g, nil
				}
			}
		}
	}
}

func (g *GuardLink) Lost() <-chan struct{}    { return g.lost }
func (g *GuardLink) Changed() <-chan struct{} { return nil }
func (g *GuardLink) Reason() string {
	return "network helper stopped; traffic may leave outside the tunnel"
}
func (g *GuardLink) Compatible() bool  { return false }
func (g *GuardLink) KeepFor(int) error { return errors.New("guard handover unavailable") }
func (g *GuardLink) Close() error      { return g.c.Close() }
func (g *GuardLink) Disarm() error {
	activeGuard.CompareAndSwap(g, nil)
	g.c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := g.c.Write([]byte{'D'}); err != nil {
		return err
	}
	select {
	case <-g.lost:
		return nil
	case <-time.After(4 * time.Second):
		return errors.New("guard did not stop")
	}
}

func guardedSocket() (*net.UnixConn, error) {
	if g := activeGuard.Load(); g != nil {
		return dialGuard(g.path, 'T')
	}
	return nil, nil
}
