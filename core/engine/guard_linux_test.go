//go:build linux && !android

package engine

import (
	"testing"
	"time"
)

func TestLinuxGuardLossClearsProtection(t *testing.T) {
	g := &fakeGuard{rights: true}
	link, err := g.Arm()
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{guard: networkGuard{}, notify: func(string, any) {}}
	e.ks.link = link
	e.ks.marked = true
	e.ks.tun = true
	g.current().fail("helper stopped")
	e.watchLink(link)
	state := e.KillSwitchState()
	if state.On || state.Full || state.Error != ReasonKillSwitchFailed || state.ErrorText != "helper stopped" || !state.GuardUnknown {
		t.Fatalf("unexpected protection state after helper loss: %+v", state)
	}
}

func TestLinuxGuardStartupAllowsHandshake(t *testing.T) {
	e, _ := openConnectionTest(t)
	g := &promptGuard{fakeGuard: &fakeGuard{rights: true}, waitingPrompt: make(chan struct{}), release: make(chan struct{})}
	e.guard = g
	defer close(g.release)
	e.StartKillSwitch()
	select {
	case <-g.waitingPrompt:
	case <-time.After(3 * time.Second):
		t.Fatal("guard not checked")
	}
	if e.conn.lifecycle.TryLock() {
		e.conn.lifecycle.Unlock()
		t.Fatal("connection allowed while restoring guard")
	}
}

type promptGuard struct {
	*fakeGuard
	waitingPrompt, release chan struct{}
}

func (*promptGuard) usesNetworkHelper() {}
func (g *promptGuard) Find() (GuardLink, error) {
	close(g.waitingPrompt)
	select {
	case <-g.release:
	case <-time.After(5 * time.Second):
	}
	return nil, nil
}
