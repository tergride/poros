//go:build linux && !android

package boxmain

import (
	"context"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLinuxNetworkSession(t *testing.T) {
	if os.Getenv("POROS_TEST_NETWORK") != "1" {
		t.Skip("requires an isolated network with a private resolver")
	}
	links, err := net.Interfaces()
	_, labErr := net.InterfaceByName("lab0")
	if os.Geteuid() == 0 || err != nil || labErr != nil || len(links) != 2 {
		t.Fatal("expected an unprivileged user in a separate network namespace")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	defer cancel()
	box, stop, s, err := CreateNetwork(ctx, []byte(`{
      "inbounds":[{"type":"tun","tag":"tun-in","interface_name":"poros-net","address":["172.19.1.1/24","fdfe:dcba:9877::1/96"],"mtu":1500,"auto_route":true,"strict_route":true,"route_exclude_address":["172.16.0.0/12","fc00::/7"]}],
      "outbounds":[{"type":"direct","tag":"local"}],
      "dns":{"servers":[{"type":"hosts","tag":"local-dns","predefined":{"poros.example":"192.0.2.77"}}]},
      "route":{"auto_detect_interface":true,"rules":[{"inbound":["tun-in"],"action":"route","outbound":"local","override_address":"127.0.0.1"}]}
    }`), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		if err := box.Close(); err != nil {
			t.Error(err)
		}
		if err := s.Close(); err != nil {
			t.Error(err)
		}
		if _, err := net.InterfaceByName("poros-net"); err == nil {
			t.Error("interface survived shutdown")
		}
	}()
	monitor := box.Network().InterfaceMonitor()
	if monitor == nil || !slices.Contains(monitor.MyInterfaces(), "poros-net") {
		t.Fatal("local DNS must exclude the helper-managed interface")
	}
	t.Run("datagram", testHandedOffDatagram)
	out, err := exec.CommandContext(ctx, "/usr/bin/resolvectl", "query", "-4", "poros.example").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "192.0.2.77") {
		t.Fatalf("no DNS answer through tunnel: %v %s", err, out)
	}
}
