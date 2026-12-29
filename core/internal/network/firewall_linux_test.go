//go:build linux && !android

package network

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sagernet/nftables"
	"golang.org/x/sys/unix"
)

func TestIsolatedLinuxGuard(t *testing.T) {
	if os.Getenv("POROS_TEST_GUARD") != "1" {
		t.Skip("requires a disposable network namespace")
	}
	here, err := os.Readlink("/proc/self/ns/net")
	host, hostErr := os.Readlink("/proc/1/ns/net")
	links, linkErr := net.Interfaces()
	if err != nil || hostErr != nil || linkErr != nil || here == host || len(links) != 2 || links[1].Name != "lab0" {
		t.Fatal("not an isolated guard test")
	}
	transport, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(198, 51, 100, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	send := func(blocked bool) {
		t.Helper()
		_, err := transport.WriteToUDP([]byte("probe"), &net.UDPAddr{IP: net.IPv4(198, 51, 100, 2), Port: 443})
		if (err != nil) != blocked {
			t.Fatalf("expected blocked=%v: %v", blocked, err)
		}
	}
	send(false)
	f, err := blockTraffic(uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	defer f.conn.CloseLasting()
	send(true)
	var inspector nftables.Conn
	if _, err := inspector.ListTableOfFamily(guardTable, nftables.TableFamilyINet); err != nil {
		t.Fatalf("cannot see the active guard table: %v", err)
	}
	for _, port := range []int{443, 53, 853} {
		_, err = transport.WriteToUDP([]byte("probe"), &net.UDPAddr{IP: net.IPv4(192, 168, 77, 2), Port: port})
		if (err != nil) != (port != 443) {
			t.Fatalf("LAN port %d: %v", port, err)
		}
	}
	if other, err := blockTraffic(uint32(os.Getuid())); err == nil {
		other.conn.CloseLasting()
		t.Fatal("replaced existing guard")
	}
	var u rollback
	if err = f.allowLink("lab0", &u); err != nil {
		t.Fatal(err)
	}
	send(false)
	if err = u.undo(); err != nil {
		t.Fatal(err)
	}
	send(true)
	raw, _ := transport.SyscallConn()
	var markErr error
	if err = raw.Control(func(fd uintptr) { markErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MARK, int(f.mark)) }); err != nil || markErr != nil {
		t.Fatal(err, markErr)
	}
	send(false)
	if err = raw.Control(func(fd uintptr) { markErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MARK, 0) }); err != nil || markErr != nil {
		t.Fatal(err, markErr)
	}
	releaseIsolatedGuard(t, f, func() { send(true) })
	send(false)
}

// Exercise the real control socket and firewall in the disposable namespace.
func releaseIsolatedGuard(t *testing.T, f *firewall, stillBlocked func()) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "guard")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(3 * time.Second))
	serve := func(dropReply bool) error {
		c, err := listener.AcceptUnix()
		if err != nil {
			return err
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		if err := expect(c, 'J'); err != nil {
			return err
		}
		if dropReply {
			return nil
		}
		if err := writeControl(c, 'Y'); err != nil {
			return err
		}
		if err := expect(c, 'D'); err != nil {
			return err
		}
		return finishGuard(c, f.release)
	}
	done := make(chan error, 1)
	go func() { done <- serve(true) }()
	c, err := openControl(path, 'J')
	if serverErr := <-done; serverErr != nil || c != nil || !errors.Is(err, ErrGuardUnconfirmed) {
		t.Fatalf("lost initial reply: client=%v, server=%v", err, serverErr)
	}
	stillBlocked()
	go func() { done <- serve(false) }()
	c, err = openControl(path, 'J')
	if err != nil || c == nil {
		t.Fatalf("join: %v", err)
	}
	err = bindGuard(c, path).Disarm()
	if serverErr := <-done; err != nil || serverErr != nil {
		t.Fatalf("client: %v, cleanup: %v", err, serverErr)
	}
}
