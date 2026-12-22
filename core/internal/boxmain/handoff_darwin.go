//go:build darwin && !ios

package boxmain

import "golang.org/x/sys/unix"

func handedOffName(fd int) (string, error) {
	// SYSPROTO_CONTROL and UTUN_OPT_IFNAME.
	return unix.GetsockoptString(fd, 2, 2)
}
