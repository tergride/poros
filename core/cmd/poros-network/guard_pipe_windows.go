//go:build windows && amd64 && poros_tun_service

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"PorosCore/internal/network"
	"PorosCore/internal/tunpkg"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	guardPipe         = `\\.\pipe\PorosNetwork.Guard.v2`
	guardTimeout      = 12 * time.Second
	guardOK      byte = 1
	guardBusy    byte = 2
	guardFailed  byte = 3
	guardTunnel  byte = 4
	guardStop    byte = 5
	guardCheck   byte = 6
	guardJoin    byte = 7
)

// Only the two LocalSystem processes running from the pinned service image
// communicate on this pipe. The worker cannot supply a path or a filter.
func systemImage(process windows.Handle) bool {
	var token windows.Token
	if windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil || !user.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		return false
	}
	dir, err := tunpkg.Directory()
	if err != nil {
		return false
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	return windows.QueryFullProcessImageName(process, 0, &buf[0], &n) == nil &&
		windows.UTF16ToString(buf[:n]) == filepath.Join(dir, tunpkg.ServiceFile)
}

func verifiedService(c net.Conn) bool {
	f, ok := c.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	var pid uint32
	if windows.GetNamedPipeClientProcessId(windows.Handle(f.Fd()), &pid) != nil || pid == 0 {
		return false
	}
	manager, err := mgr.Connect()
	if err != nil {
		return false
	}
	defer manager.Disconnect()
	s, err := manager.OpenService(tunpkg.ServiceName)
	if err != nil {
		return false
	}
	defer s.Close()
	status, err := s.Query()
	return err == nil && status.State == svc.Running && status.ProcessId == pid
}

type secondary struct {
	conn    net.Conn
	process windows.Handle
}

func (s *secondary) alive() bool {
	if s == nil || s.process == 0 {
		return false
	}
	result, err := windows.WaitForSingleObject(s.process, 0)
	return err == nil && result == uint32(windows.WAIT_TIMEOUT)
}

func (s *secondary) close() {
	if s == nil || s.process == 0 {
		return
	}
	s.conn.Close()
	windows.CloseHandle(s.process)
	s.process = 0
}

// A restarted service can rejoin the second owner without ever giving
// a portable process or even the worker direct access to it.
func joinSecondary(ctx context.Context, id tunpkg.WindowID, create bool) (*secondary, error) {
	var expected uint32
	ctx, cancel := context.WithTimeout(ctx, guardTimeout)
	defer cancel()
	if create {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cmd := exec.Command(exe, "guard")
		cmd.Dir = filepath.Dir(exe)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		if err = cmd.Start(); err != nil {
			return nil, err
		}
		expected = uint32(cmd.Process.Pid)
		go func() { _ = cmd.Wait(); cancel() }()
	}
	var c net.Conn
	for {
		var err error
		c, err = winio.DialPipeAccess(ctx, guardPipe, windows.GENERIC_READ|windows.FILE_WRITE_DATA)
		if err == nil {
			break
		}
		if !create || !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
	}
	f, ok := c.(interface{ Fd() uintptr })
	var pid uint32
	if !ok || windows.GetNamedPipeServerProcessId(windows.Handle(f.Fd()), &pid) != nil ||
		pid == 0 || (expected != 0 && pid != expected) {
		c.Close()
		return nil, network.ErrService
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		c.Close()
		return nil, err
	}
	link := &secondary{conn: c, process: process}
	if !systemImage(process) || !link.alive() {
		link.close()
		return nil, network.ErrService
	}
	if err = link.exchange(guardCommand{Action: guardJoin, Window: id}); err != nil {
		link.close()
		return nil, err
	}
	return link, nil
}

type guardCommand struct {
	Action    byte
	Window    tunpkg.WindowID
	Interface windows.GUID
}

func (s *secondary) exchange(request guardCommand) error {
	if err := s.conn.SetDeadline(time.Now().Add(guardTimeout)); err != nil {
		return err
	}
	if err := binary.Write(s.conn, binary.LittleEndian, request); err != nil {
		return err
	}
	var ack [1]byte
	if _, err := io.ReadFull(s.conn, ack[:]); err != nil {
		return err
	}
	switch ack[0] {
	case guardOK:
		return nil
	case guardBusy:
		return network.ErrBusy
	default:
		return network.ErrService
	}
}

func (s *secondary) setTunnel(id windows.GUID) error {
	return s.exchange(guardCommand{Action: guardTunnel, Interface: id})
}

func (s *secondary) verify() error { return s.exchange(guardCommand{Action: guardCheck}) }

func (s *secondary) disarm() error {
	if err := s.exchange(guardCommand{Action: guardStop}); err != nil {
		return err
	}
	s.close()
	return nil
}
