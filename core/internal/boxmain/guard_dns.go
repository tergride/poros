//go:build (linux && !android) || (darwin && !ios) || poros_pf

package boxmain

import (
	"net/netip"
	"reflect"
	"runtime"
	"slices"
	"strings"

	mDNS "github.com/miekg/dns"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func directResolver(tag string) bool {
	return tag == "dns-direct" || tag == "dns-system" || strings.HasPrefix(tag, "dns-exception-")
}

// System DNS daemons cannot use Poros's socket exceptions. Capture the
// upstream before the TUN publishes its DNS service, excluding the TUN itself.
func prepareGuardDNS(servers []option.DNSServerOptions, tun []netip.Prefix) {
	path := "/etc/resolv.conf"
	if runtime.GOOS == "linux" {
		path = "/run/systemd/resolve/resolv.conf"
	}
	if config, err := mDNS.ClientConfigFromFile(path); err == nil {
		setDirectResolver(servers, tun, config.Servers)
	}
}

func setDirectResolver(servers []option.DNSServerOptions, tun []netip.Prefix, candidates []string) {
	for _, server := range candidates {
		ip, err := netip.ParseAddr(server)
		ip = ip.Unmap()
		if err != nil || !ip.IsGlobalUnicast() || slices.ContainsFunc(tun, func(p netip.Prefix) bool { return p.Contains(ip) }) {
			continue
		}
		for i, s := range servers {
			if s.Type == C.DNSTypeLocal && directResolver(s.Tag) && reflect.DeepEqual(s.Options, &option.LocalDNSServerOptions{}) {
				servers[i].Type = C.DNSTypeUDP
				servers[i].Options = &option.RemoteDNSServerOptions{DNSServerAddressOptions: option.DNSServerAddressOptions{Server: ip.String(), ServerPort: 53}}
			}
		}
		return
	}
}
