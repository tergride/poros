package engine

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestKillSwitchTunNeedsLiveBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &fakeGuard{rights: true}
		e := &Engine{guard: g, now: time.Now, notify: func(string, any) {}}
		// Keep the automatic retry pending while the test removes each owner in turn.
		e.ks.rearmed = e.now()
		defer e.closeKillSwitch()
		e.conn.lifecycle.Lock()
		defer e.conn.lifecycle.Unlock()
		defer e.disarmBlock()
		if err := e.armBlock(); err != nil {
			t.Fatal(err)
		}
		e.setGuarding(true, &runningConnection{tun: true})
		if state := e.KillSwitchState(); !state.On || !state.Tunnel || state.Full || state.Error != "" {
			t.Fatalf("both owners active with TUN up: %+v", state)
		}
		for _, first := range []string{"guard", "local"} {
			link, local := g.current(), g.local
			if link == nil || local == nil {
				t.Fatal("expected both owners of the system block")
			}
			loseFirst, loseLast := func() { link.fail("guard stopped") }, local.Disarm
			if first == "local" {
				loseFirst, loseLast = loseLast, loseFirst
			}
			loseFirst()
			synctest.Wait()
			if state := e.KillSwitchState(); !state.On || !state.Tunnel || state.Full {
				t.Fatalf("one owner remains after losing %s: %+v", first, state)
			}
			loseLast()
			synctest.Wait()
			if state := e.KillSwitchState(); state.On || state.Tunnel || state.Full || state.Error != ReasonKillSwitchFailed {
				t.Fatalf("both owners lost, %s first: %+v", first, state)
			}
			if !e.needsRefusal() || !e.loginBlocked(true) {
				t.Fatal("losing a guard must not allow an unprotected sign-in on reconnect")
			}
			if err := e.armBlock(); err != nil {
				t.Fatal(err)
			}
			if state := e.KillSwitchState(); !state.On || !state.Tunnel || state.Full || state.Error != "" {
				t.Fatalf("block restored with TUN still up: %+v", state)
			}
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
	if state := e.KillSwitchState(); state.On || state.Tunnel || state.Full || state.Error != ReasonKillSwitchNeedsElevation {
		t.Fatalf("a running TUN cannot confirm a failed block: %+v", state)
	}
}
