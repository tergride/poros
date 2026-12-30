//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// WindowID is exchanged only between the service and its independent WFP
// owner. A worker cannot select a process or extend another window's block.
type WindowID struct {
	PID     uint32
	Created uint64
}

func (p *userProcess) ID() WindowID {
	return WindowID{p.pid, uint64(p.created.HighDateTime)<<32 | uint64(p.created.LowDateTime)}
}

type Window struct{ *userProcess }

var errWindow = errors.New("tunnel owner is not a live window of this user")

func (p *Peer) Window() (*Window, error) {
	if !p.Alive() {
		return nil, errWindow
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if entry.ProcessID != p.pid {
			continue
		}
		parent, err := openUserProcess(entry.ParentProcessID)
		if err != nil {
			return nil, err
		}
		if !p.ownsWindow(parent) || !parent.Alive() || !p.Alive() {
			parent.Close()
			return nil, errWindow
		}
		return &Window{parent}, nil
	}
	return nil, errWindow
}

func (p *Peer) ownsWindow(parent *userProcess) bool {
	id := parent.ID()
	return id.PID != 0 && id.PID != p.pid && id.Created != 0 && id.Created <= p.ID().Created && parent.user.Equals(p.user)
}

// OpenWindow pins the same process in the second owner, even across a
// service restart. The PID alone cannot identify a previous instance.
func OpenWindow(id WindowID) (*Window, error) {
	if id.PID == 0 || id.Created == 0 {
		return nil, errWindow
	}
	w, err := openUserProcess(id.PID)
	if err != nil {
		return nil, err
	}
	if w.ID() != id || !w.Alive() {
		w.Close()
		return nil, errWindow
	}
	return &Window{w}, nil
}
