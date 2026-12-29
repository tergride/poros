//go:build (linux && !android) || (darwin && !ios)

package boxmain

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"

	"PorosCore/internal/boxbox"

	"github.com/sagernet/sing-box/option"
	"golang.org/x/sys/unix"
)

var testProbe func(int) error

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
		"inbounds":[{"type":"tun","tag":"tun-in","address":["192.0.2.1/29","2001:db8:1::1/64"],"mtu":1500,"auto_route":false}],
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
	t.Run("dual-stack", testHandedOffTraffic)
	if err = box.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); !errors.Is(err, unix.EBADF) {
		t.Fatal("descriptor still open after shutdown")
	}
}
