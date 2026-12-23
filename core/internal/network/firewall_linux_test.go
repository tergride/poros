//go:build linux && !android

package network

import (
	"net"
	"os"
	"testing"
	"time"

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
	if err = f.conn.CloseLasting(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if err = raw.Control(func(fd uintptr) { markErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MARK, 0) }); err != nil || markErr != nil {
		t.Fatal(err, markErr)
	}
	send(false)
}
