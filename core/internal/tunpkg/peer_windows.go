//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Peer keeps the kernel process object alive for the lifetime of the pipe.
// Identity and the process receiving handles never come from the request.
type Peer struct{ *userProcess }

type userProcess struct {
	pid     uint32
	created windows.Filetime
	user    *windows.SID
	mu      sync.Mutex
	process windows.Handle
}

func (p *userProcess) User() *windows.SID { return p.user }

func pipeClient(conn net.Conn) (uint32, error) {
	file, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return 0, errors.New("network: missing pipe handle")
	}
	pipe := windows.Handle(file.Fd())
	var pid uint32
	if err := windows.GetNamedPipeClientProcessId(pipe, &pid); err != nil {
		return 0, fmt.Errorf("network: client PID: %w", err)
	}
	return pid, nil
}

func (pkg *Package) Authenticate(conn net.Conn) (_ *Peer, err error) {
	if !pkg.installed || len(pkg.files) == 0 {
		return nil, errors.New("network package is not pinned")
	}
	pid, err := pipeClient(conn)
	if err != nil {
		return nil, err
	}
	p, err := openUserProcess(pid)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			p.Close()
		}
	}()
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(p.process, 0, &buf[0], &size); err != nil {
		return nil, fmt.Errorf("network: client image: %w", err)
	}
	if windows.UTF16ToString(buf[:size]) != pkg.Core() {
		return nil, errors.New("unexpected network client")
	}
	if again, err := pipeClient(conn); err != nil || again != pid || !p.Alive() {
		return nil, errors.New("network client changed")
	}
	return &Peer{p}, nil
}

func openUserProcess(pid uint32) (_ *userProcess, err error) {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return nil, fmt.Errorf("network: open client process: %w", err)
	}
	p := &userProcess{pid: pid, process: process}
	defer func() {
		if err != nil {
			p.Close()
		}
	}()
	var exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(process, &p.created, &exited, &kernel, &user); err != nil {
		return nil, fmt.Errorf("network: client creation time: %w", err)
	}
	if p.user, err = clientUser(process); err != nil {
		return nil, fmt.Errorf("network: client token: %w", err)
	}
	return p, nil
}

func clientUser(process windows.Handle) (*windows.SID, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return nil, fmt.Errorf("open token: %w", err)
	}
	defer token.Close()
	// Token.IsElevated also returns false when the query fails.
	var elevation, size uint32
	const bytes = uint32(unsafe.Sizeof(elevation))
	if err := windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevation)), bytes, &size); err != nil {
		return nil, fmt.Errorf("query elevation: %w", err)
	}
	if size != bytes || elevation != 0 {
		return nil, errors.New("expected a non-elevated token")
	}
	user, err := token.GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("query user: %w", err)
	}
	sid := user.User.Sid
	if sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinLocalServiceSid) ||
		sid.IsWellKnown(windows.WinNetworkServiceSid) || sid.IsWellKnown(windows.WinAnonymousSid) {
		return nil, errors.New("system or anonymous account")
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return nil, fmt.Errorf("query groups: %w", err)
	}
	authenticated := false
	for _, group := range groups.AllGroups() {
		sid := group.Sid
		if sid.IsWellKnown(windows.WinNetworkSid) || sid.IsWellKnown(windows.WinRemoteLogonIdSid) || sid.IsWellKnown(windows.WinServiceSid) {
			return nil, errors.New("remote or service logon")
		}
		if group.Attributes&windows.SE_GROUP_ENABLED == 0 {
			continue
		}
		if sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) || sid.IsWellKnown(windows.WinLocalAccountAndAdministratorSid) {
			return nil, errors.New("enabled administrators group")
		}
		if sid.IsWellKnown(windows.WinAuthenticatedUserSid) {
			authenticated = true
		}
	}
	if !authenticated {
		return nil, errors.New("unauthenticated client")
	}
	return sid.Copy()
}

func (p *userProcess) Alive() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.process == 0 {
		return false
	}
	state, err := windows.WaitForSingleObject(p.process, 0)
	return err == nil && state == uint32(windows.WAIT_TIMEOUT)
}

func (p *userProcess) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.process != 0 {
		windows.CloseHandle(p.process)
		p.process = 0
	}
}

// Acquire duplication rights only while transferring the three ring handles.
func (p *Peer) WithHandle(fn func(uintptr)) error {
	if !p.Alive() {
		return errors.New("network client exited")
	}
	const rights = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_DUP_HANDLE
	h, err := windows.OpenProcess(rights, false, p.pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return err
	}
	if created != p.created || !p.Alive() {
		return errors.New("network client replaced")
	}
	fn(uintptr(h))
	return nil
}
