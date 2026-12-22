//go:build linux && !android

package engine

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Never resolve privileged tools through PATH. Check the actual binary and
// each parent, including /usr, without following symbolic links.
func trustedTool(path string, setuid bool, stat func(string, *unix.Stat_t) error) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return false
	}
	for p := path; ; p = filepath.Dir(p) {
		var metadata unix.Stat_t
		if stat(p, &metadata) != nil || metadata.Uid != 0 || metadata.Mode&0022 != 0 {
			return false
		}
		if p == path {
			if metadata.Mode&unix.S_IFMT != unix.S_IFREG || metadata.Mode&0001 == 0 ||
				(metadata.Mode&unix.S_ISUID != 0) != setuid || metadata.Mode&unix.S_ISGID != 0 {
				return false
			}
		} else if metadata.Mode&unix.S_IFMT != unix.S_IFDIR || metadata.Mode&0001 == 0 {
			return false
		}
		if p == "/" {
			return true
		}
	}
}

func tunRequirements() []string {
	var missing []string
	for _, tool := range []struct {
		path, label string
		setuid      bool
	}{
		{"/usr/bin/pkexec", "pkexec", true},
		{"/usr/bin/ip", "iproute2", false},
		{"/usr/sbin/nft", "nftables", false},
		{"/usr/bin/resolvectl", "resolvectl", false},
	} {
		if !trustedTool(tool.path, tool.setuid, unix.Lstat) {
			missing = append(missing, tool.label+" missing or unsafe")
		}
	}
	var device unix.Stat_t
	if unix.Lstat("/dev/net/tun", &device) != nil || device.Mode&unix.S_IFMT != unix.S_IFCHR ||
		unix.Major(device.Rdev) != 10 || unix.Minor(device.Rdev) != 200 {
		missing = append(missing, "TUN device unavailable")
	}
	// Per-link DNS alone cannot protect programs using a different resolver.
	// Do not attempt to replace the host's resolver or start a service here.
	control, err := os.Lstat("/run/systemd/resolve/io.systemd.Resolve")
	stub, stubErr := os.Stat("/run/systemd/resolve/stub-resolv.conf")
	active, activeErr := os.Stat("/etc/resolv.conf")
	if err != nil || control.Mode()&os.ModeSocket == 0 || stubErr != nil || activeErr != nil || !os.SameFile(stub, active) {
		missing = append(missing, "systemd-resolved stub unavailable")
	}
	return missing
}
