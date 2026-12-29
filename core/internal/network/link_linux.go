//go:build linux && !android

package network

import (
	"context"
	"errors"
	"net"
	"os"
	"time"
)

const (
	guardReplyTimeout   = 4 * time.Second
	guardReleaseTimeout = 4 * time.Second
)

type GuardLink struct{ guardChannel }

func ProtectPath() string {
	if g := activeGuard.Load(); g != nil {
		return g.path + ".fd"
	}
	return ""
}

func JoinGuard(window int, start bool) (*GuardLink, error) {
	if window <= 1 || window != os.Getppid() || Status() != "ready" {
		return nil, errors.New("guard unavailable")
	}
	path := guardPath(window)
	join := func() (*GuardLink, error) {
		c, err := openControl(path, 'J')
		if err != nil || c == nil {
			return nil, err
		}
		return bindGuard(c, path), nil
	}
	if g, err := join(); err != nil || g != nil || !start {
		return g, err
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
				if g, err := join(); g != nil || (err != nil && !errors.Is(err, os.ErrPermission)) {
					return g, err
				}
			}
		}
	}
}

func guardedSocket(context.Context, bool) (*net.UnixConn, error) {
	if g := activeGuard.Load(); g != nil {
		return dialGuard(g.path, 'T')
	}
	return nil, nil
}
