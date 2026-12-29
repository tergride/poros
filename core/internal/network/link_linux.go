//go:build linux && !android

package network

import (
	"context"
	"errors"
	"fmt"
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

func armGuard(window int) (*net.UnixConn, error) {
	path := guardPath(window)
	if c, err := openControl(path, 'J'); err != nil || c != nil {
		return c, err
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
			return nil, fmt.Errorf("%w: guard authorization timed out", ErrGuardUnconfirmed)
		case <-tick.C:
			if _, err := os.Stat(path + ".fd"); err == nil {
				if c, err := openControl(path, 'J'); c != nil || (err != nil && !errors.Is(err, os.ErrPermission)) {
					return c, err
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
