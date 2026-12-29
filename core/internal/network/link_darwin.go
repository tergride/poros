//go:build darwin && !ios

package network

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
)

const (
	guardReplyTimeout   = 25 * time.Second
	guardReleaseTimeout = 12 * time.Second
)

type GuardLink struct {
	guardChannel
	endpoints atomic.Pointer[PFEndpoints]
}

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

func JoinGuard(window int, start bool) (*GuardLink, error) {
	op := byte('J')
	if start {
		op = 'A'
	}
	c, err := macConnect(context.Background(), window, op)
	if err != nil || c == nil {
		return nil, err
	}
	return bindGuard(c, guardPath(window)), nil
}

func macConnect(ctx context.Context, window int, op byte) (*net.UnixConn, error) {
	if window <= 1 || window != os.Getppid() || Status() != "ready" {
		return nil, errors.New("guard unavailable")
	}
	path := guardPath(window)
	c, err := openControl(path, op)
	if err == nil || !noListener(err) || op == 'J' {
		return c, err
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
				c, err := openControl(path, op)
				if err == nil || (!noListener(err) && !errors.Is(err, os.ErrPermission)) {
					return c, err
				}
			}
		}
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
	c, err := dialGuard(g.path, op)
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
