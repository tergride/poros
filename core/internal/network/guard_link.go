//go:build (linux && !android) || (darwin && !ios)

package network

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync/atomic"
	"syscall"
	"time"
)

type guardChannel struct {
	c          net.Conn
	path       string
	lost       chan struct{}
	releaseErr error // Read only after lost closes.
}

var activeGuard atomic.Pointer[GuardLink]

func dialGuard(path string, op byte) (*net.UnixConn, error) {
	conn, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, err
	}
	c := conn.(*net.UnixConn)
	if err = c.SetDeadline(time.Now().Add(guardReplyTimeout)); err == nil {
		err = peer(c, 0)
	}
	if err == nil {
		err = writeControl(c, op)
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func writeControl(w io.Writer, op byte) error {
	n, err := w.Write([]byte{op})
	if err == nil && n != 1 {
		return io.ErrShortWrite
	}
	return err
}

func noListener(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial" && (errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED))
}

// EOF after a successful dial is ambiguous. A live, idle helper explicitly answers N.
func readGuardReply(c net.Conn, op byte) (bool, error) {
	var reply [1]byte
	if _, err := io.ReadFull(c, reply[:]); err != nil {
		return false, err
	}
	if reply[0] == 'Y' {
		return true, nil
	}
	if op == 'J' && reply[0] == 'N' {
		return false, guardEnd(c)
	}
	return false, fmt.Errorf("unexpected network status %d", reply[0])
}

func guardEnd(c net.Conn) error {
	// A pipe can already have its peer's final EOF queued when the deadline is set.
	if err := c.SetReadDeadline(time.Now().Add(time.Second)); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		return err
	}
	var extra [1]byte
	if n, err := c.Read(extra[:]); n != 0 || err != io.EOF {
		return errors.New("invalid end of guard response")
	}
	return nil
}

func openControl(path string, op byte) (*net.UnixConn, error) {
	c, err := dialGuard(path, op)
	if err != nil {
		if op == 'J' && noListener(err) {
			return nil, nil
		}
		return nil, err
	}
	ready, err := readGuardReply(c, op)
	if err == nil && ready {
		err = c.SetDeadline(time.Time{})
	}
	if err != nil || !ready {
		c.Close()
		return nil, err
	}
	return c, nil
}

func bindGuard(c net.Conn, path string) *GuardLink {
	g := &GuardLink{guardChannel: guardChannel{c: c, path: path, lost: make(chan struct{})}}
	activeGuard.Store(g)
	go func() {
		g.releaseErr = expect(c, 'D')
		if g.releaseErr == nil {
			g.releaseErr = guardEnd(c)
		}
		c.Close()
		activeGuard.CompareAndSwap(g, nil)
		close(g.lost)
	}()
	return g
}

func (g *GuardLink) Lost() <-chan struct{}    { return g.lost }
func (g *GuardLink) Changed() <-chan struct{} { return nil }
func (g *GuardLink) Compatible() bool         { return false }
func (g *GuardLink) Close() error             { return g.c.Close() }
func (g *GuardLink) Reason() string {
	return "lost contact with the network helper; traffic may leave outside the tunnel"
}

func (g *GuardLink) Disarm() error {
	activeGuard.CompareAndSwap(g, nil)
	defer g.c.Close()
	if err := g.c.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	if err := writeControl(g.c, 'D'); err != nil {
		return err
	}
	select {
	case <-g.lost:
		if g.releaseErr != nil {
			return fmt.Errorf("system block removal not confirmed: %w", g.releaseErr)
		}
		return nil
	case <-time.After(guardReleaseTimeout):
		return errors.New("system block removal timed out")
	}
}
