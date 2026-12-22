package engine

import (
	"net"
	"net/netip"
	"strings"
)

// Keep diagnostics independent of the profile contents and the names of
// other interfaces. This check grants no privileges and changes no routes.
func tunPreflight(s Settings) string {
	missing := tunRequirements()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		missing = append(missing, "interface check unavailable")
	} else {
		options := tunOf(s)
		if conflictsWithTun(addresses, options.Address4, options.Address6) {
			missing = append(missing, "TUN subnet conflict")
		}
	}
	return strings.Join(missing, ", ")
}

func conflictsWithTun(addresses []net.Addr, networks ...netip.Prefix) bool {
	for _, address := range addresses {
		assigned, err := netip.ParsePrefix(address.String())
		if err != nil {
			continue
		}
		for _, prefix := range networks {
			if assigned.Overlaps(prefix) {
				return true
			}
		}
	}
	return false
}
