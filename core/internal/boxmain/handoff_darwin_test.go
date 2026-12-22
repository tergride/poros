//go:build darwin && !ios

package boxmain

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"time"

	"golang.org/x/sys/unix"
)

func handedOffName(fd int) (string, error) {
	// SYSPROTO_CONTROL and UTUN_OPT_IFNAME.
	name, err := unix.GetsockoptString(fd, 2, 2)
	if err != nil {
		return "", err
	}
	if err := probeUtun(fd); err != nil {
		return "", fmt.Errorf("kernel handoff before starting sing-box: %w", err)
	}
	return name, nil
}

// Distinguish an unusable descriptor from a failure in the inbound or its poller.
func probeUtun(fd int) error {
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(192, 0, 2, 5), Port: 43210})
	if err != nil {
		return err
	}
	defer conn.Close()
	probe := []byte("poros-device-test")
	if _, err := conn.Write(probe); err != nil {
		return err
	}
	var packet [2048]byte
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		n, _, err := unix.Recvfrom(fd, packet[:], unix.MSG_DONTWAIT)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("utun returned EOF")
		}
		if bytes.HasSuffix(packet[:n], probe) {
			return nil
		}
	}
	return errors.New("kernel did not deliver the test datagram to utun")
}
