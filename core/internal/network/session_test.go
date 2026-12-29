//go:build (linux && !android) || (darwin && !ios)

package network

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func sessionPair(t *testing.T) (*Session, *net.UnixConn) {
	t.Helper()
	addr := &net.UnixAddr{Name: testGuardSocket(t), Net: "unix"}
	listener, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(2 * time.Second))
	conn, err := net.DialUnix("unix", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	peer, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Close() })
	peer.SetDeadline(time.Now().Add(3 * time.Second))
	return &Session{conn: conn, lost: make(chan struct{}), FD: -1}, peer
}

func TestSessionReleaseConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reply     []byte
		confirmed bool
	}{
		{"closed", nil, false},
		{"wrong", []byte{3}, false},
		{"trailing", []byte{4, 3}, false},
		{"removed", []byte{4}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, peer := sessionPair(t)
			ready := make(chan error, 1)
			go func() { ready <- s.Activate() }()
			if err := expect(peer, 2); err != nil {
				t.Fatal(err)
			}
			if _, err := peer.Write([]byte{3}); err != nil {
				t.Fatal(err)
			}
			if err := <-ready; err != nil {
				t.Fatal(err)
			}
			stopped := make(chan error, 1)
			go func() { stopped <- s.Close() }()
			var extra [1]byte
			if n, err := peer.Read(extra[:]); n != 0 || err != io.EOF {
				t.Fatalf("stop signal: n=%d err=%v", n, err)
			}
			if len(tc.reply) > 0 {
				if _, err := peer.Write(tc.reply); err != nil {
					t.Fatal(err)
				}
			}
			peer.Close()
			select {
			case err := <-stopped:
				if (err == nil) != tc.confirmed {
					t.Fatalf("release confirmed=%t, want %t (%v)", err == nil, tc.confirmed, err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no session release result")
			}
		})
	}
}

func TestSessionCloseSharesHelperResult(t *testing.T) {
	s, _ := sessionPair(t)
	s.done = make(chan error, 1)
	want := errors.New("cleanup failed")
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- s.Close() }()
	}
	s.done <- want
	for range 2 {
		select {
		case got := <-results:
			if !errors.Is(got, want) {
				t.Fatalf("helper exit: %v", got)
			}
		case <-time.After(time.Second):
			t.Fatal("the second caller waited for another helper exit")
		}
	}
}
