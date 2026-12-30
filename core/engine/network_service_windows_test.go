//go:build windows && amd64 && poros_tun_service

package engine

import (
	"errors"
	"os"
	"testing"
)

func TestServiceTunnelCapabilitiesWithoutAnInstalledWorker(t *testing.T) {
	g := NewGuard(os.Getppid(), "", "")
	e := &Engine{guard: g}
	if native, helper, pf := e.guardCapabilities(); native || !helper || pf != "" {
		t.Fatal("incorrect service capabilities")
	}
	if l, err := g.Find(); err != nil || l != nil {
		t.Fatal("portable lookup claimed a system block")
	}
	if l, err := g.Arm(); err == nil || l != nil {
		t.Fatal("portable worker requested a system block")
	}
}

func TestServiceTunnelReturnRequiresRelease(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	k.conn.lifecycle.Lock()
	err := k.armBlock()
	k.conn.lifecycle.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := k.returnToPortable(); reason(err) != ReasonTunBusy || !g.on() {
		t.Fatalf("protected TUN handed over: %v", err)
	}
	checkProfileHandoverReleased(t, k.Engine)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = false })
	g.failDisarm.Store(true)
	if err := k.returnToPortable(); reason(err) != ReasonKillSwitchReleaseFailed || !g.on() {
		t.Fatalf("unconfirmed stop handed over: %v", err)
	}
	checkProfileHandoverReleased(t, k.Engine)
	g.failDisarm.Store(false)
	if err := k.returnToPortable(); err != nil || g.on() {
		t.Fatalf("guard retained on retry: %v", err)
	}
	if _, err := k.StartConnection(); reason(err) != ReasonProfileBusy {
		t.Fatalf("start while handing over: %v", err)
	}
	k.finishDataChange(ReasonProfileBusy)
}

func TestServiceTunnelLossKeepsTheRecoveryMark(t *testing.T) {
	k := openWindowTest(t, nil, tempDir(t), KillSwitchConnected, 73)
	if _, err := k.StartConnection(); err != nil {
		t.Fatal(err)
	}
	if s := waitState(t, k.states); s.State != ConnectionRunning || s.Error != "" {
		t.Fatalf("start: %+v", s)
	}
	lost := make(chan struct{})
	close(lost)
	k.conn.lifecycle.Lock()
	r := k.conn.running
	r.network = failingCloseNetwork{err: errors.New("connection dropped"), lost: lost}
	r.tun = true
	k.guard = networkGuard{window: 73}
	k.setGuarding(true, r)
	k.conn.lifecycle.Unlock()
	k.watchNetwork(r)
	if s := waitState(t, k.states); s.State != ConnectionIdle || s.Error != ReasonTunUnavailable {
		t.Fatalf("loss: %+v", s)
	}
	if !k.needsRefusal() || !k.readMark() || k.KillSwitchState().Tunnel || k.KillSwitchState().On {
		t.Fatal("a lost tunnel needs recovery without reporting a live filter")
	}
}
