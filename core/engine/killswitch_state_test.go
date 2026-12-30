package engine

import (
	"testing"
	"testing/synctest"
)

func TestKillSwitchTunNeedsLiveBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &fakeGuard{rights: true}
		e := &Engine{guard: g, notify: func(string, any) {}}
		defer e.closeKillSwitch()
		e.conn.lifecycle.Lock()
		defer e.conn.lifecycle.Unlock()
		defer e.disarmBlock()
		if err := e.armBlock(); err != nil {
			t.Fatal(err)
		}
		e.setGuarding(true, &runningConnection{tun: true})
		if state := e.KillSwitchState(); !state.On || !state.Tunnel || state.Full || state.Error != "" {
			t.Fatalf("live block with TUN up: %+v", state)
		}
		g.current().fail("helper stopped")
		synctest.Wait()
		if state := e.KillSwitchState(); state.On || state.Tunnel || state.Full || !state.GuardUnknown || state.Error != ReasonKillSwitchFailed {
			t.Fatalf("lost helper still confirms protection: %+v", state)
		}
		if !e.needsRefusal() || !e.loginBlocked(true) {
			t.Fatal("losing a guard must not allow an unprotected sign-in on reconnect")
		}
		if arms, _ := g.counts(); arms != 1 {
			t.Fatal("losing a guard must not launch another helper automatically")
		}
		if err := e.armBlock(); err != nil {
			t.Fatal(err)
		}
		if state := e.KillSwitchState(); !state.On || !state.Tunnel || state.Full || state.GuardUnknown || state.Error != "" {
			t.Fatalf("block restored with TUN still up: %+v", state)
		}
		e.tunnelStopped()
		if state := e.KillSwitchState(); !state.On || state.Tunnel || !state.Full {
			t.Fatalf("expected a full block between tunnels: %+v", state)
		}
		e.setGuarding(true, nil)
		if err := e.disarmBlock(); err != nil {
			t.Fatal(err)
		}
		if state := e.KillSwitchState(); state.On || state.Tunnel || state.Full {
			t.Fatalf("a mark without a working refusal cannot guard the proxy: %+v", state)
		}
	})
}

func TestKillSwitchTunArmFailure(t *testing.T) {
	e := &Engine{guard: &fakeGuard{}, notify: func(string, any) {}}
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	running := &runningConnection{tun: true}
	e.setGuarding(false, running)
	if err := e.armBlock(); err == nil {
		t.Fatal("expected the guard to refuse activation")
	}
	e.setGuarding(true, running)
	if state := e.KillSwitchState(); state.On || state.Tunnel || state.Full || state.Error != ReasonKillSwitchFailed {
		t.Fatalf("a running TUN cannot confirm a failed block: %+v", state)
	}
}
