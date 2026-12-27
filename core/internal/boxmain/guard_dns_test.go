//go:build (linux && !android) || (darwin && !ios) || poros_pf

package boxmain

import (
	"net/netip"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func TestGuardDirectResolver(t *testing.T) {
	servers := []option.DNSServerOptions{
		{Tag: "dns-direct", Type: C.DNSTypeLocal, Options: &option.LocalDNSServerOptions{}},
		{Tag: "dns-remote", Type: C.DNSTypeLocal, Options: &option.LocalDNSServerOptions{}},
		{Tag: "dns-system", Type: C.DNSTypeLocal, Options: &option.LocalDNSServerOptions{PreferGo: true}},
		{Tag: "dns-exception-1", Type: C.DNSTypeTLS, Options: &option.RemoteTLSDNSServerOptions{}},
	}
	tun := []netip.Prefix{netip.MustParsePrefix("172.19.1.1/24"), netip.MustParsePrefix("fdfe::1/96")}
	setDirectResolver(servers, tun, []string{"127.0.0.53", "::1", "fdfe::2", "172.19.1.2", "::ffff:172.19.1.2", "bad"})
	if servers[0].Type != C.DNSTypeLocal {
		t.Fatal("selected a stub or the TUN itself")
	}
	setDirectResolver(servers, tun, []string{"192.168.0.1"})
	direct, ok := servers[0].Options.(*option.RemoteDNSServerOptions)
	if !ok || servers[0].Type != C.DNSTypeUDP || direct.Server != "192.168.0.1" || direct.ServerPort != 53 {
		t.Fatalf("unexpected direct resolver: %+v", servers[0])
	}
	if servers[1].Type != C.DNSTypeLocal || servers[2].Type != C.DNSTypeLocal || servers[3].Type != C.DNSTypeTLS {
		t.Fatal("changed the VPN or a custom resolver")
	}
}
