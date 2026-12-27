//go:build darwin && !ios

package network

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// A fresh effective group distinguishes this session's direct sockets in PF.
// No account or group is installed. Drop root and all supplemental groups
// before exec. The child can only supply unconnected TCP and UDP sockets.
func startSockets(c *net.UnixConn, uid uint32, cleanup *rollback) (uint32, error) {
	var random [4]byte
	rand.Read(random[:])
	group := sessionGroupBase | (binary.BigEndian.Uint32(random[:]) & (sessionGroupBase - 1))
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		return 0, err
	}
	unix.CloseOnExec(pair[0])
	unix.CloseOnExec(pair[1])
	defer unix.Close(pair[0])
	child := os.NewFile(uintptr(pair[1]), "direct")
	cmd := exec.Command(installed, "direct-sockets")
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: group}}
	cmd.Dir, cmd.Env = "/", []string{"PATH=/usr/bin:/bin"}
	cmd.ExtraFiles = []*os.File{child}
	err = cmd.Start()
	child.Close()
	if err != nil {
		return 0, err
	}
	cleanup.add(func() error {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil
	})
	ready := []unix.PollFd{{Fd: int32(pair[0]), Events: unix.POLLIN}}
	var ack [1]byte
	if n, err := unix.Poll(ready, 4000); err != nil || n != 1 {
		return 0, errors.New("direct sockets unavailable")
	}
	if n, err := unix.Read(pair[0], ack[:]); err != nil || n != 1 || ack[0] != 'Y' {
		return 0, errors.New("direct socket process failed")
	}
	_, _, err = c.WriteMsgUnix([]byte{1}, unix.UnixRights(pair[0]), nil)
	return group, err
}

func serveSockets() error {
	if group := uint32(os.Getegid()); os.Geteuid() == 0 || group < sessionGroupBase || group >= 2*sessionGroupBase {
		return errors.New("invalid socket credentials")
	}
	file := os.NewFile(3, "direct")
	channel, err := net.FileConn(file)
	file.Close()
	if err != nil {
		return err
	}
	defer channel.Close()
	c, ok := channel.(*net.UnixConn)
	if !ok {
		return errors.New("invalid socket channel")
	}
	if _, err := c.Write([]byte{'Y'}); err != nil {
		return err
	}
	for {
		var request [1]byte
		if _, err := io.ReadFull(c, request[:]); err != nil {
			return err
		}
		family, kind := unix.AF_INET, unix.SOCK_STREAM
		switch request[0] {
		case 't':
		case 'T':
			family = unix.AF_INET6
		case 'u':
			kind = unix.SOCK_DGRAM
		case 'U':
			family, kind = unix.AF_INET6, unix.SOCK_DGRAM
		default:
			return errors.New("invalid socket kind")
		}
		fd, err := unix.Socket(family, kind, 0)
		if err != nil {
			return err
		}
		_, _, err = c.WriteMsgUnix([]byte{1}, unix.UnixRights(fd), nil)
		unix.Close(fd)
		if err != nil {
			return err
		}
	}
}

// DirectSocket runs before Go binds or connects the socket. Keep Go's FD
// number and restore the defaults set by net.socket before Control.
func (s *Session) DirectSocket(network, _ string, raw syscall.RawConn) error {
	kind, ok := map[string]byte{"tcp4": 't', "tcp6": 'T', "udp4": 'u', "udp6": 'U'}[network]
	if !ok || s.direct == nil {
		return errors.New("unsupported direct socket")
	}
	fd, err := s.nextSocket(kind)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err = unix.SetNonblock(fd, true); err != nil {
		return err
	}
	if kind == 'u' || kind == 'U' {
		_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_BROADCAST, 1)
	}
	controlErr := raw.Control(func(old uintptr) {
		if kind == 'T' || kind == 'U' {
			v6only, e := unix.GetsockoptInt(int(old), unix.IPPROTO_IPV6, unix.IPV6_V6ONLY)
			if e != nil {
				err = e
				return
			}
			if err = unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, v6only); err != nil {
				return
			}
		}
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		err = unix.Dup2(fd, int(old))
		if err == nil {
			unix.CloseOnExec(int(old))
		}
	})
	return errors.Join(controlErr, err)
}

func (s *Session) nextSocket(kind byte) (int, error) {
	s.sockets.Lock()
	defer s.sockets.Unlock()
	s.direct.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := s.direct.Write([]byte{kind}); err != nil {
		s.direct.Close()
		return -1, err
	}
	fd, err := receive(s.direct)
	if err != nil {
		s.direct.Close()
	}
	return fd, err
}
