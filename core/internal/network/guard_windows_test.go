//go:build windows && amd64 && poros_tun_service

package network

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

type fakeGuard struct {
	lost     chan struct{}
	disarmed int
	fail     error
}

func (b *fakeGuard) Lost() <-chan struct{} { return b.lost }
func (b *fakeGuard) Disarm() error         { b.disarmed++; return b.fail }

func guardConnection(t *testing.T, join GuardRequest) (net.Conn, func() error) {
	t.Helper()
	client, server := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- new(Server).Serve(server, nil, join) }()
	t.Cleanup(func() { client.Close(); server.Close() })
	return client, func() error {
		t.Helper()
		select {
		case err := <-done:
			return err
		case <-time.After(2 * time.Second):
			t.Fatal("guard server did not stop")
			return nil
		}
	}
}

func TestGuardLinkCanDetachAndRejoin(t *testing.T) {
	b := &fakeGuard{lost: make(chan struct{})}
	for _, start := range []bool{true, false} {
		c, wait := guardConnection(t, func(arm bool) (GuardLease, error) {
			if arm != start {
				return nil, ErrProtocol
			}
			return b, nil
		})
		l, err := joinGuard(t.Context(), c, start)
		if err != nil || l == nil {
			t.Fatalf("attach %t: %v", start, err)
		}
		if start {
			if err = l.Close(); err != nil {
				t.Fatal(err)
			}
		} else if err = l.Disarm(); err != nil {
			t.Fatal(err)
		}
		if err := wait(); err != nil {
			t.Fatal(err)
		}
		if (start && b.disarmed != 0) || (!start && b.disarmed != 1) {
			t.Fatalf("release count %d", b.disarmed)
		}
	}
}

func TestGuardControlRequiresThisConnection(t *testing.T) {
	for _, correct := range []bool{false, true} {
		b := &fakeGuard{lost: make(chan struct{})}
		c, wait := guardConnection(t, func(bool) (GuardLease, error) { return b, nil })
		s := channel{conn: c}
		if _, err := s.call(t.Context(), armGuard, nil); err != nil {
			t.Fatal(err)
		}
		m := message{op: release, id: s.id}
		if correct {
			m.op = activate
		} else {
			m.id[3] ^= 1
		}
		if err := m.write(c, false); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(wait(), ErrProtocol) || b.disarmed != 0 {
			t.Fatal("invalid command removed protection")
		}
	}
}

func TestGuardControlHandlesLossAndUnconfirmedStop(t *testing.T) {
	for _, loss := range []bool{true, false} {
		b := &fakeGuard{lost: make(chan struct{}), fail: errors.New("private reason")}
		c, wait := guardConnection(t, func(bool) (GuardLease, error) { return b, nil })
		l, err := joinGuard(t.Context(), c, true)
		if err != nil {
			t.Fatal(err)
		}
		if loss {
			close(b.lost)
			select {
			case <-l.Lost():
			case <-time.After(time.Second):
				t.Fatal("lost protection was not reported")
			}
			_ = wait()
			if b.disarmed != 0 {
				t.Fatal("loss was treated as a stop")
			}
		} else {
			if err = l.Disarm(); !errors.Is(err, ErrCleanup) || errors.Is(err, b.fail) {
				t.Fatalf("release: %v", err)
			}
			if !errors.Is(wait(), b.fail) || b.disarmed != 1 {
				t.Fatal("release failure not retained")
			}
		}
	}
}

func TestGuardControlDoesNotArmOnLookup(t *testing.T) {
	for _, tt := range []struct {
		start       bool
		cause, want error
	}{{false, nil, nil}, {true, nil, ErrGuardUnconfirmed}, {true, ErrBusy, ErrBusy}, {true, ErrUnsupported, ErrUnsupported}, {false, ErrCleanup, ErrGuardUnconfirmed}} {
		c, wait := guardConnection(t, func(arm bool) (GuardLease, error) {
			if arm != tt.start {
				return nil, ErrProtocol
			}
			return nil, tt.cause
		})
		if l, err := joinGuard(t.Context(), c, tt.start); l != nil || !errors.Is(err, tt.want) {
			t.Fatalf("start %v, got %v, want %v", tt.start, err, tt.want)
		}
		_ = wait()
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c, wait := guardConnection(t, nil)
	if _, err := joinGuard(ctx, c, true); !errors.Is(err, ErrGuardUnconfirmed) {
		t.Fatal(err)
	}
	_ = wait()
}

func TestGuardControlRejectsExtraParameters(t *testing.T) {
	for _, op := range []operation{findGuard, armGuard} {
		m := message{op: op}
		if m.validSize(1, false) {
			t.Fatal("guard accepted a payload")
		}
		m.id = ticket{9}
		if m.validSize(0, false) || m.validSize(1, true) {
			t.Fatal("guard accepted a caller's ticket or unexpected data")
		}
		m.code = absent
		if m.validSize(0, true) != (op == findGuard) {
			t.Fatal("invalid absent response")
		}
	}
}
