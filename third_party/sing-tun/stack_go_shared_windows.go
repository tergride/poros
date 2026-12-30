//go:build amd64 && (with_wintun_shared || poros_tun_service)

package tun

import (
	"io"
	"os"

	"golang.org/x/sys/windows"
)

type goWindowsDevice interface {
	readWaitHandle() windows.Handle
	receiveInto([]byte) (int, error)
	transmitGather([][]byte) error
}

// SharedRingIO uses the native single-consumer Windows wait loop. The
// backing mapping and event must outlive the stack and its completion port.
type SharedRingIO interface {
	ReadWaitHandle() windows.Handle
	ReadInto([]byte) (int, error)
	WriteGather([][]byte) error
}

type sharedRingTun struct {
	*FrameTun
	port SharedRingIO
}

// NewSharedRingTun uses an externally configured adapter and a shared packet queue.
func NewSharedRingTun(name string, mtu int, port SharedRingIO) Tun {
	return &sharedRingTun{FrameTun: NewFrameTun(FrameTunOptions{Name: name, MTU: mtu}), port: port}
}

func (t *sharedRingTun) readWaitHandle() windows.Handle { return t.port.ReadWaitHandle() }

func (t *sharedRingTun) receiveInto(dst []byte) (int, error) {
	n, err := t.port.ReadInto(dst)
	if err == io.EOF {
		return 0, os.ErrClosed
	}
	return n, err
}

func (t *sharedRingTun) transmitGather(frame [][]byte) error {
	err := t.port.WriteGather(frame)
	if err == io.EOF {
		return os.ErrClosed
	}
	return err
}
