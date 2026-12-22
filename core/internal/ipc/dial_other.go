//go:build !windows

// Package ipc connects the core to the channel its host created for it.
package ipc

import (
	"errors"
	"net"
	"os"
	"time"
)

// Dial adopts the socket pair inherited from the shell or connects to an older host.
func Dial(name string) (net.Conn, error) {
	if name == "@stdin" {
		defer os.Stdin.Close()
		conn, err := net.FileConn(os.Stdin)
		if err != nil {
			return nil, err
		}
		if _, ok := conn.(*net.UnixConn); !ok {
			conn.Close()
			return nil, errors.New("expected an inherited Unix socket")
		}
		return conn, nil
	}
	return net.DialTimeout("unix", name, 5*time.Second)
}
