//go:build (linux && !android) || (darwin && !ios)

package boxmain

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"PorosCore/internal/boxbox"

	"github.com/sagernet/sing-box/option"
	"golang.org/x/sys/unix"
)

var testProbe func(int) error
var testDualStack func(*testing.T)

func TestExternalTunHandoff(t *testing.T) {
	if os.Getenv("POROS_TEST_TUN_HANDOFF") != "1" {
		t.Skip("requires an isolated test network and socket on stdin")
	}
	if os.Geteuid() == 0 {
		t.Fatal("the core must not run as root")
	}
	var payload [2]byte
	control := make([]byte, unix.CmsgSpace(4))
	n, used, flags, _, err := unix.Recvmsg(0, payload[:], control, 0)
	if err != nil || n != 1 || payload[0] != 1 || flags&(unix.MSG_CTRUNC|unix.MSG_TRUNC) != 0 {
		t.Fatalf("invalid descriptor transfer: %v", err)
	}
	messages, err := unix.ParseSocketControlMessage(control[:used])
	if err != nil || len(messages) != 1 {
		t.Fatalf("expected one control message: %v", err)
	}
	fds, err := unix.ParseUnixRights(&messages[0])
	if err != nil || len(fds) != 1 || fds[0] < 3 {
		t.Fatalf("expected one descriptor: %v", err)
	}
	fd := fds[0]
	unix.CloseOnExec(fd)
	p := &externalTun{fd: fd}
	defer func() {
		if p.fd >= 0 {
			_ = unix.Close(p.fd)
		}
	}()
	p.name, err = handedOffName(fd)
	if err == nil && testProbe != nil {
		err = testProbe(fd)
	}
	if err != nil || p.name == "" {
		t.Fatalf("invalid interface: %v", err)
	}
	iface, err := net.InterfaceByName(p.name)
	if err != nil || iface.Index <= 0 || iface.Flags&net.FlagUp == 0 {
		t.Fatalf("test interface is not up: %v", err)
	}
	ctx, cancel := context.WithCancel(newBoxContext())
	defer cancel()
	if err := RegisterTunnel(ctx, p.name, p.open); err != nil {
		t.Fatal(err)
	}
	opts, err := parseConfig(ctx, []byte(`{
		"inbounds":[{"type":"tun","tag":"tun-in","address":["192.0.2.1/29"],"mtu":1500,"auto_route":false}],
		"outbounds":[{"type":"direct","tag":"local"}],
		"dns":{"servers":[{"type":"hosts","tag":"test-dns","predefined":{"poros.example":["192.0.2.77","2001:db8::77"]}}]},
		"route":{"rules":[
			{"inbound":["tun-in"],"port":53,"action":"hijack-dns"},
			{"inbound":["tun-in"],"action":"route","outbound":"local","override_address":"127.0.0.1"}
		]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	spec := opts.Inbounds[0].Options.(*option.TunInboundOptions)
	spec.InterfaceName = p.name
	if testDualStack != nil {
		spec.Address = append(spec.Address, netip.MustParsePrefix("2001:db8:1::1/64"))
	}
	box, err := boxbox.New(boxbox.Options{Context: ctx, Options: *opts})
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Start(); err != nil {
		t.Fatal(err)
	}
	if p.fd != -1 {
		_ = box.Close()
		t.Fatal("the inbound did not take ownership")
	}
	t.Run("datagram", testHandedOffDatagram)
	if testDualStack != nil {
		t.Run("dual-stack", testDualStack)
	}
	if err = box.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); !errors.Is(err, unix.EBADF) {
		t.Fatal("descriptor still open after shutdown")
	}
}

// Only the isolated test network owns 192.0.2.0/29. A datagram addressed to
// its remote end reaches loopback only through the inbound's override rule.
func testHandedOffDatagram(t *testing.T) {
	testHandedOffUDP(t, "udp4", net.IPv4(192, 0, 2, 5))
}

func testHandedOffUDP(t *testing.T, network string, ip net.IP) {
	t.Helper()
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	target := &net.UDPAddr{IP: ip, Port: server.LocalAddr().(*net.UDPAddr).Port}
	client, err := net.DialUDP(network, nil, target)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	deadline := time.Now().Add(4 * time.Second)
	_ = server.SetDeadline(deadline)
	_ = client.SetDeadline(deadline)
	if _, err := client.Write([]byte("request")); err != nil {
		t.Fatal(err)
	}
	var b [32]byte
	n, peer, err := server.ReadFromUDP(b[:])
	if err != nil || string(b[:n]) != "request" {
		t.Fatalf("request did not reach loopback: %v", err)
	}
	if _, err := server.WriteToUDP([]byte("reply"), peer); err != nil {
		t.Fatal(err)
	}
	n, err = client.Read(b[:])
	if err != nil || string(b[:n]) != "reply" {
		t.Fatalf("reply did not reach the tunnel client: %v", err)
	}
}
