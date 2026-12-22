//go:build darwin && cgo && !ios

package network

import (
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Only documentation networks and a reserved suffix on disposable runners.
// Do not install a default route or publish a catch-all resolver here.
func TestScopedUtun(t *testing.T) {
	if os.Getenv("POROS_TEST_SCOPED_UTUN") != "1" {
		t.Skip("requires a disposable Mac")
	}
	if os.Geteuid() != 0 || os.Getenv("SUDO_UID") == "" {
		t.Fatal("expected sudo")
	}
	r := Request{MTU: 1500, V4: netip.MustParsePrefix("192.0.2.1/29"), V6: netip.MustParsePrefix("2001:db8:1::1/64")}
	fd, name, err := device(r)
	if err != nil {
		t.Fatal("create test utun:", err)
	}
	defer func() {
		if fd >= 0 {
			unix.Close(fd)
		}
	}()
	var u rollback
	defer func() { u.undo() }()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	for _, cidr := range []string{"198.51.100.0/24", "2001:db8:2::/64"} {
		p := netip.MustParsePrefix(cidr)
		if err := addRoute(name, p); err != nil {
			t.Fatal("test route:", err)
		}
		family := "-inet"
		if p.Addr().Is6() {
			family = "-inet6"
		}
		output, err := exec.CommandContext(ctx, "/sbin/route", "-n", "get", family, p.Addr().Next().String()).Output()
		if err != nil || !strings.Contains(string(output), "interface: "+name+"\n") {
			t.Fatalf("%s not routed over test utun: %v", family, err)
		}
	}
	const suffix = "poros-network.invalid"
	server := r.V4.Addr().Next().String()
	if err := publishDNS(server, suffix, &u); err != nil {
		t.Fatal(err)
	}
	waitDNS := func(want bool) {
		t.Helper()
		for range 40 {
			output, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--dns").Output()
			if err != nil {
				t.Fatal(err)
			}
			present := strings.Contains(string(output), suffix)
			if present == want && (!want || strings.Contains(string(output), server)) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("temporary resolver presence did not become %t", want)
	}
	waitDNS(true)
	if err := u.undo(); err != nil {
		t.Fatal(err)
	}
	u = nil
	waitDNS(false)
	unix.Close(fd)
	fd = -1
	for range 50 {
		if _, err := net.InterfaceByName(name); err != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("utun survived close")
}
