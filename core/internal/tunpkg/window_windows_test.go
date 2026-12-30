//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"golang.org/x/sys/windows"
	"os"
	"testing"
)

func TestWindowIdentityIncludesCreationTimeAndAccount(t *testing.T) {
	sid, err := windows.StringToSid("S-1-5-21-1-2-3-1001")
	if err != nil {
		t.Fatal(err)
	}
	other, err := windows.StringToSid("S-1-5-21-1-2-3-1002")
	if err != nil {
		t.Fatal(err)
	}
	stamp := windows.Filetime{HighDateTime: 1, LowDateTime: 42}
	p := &Peer{&userProcess{pid: 8, created: stamp, user: sid}}
	w := &userProcess{pid: 7, created: windows.Filetime{LowDateTime: 99}, user: sid}
	if p.ID() != (WindowID{PID: 8, Created: 1<<32 + 42}) || !p.ownsWindow(w) {
		t.Fatal("valid owner rejected")
	}
	for _, bad := range []*userProcess{
		{pid: 7, created: stamp, user: other},
		{pid: 7, created: windows.Filetime{HighDateTime: 1, LowDateTime: 43}, user: sid},
		{pid: 8, created: stamp, user: sid},
		{pid: 7, user: sid},
		{created: stamp, user: sid},
	} {
		if p.ownsWindow(bad) {
			t.Fatal("invalid owner accepted")
		}
	}
}

func TestWindowHandleDoesNotFollowReusedPID(t *testing.T) {
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires a restricted token")
	}
	p, err := openUserProcess(uint32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	id := p.ID()
	w, err := OpenWindow(id)
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	if w.Alive() || !p.Alive() {
		t.Fatal("process handles do not have independent lifetimes")
	}
	id.Created++
	if other, err := OpenWindow(id); err == nil {
		other.Close()
		t.Fatal("reused PID accepted")
	}
}
