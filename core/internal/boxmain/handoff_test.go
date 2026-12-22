//go:build (linux && !android) || (darwin && !ios)

package boxmain

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"PorosCore/internal/boxbox"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/inbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	tunin "github.com/sagernet/sing-box/protocol/tun"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/service"
	"golang.org/x/sys/unix"
)

// This test double is scoped to the TUN inbound. An unexpected platform
// call should fail the test, not change the behavior of other components.
type externalTunTest struct {
	adapter.PlatformInterface
	fd   int
	name string
}

func (*externalTunTest) UsePlatformInterface() bool                             { return true }
func (*externalTunTest) UnderNetworkExtension() bool                            { return false }
func (*externalTunTest) UnderAppStore() bool                                    { return false }
func (*externalTunTest) UsePlatformAutoRedirect() bool                          { return false }
func (*externalTunTest) ProcessPlatformOptions(option.TunPlatformOptions) error { return nil }

func (p *externalTunTest) OpenInterface(options *tun.Options, _ option.TunPlatformOptions) (tun.Tun, error) {
	if p.fd < 3 || options.Name != p.name || options.AutoRoute {
		return nil, errors.New("unexpected external interface request")
	}
	options.FileDescriptor = p.fd
	options.EXP_ExternalConfiguration = true
	device, err := tun.New(*options)
	if err == nil {
		p.fd = -1
	}
	return device, err
}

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
	p := &externalTunTest{fd: fd}
	defer func() {
		if p.fd >= 0 {
			_ = unix.Close(p.fd)
		}
	}()
	p.name, err = handedOffName(fd)
	if err != nil || p.name == "" {
		t.Fatalf("invalid interface: %v", err)
	}
	iface, err := net.InterfaceByName(p.name)
	if err != nil || iface.Index <= 0 || iface.Flags&net.FlagUp == 0 {
		t.Fatalf("test interface is not up: %v", err)
	}
	ctx, cancel := context.WithCancel(newBoxContext())
	defer cancel()
	registry := service.FromContext[adapter.InboundRegistry](ctx).(*inbound.Registry)
	inbound.Register[option.TunInboundOptions](registry, C.TypeTun, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.TunInboundOptions) (adapter.Inbound, error) {
		local := service.ContextWith[adapter.PlatformInterface](service.ExtendContext(ctx), p)
		return tunin.NewInbound(local, router, logger, tag, options)
	})
	opts, err := parseConfig(ctx, []byte(`{
		"inbounds":[{"type":"tun","tag":"tun-in","address":["192.0.2.1/29"],"mtu":1500,"auto_route":false}],
		"outbounds":[{"type":"direct","tag":"local"}],
		"route":{"rules":[{"inbound":["tun-in"],"action":"route","outbound":"local","override_address":"127.0.0.1"}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	opts.Inbounds[0].Options.(*option.TunInboundOptions).InterfaceName = p.name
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
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	target := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 5), Port: server.LocalAddr().(*net.UDPAddr).Port}
	client, err := net.DialUDP("udp4", nil, target)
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
