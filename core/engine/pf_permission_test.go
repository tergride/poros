package engine

import (
	"context"
	"errors"
	"testing"
	"time"
)

type pendingPFGuard struct {
	*fakeGuard
	allowed          bool
	entered, release chan struct{}
	failure          error
}

func (*pendingPFGuard) usesNetworkHelper()              {}
func (g *pendingPFGuard) resetAllowed() bool            { return g.allowed }
func (g *pendingPFGuard) allowReset(yes bool) error     { g.allowed = yes; return nil }
func (g *pendingPFGuard) ArmLocal() (LocalBlock, error) { return nil, nil }
func (g *pendingPFGuard) Arm() (GuardLink, error) {
	close(g.entered)
	<-g.release
	if g.failure != nil {
		return nil, g.failure
	}
	return g.fakeGuard.Arm()
}

func TestPFPermissionWhileGuardUnconfirmed(t *testing.T) {
	g := &fakeGuard{rights: true}
	if _, err := g.Arm(); err != nil {
		t.Fatal(err)
	}
	g.failFind.Store(true)
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	pf := &pendingPFGuard{fakeGuard: g, allowed: true}
	k.guard = pf
	k.StartKillSwitch()
	k.conn.lifecycle.Lock()
	k.conn.lifecycle.Unlock()
	revoke := func() error {
		_, err := k.networkHelper(t.Context(), NetworkAction{Action: "denyPFReset"})
		return err
	}
	if err := revoke(); reason(err) != ReasonTunBusy || !pf.allowed {
		t.Errorf("changed PF consent after failed lookup: %v", err)
	}
	k.StopConnection()
	if state := waitState(t, k.states); state.Error != ReasonKillSwitchReleaseFailed {
		t.Fatalf("unconfirmed stop: %+v", state)
	}
	if err := revoke(); reason(err) != ReasonTunBusy || !pf.allowed {
		t.Errorf("changed PF consent after failed release: %v", err)
	}
	g.failFind.Store(false)
	k.StopConnection()
	if state := waitState(t, k.states); state.Error != "" || g.on() {
		t.Fatalf("retry: %+v", state)
	}
	if err := revoke(); err != nil || pf.allowed {
		t.Fatalf("could not revoke PF consent after recovery: %v", err)
	}
}

func TestPFActivationRequiresConfirmation(t *testing.T) {
	for _, fail := range []bool{false, true} {
		e, _ := openConnectionTest(t)
		g := &pendingPFGuard{fakeGuard: &fakeGuard{rights: true}, entered: make(chan struct{}), release: make(chan struct{})}
		if fail {
			g.failure = errors.New("state reset failed")
		}
		e.guard = g
		if info := e.Info(); info.PFReset != "required" || info.NativeGuard || info.HelperGuard || e.helperGuard() {
			t.Fatal("PF enabled without consent")
		}
		info, err := e.networkHelper(context.Background(), NetworkAction{Action: "allowPFReset"})
		if err != nil || info.PFReset != "allowed" || !info.HelperGuard || info.NativeGuard || !e.helperGuard() {
			t.Fatal("permission not applied", err)
		}
		result := make(chan error, 1)
		go func() {
			e.conn.lifecycle.Lock()
			defer e.conn.lifecycle.Unlock()
			result <- e.armBlock()
		}()
		select {
		case <-g.entered:
		case <-time.After(3 * time.Second):
			close(g.release)
			t.Fatal("activation did not start")
		}
		state := e.KillSwitchState()
		_, busyErr := e.networkHelper(context.Background(), NetworkAction{Action: "denyPFReset"})
		close(g.release)
		if !state.Activating || state.On || state.Full || busyErr == nil {
			t.Fatalf("incorrect pending protection: %+v", state)
		}
		select {
		case err = <-result:
		case <-time.After(3 * time.Second):
			t.Fatal("activation did not finish")
		}
		state = e.KillSwitchState()
		if state.Activating || state.On == fail || state.Full == fail || (err != nil) != fail || (state.Error == ReasonKillSwitchFailed) != fail {
			t.Fatalf("incorrect confirmed state: %+v %v", state, err)
		}
		e.conn.lifecycle.Lock()
		e.disarmBlock()
		e.conn.lifecycle.Unlock()
		info, err = e.networkHelper(context.Background(), NetworkAction{Action: "denyPFReset"})
		if err != nil || info.HelperGuard || info.PFReset != "required" {
			t.Fatal("permission not revoked", err)
		}
	}
}
