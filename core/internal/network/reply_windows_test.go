//go:build windows && amd64 && poros_tun_service

package network

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"PorosCore/internal/wintunring"
)

// Drop a reply after the operation has run on the server. Losing the
// transport before the request was read would miss this failure mode.
type dropResponse struct {
	net.Conn
	op operation
}

func (c dropResponse) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n == controlHeader && operation(p[6]) == c.op {
		c.Conn.Close()
		return 0, io.ErrUnexpectedEOF
	}
	return n, err
}

func TestLostControlResponse(t *testing.T) {
	for _, op := range []operation{prepare, activate, release} {
		var server Server
		l := &fakeLease{}
		conn, wait := connect(t, &server, l)
		c, _, err := claim(t.Context(), dropResponse{conn, op}, request())
		if op == prepare {
			if c != nil || !errors.Is(err, ErrCleanup) || !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("lost prepare response: %v", err)
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			err := c.start(t.Context())
			if op == activate && !errors.Is(err, io.ErrUnexpectedEOF) || op == release && err != nil {
				t.Fatalf("activation: %v", err)
			}
			if !errors.Is(c.close(), ErrCleanup) {
				t.Fatal("lost response reported a clean stop")
			}
		}
		wait()
		wantActive := 1
		if op == prepare {
			wantActive = 0
		}
		if l.closes != 1 || l.activations != wantActive || server.status(false) != nil {
			t.Fatalf("late operation %d: %+v", op, l)
		}
		next, done := openChannel(t, &server, new(fakeLease))
		if c != nil && (!errors.Is(c.close(), ErrCleanup) || server.status(false) != ErrBusy) {
			t.Fatal("late stop interfered with a retry")
		}
		if err := next.close(); err != nil {
			t.Fatal(err)
		}
		if err := done(); err != nil {
			t.Fatal(err)
		}
	}
}

type cancelAfterGrant struct {
	net.Conn
	cancel context.CancelFunc
}

func (c cancelAfterGrant) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n == grantSize {
		c.cancel()
	}
	return n, err
}

func TestCancellationDuringGrantHandoff(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var server Server
	l := new(fakeLease)
	conn, wait := connect(t, &server, l)
	c, g, err := claim(ctx, cancelAfterGrant{conn, cancel}, request())
	if err != nil || c == nil || g != (wintunring.Grant{8, 12, 16}) || ctx.Err() == nil {
		t.Fatalf("complete handle transfer discarded: %v %v", g, err)
	}
	if err := c.start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled attempt activated: %v", err)
	}
	wait()
	if l.activations != 0 || l.closes != 1 || server.status(false) != nil {
		t.Fatal("cancellation kept an adapter")
	}
}

func TestMaintenanceWaitsForLostTunnelCleanup(t *testing.T) {
	var server Server
	started, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	l := &fakeLease{onClose: func() {
		close(started)
		<-resume
	}}
	c, wait := openChannel(t, &server, l)
	if err := c.start(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.conn.Close()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("abandoned adapter did not start closing")
	}
	if server.ReserveMaintenance() || server.status(true) != ErrBusy {
		t.Fatal("unconfirmed stop allowed a new owner")
	}
	release()
	wait()
	if !errors.Is(c.close(), ErrCleanup) || l.closes != 1 || !server.ReserveMaintenance() {
		t.Fatal("cleanup failed to release the server")
	}
}
