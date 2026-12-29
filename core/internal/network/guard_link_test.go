//go:build (linux && !android) || (darwin && !ios)

package network

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGuardLookupReply(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		op          byte
		active, ok  bool
	}{
		{"joined", "Y", 'J', true, true},
		{"idle", "N", 'J', false, true},
		{"closed", "", 'J', false, false},
		{"busy", "B", 'J', false, false},
		{"trailing", "NY", 'J', false, false},
		{"notArmed", "N", 'A', false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			server.SetDeadline(time.Now().Add(2 * time.Second))
			go func() {
				defer server.Close()
				if tc.reply != "" {
					server.Write([]byte(tc.reply))
				}
			}()
			got, err := readGuardReply(client, tc.op)
			if got != tc.active || (err == nil) != tc.ok {
				t.Fatalf("active=%v, error=%v", got, err)
			}
		})
	}
}

func testGuardSocket(t *testing.T) string {
	t.Helper()
	// The default temporary path on macOS may exceed the Unix socket path limit.
	dir, err := os.MkdirTemp("/tmp", "guard-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(dir) })
	return filepath.Join(dir, "control")
}

func TestGuardLookupWithoutListener(t *testing.T) {
	path := testGuardSocket(t)
	if c, err := openControl(path, 'J'); err != nil || c != nil {
		t.Fatalf("lookup should recognize a missing listener: %v", err)
	}
	if err := checkGuardAbsent(path); err != nil {
		t.Fatalf("absent helper: %v", err)
	}
	if c, err := openControl(path, 'A'); err == nil || c != nil || errors.Is(err, ErrGuardUnconfirmed) {
		t.Fatal("activation must not succeed without a listener")
	}
}

func TestGuardChangedInstallation(t *testing.T) {
	path := testGuardSocket(t)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(2 * time.Second))
	if err = checkGuardAbsent(path); !errors.Is(err, ErrGuardUnconfirmed) {
		t.Fatalf("live helper reported absent: %v", err)
	}
	conn, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(time.Second))
	if n, err := conn.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Fatalf("sent a command with an unverified installation: %d bytes, %v", n, err)
	}
}

func TestGuardRejectsUnprivilegedListener(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires an unprivileged user")
	}
	path := testGuardSocket(t)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(2 * time.Second))
	if c, err := openControl(path, 'J'); !errors.Is(err, ErrGuardUnconfirmed) || c != nil || noListener(err) {
		t.Fatalf("untrusted listener treated as ready or absent: %v", err)
	}
	c, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(time.Second))
	if n, err := c.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Fatalf("sent a command before verifying the helper: %d bytes, %v", n, err)
	}
}

func TestGuardReplacementSurvivesOldChannelLoss(t *testing.T) {
	first, owner := net.Pipe()
	old := bindGuard(first, "old")
	defer old.Close()
	second, peer := net.Pipe()
	defer peer.Close()
	next := bindGuard(second, "new")
	defer next.Close()
	owner.Close()
	select {
	case <-old.Lost():
		if activeGuard.Load() != next {
			t.Fatal("detaching the previous guard cleared its replacement")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("loss was not reported")
	}
}

func TestGuardEndWithClosedPeer(t *testing.T) {
	client, peer := net.Pipe()
	defer client.Close()
	peer.Close()
	if err := guardEnd(client); err != nil {
		t.Fatal(err)
	}
}

func TestGuardReleaseConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		confirmed   bool
	}{
		{"closed", "", false},
		{"unexpected", "N", false},
		{"trailing", "DN", false},
		{"removed", "D", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer server.Close()
			server.SetDeadline(time.Now().Add(2 * time.Second))
			g := bindGuard(client, "test")
			defer g.Close()
			done := make(chan error, 1)
			go func() { done <- g.Disarm() }()
			if err := expect(server, 'D'); err != nil {
				t.Fatal(err)
			}
			if tc.reply != "" {
				server.Write([]byte(tc.reply))
			}
			server.Close()
			select {
			case err := <-done:
				if (err == nil) != tc.confirmed {
					t.Fatalf("release confirmed=%t, want %t (%v)", err == nil, tc.confirmed, err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("release did not finish")
			}
			if activeGuard.Load() != nil {
				t.Fatal("disconnected guard still in use")
			}
		})
	}
}
