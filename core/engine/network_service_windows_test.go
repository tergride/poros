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
	if helper, pf := e.guardCapabilities(); !helper || pf != "" {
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

func TestServiceTunnelRestartReservesTheWorkerAndKeepsProtection(t *testing.T) {
	for _, outcome := range []string{"commit", "cancel", "lost", "timeout"} {
		t.Run(outcome, func(t *testing.T) {
			g := &fakeGuard{rights: true}
			k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
			if err := k.handoverTunnel("commit"); reason(err) != ReasonTunBusy {
				t.Fatalf("commit without preparation: %v", err)
			}
			if _, err := k.StartConnection(); err != nil {
				t.Fatal(err)
			}
			if s := waitState(t, k.states); s.State != ConnectionRunning {
				t.Fatalf("start: %+v", s)
			}
			setSettings(t, k.Engine, func(s *Settings) { s.Tun, s.SystemProxy = true, false })
			k.conn.lifecycle.Lock()
			r := k.conn.running
			r.tun = true
			err := k.armBlock()
			k.setGuarding(true, r)
			k.conn.lifecycle.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if err := k.handoverTunnel("prepare"); err != nil {
				t.Fatalf("prepare: %v", err)
			}
			if k.ConnectionState().State != ConnectionIdle || !k.KillSwitchState().Full || !g.on() || k.ks.handover.Load() {
				t.Fatal("the old worker did not leave a full block")
			}
			if _, err := k.StartConnection(); reason(err) != ReasonTunBusy {
				t.Fatalf("start during replacement: %v", err)
			}
			if outcome == "commit" || outcome == "timeout" {
				if err := k.handoverTunnel("commit"); err != nil || !k.ks.handover.Load() || !g.on() {
					t.Fatalf("handover: %v", err)
				}
				if outcome == "commit" {
					return
				}
			}
			if outcome == "lost" {
				g.current().fail("guard disappeared during replacement")
				waitBlock(t, k.Engine, false)
				if err := k.handoverTunnel("commit"); reason(err) != ReasonKillSwitchFailed {
					t.Fatalf("unconfirmed protection: %v", err)
				}
			}
			if err := k.handoverTunnel("cancel"); err != nil || k.ks.handover.Load() || g.on() != (outcome != "lost") {
				t.Fatalf("cancel: %v", err)
			}
			checkProfileHandoverReleased(t, k.Engine)
		})
	}
}

func TestServiceTunnelRestartPreservesUnconfirmedStop(t *testing.T) {
	k := openKillSwitchTest(t, &fakeGuard{rights: true}, tempDir(t), KillSwitchOff)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	k.conn.mu.Lock()
	k.conn.lastCloseErr = errCloseFailed
	k.conn.mu.Unlock()
	if err := k.handoverTunnel("prepare"); reason(err) != ReasonStopFailed {
		t.Fatalf("replacing a worker after failed shutdown: %v", err)
	}
	checkProfileHandoverReleased(t, k.Engine)
	if err := k.checkShutdown(k.ConnectionState()); reason(err) != ReasonStopFailed {
		t.Fatalf("restart erased a previous shutdown failure: %v", err)
	}
}

func TestServiceTunnelRestartCannotReplaceMissingProtection(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	k.ResumeTunnelGuard()
	if block := k.KillSwitchState(); !block.GuardUnknown || block.On || block.Error != ReasonKillSwitchFailed || g.on() {
		t.Fatalf("new worker armed a replacement instead of reporting lost protection: %+v", block)
	}
}
