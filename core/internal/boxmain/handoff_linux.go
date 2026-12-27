//go:build linux && !android

package boxmain

import (
	"context"
	"errors"

	"PorosCore/internal/network"

	"golang.org/x/sys/unix"
)

func registerDirect(context.Context, *network.Session) {}

func handedOffName(fd int) (string, error) {
	req, err := unix.NewIfreq("")
	if err != nil {
		return "", err
	}
	if err = unix.IoctlIfreq(fd, unix.TUNGETIFF, req); err != nil {
		return "", err
	}
	if req.Uint16()&(unix.IFF_TUN|unix.IFF_NO_PI) != unix.IFF_TUN|unix.IFF_NO_PI {
		return "", errors.New("expected TUN without a packet header")
	}
	return req.Name(), nil
}
