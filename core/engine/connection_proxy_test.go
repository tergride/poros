package engine

import (
	"errors"
	"sync/atomic"
	"testing"
)

type pendingStopProxy struct{ attempts, applies atomic.Int32 }

func (*pendingStopProxy) Supported() bool { return true }
func (p *pendingStopProxy) Active() bool  { return p.attempts.Load() < 2 }

func (p *pendingStopProxy) Apply(string, uint16) error {
	p.applies.Add(1)
	return errors.New("unexpected proxy activation")
}

func (p *pendingStopProxy) Clear() error {
	if p.attempts.Add(1) == 1 {
		return errors.New("proxy restore not confirmed")
	}
	return nil
}

// A recovery file may fail to clear even when the OS proxy is already off.
type inactiveStopProxy struct{ pendingStopProxy }

func (*inactiveStopProxy) Active() bool { return false }

type appliedStopProxy struct{ pendingStopProxy }

func (p *appliedStopProxy) Active() bool {
	return p.applies.Load() > 0 && p.pendingStopProxy.Active()
}

func (p *appliedStopProxy) Apply(string, uint16) error {
	p.applies.Add(1)
	return nil
}

func startWithPendingStopProxy(t *testing.T, k ksTest) *appliedStopProxy {
	t.Helper()
	// A delayed settings sync would clear an active proxy injected into a proxy-only connection.
	proxy := &appliedStopProxy{}
	k.conn.lifecycle.Lock()
	k.sysProxy = proxy
	k.conn.lifecycle.Unlock()
	setSettings(t, k.Engine, func(s *Settings) { s.SystemProxy, s.Tun, s.CheckIP = true, false, false })
	if _, err := k.StartConnection(); err != nil {
		t.Fatal(err)
	}
	if state := waitState(t, k.states); state.State != ConnectionRunning || state.Error != "" || !state.SystemProxy {
		t.Fatalf("expected a running system proxy: %+v", state)
	}
	k.syncSystemProxy()
	if !proxy.Active() || proxy.applies.Load() != 1 || proxy.attempts.Load() != 0 {
		t.Fatal("proxy must stay active until Stop")
	}
	return proxy
}

func TestRefusalPublishesPendingProxyRecovery(t *testing.T) {
	for _, action := range []string{"disable", "lost"} {
		t.Run(action, func(t *testing.T) {
			k := openKillSwitchTest(t, nil, tempDir(t), KillSwitchConnected)
			if _, err := k.StartConnection(); err != nil {
				t.Fatal(err)
			}
			if state := waitState(t, k.states); state.State != ConnectionRunning {
				t.Fatalf("start: %+v", state)
			}
			failed := failReconnect(t, k)
			if failed.State != ConnectionIdle || !refusing(k.Engine) {
				t.Fatalf("expected a refusal: %+v", failed)
			}
			k.conn.lifecycle.Lock()
			k.sysProxy = &inactiveStopProxy{}
			r := k.conn.running
			if action == "lost" {
				lost := make(chan struct{})
				close(lost)
				r.network = failingCloseNetwork{lost: lost}
			}
			k.conn.lifecycle.Unlock()
			if action == "lost" {
				k.watchNetwork(r)
			} else {
				setMode(t, k.Engine, KillSwitchOff)
				k.syncKillSwitch()
			}
			state := k.ConnectionState()
			if !state.ProxyReleaseFailed || state.Error != failed.Error || state.RequestID != failed.RequestID {
				t.Fatalf("lost proxy recovery or original error: %+v", state)
			}
			if err := k.stopForDataChange(false); reason(err) != ReasonSystemProxyReleaseFailed {
				t.Fatalf("data change before proxy recovery: %v", err)
			}
			if err := k.stopForDataChange(true); err != nil || k.ConnectionState().ProxyReleaseFailed {
				t.Fatalf("retry after pending recovery: %v", err)
			}
		})
	}
}

func TestSystemProxyWaitsForRuntimeMode(t *testing.T) {
	for _, tun := range []bool{false, true} {
		e, _ := openTest(t, tempDir(t))
		stub := &pendingStopProxy{}
		e.conn.lifecycle.Lock()
		e.sysProxy = stub
		e.conn.running = &runningConnection{tun: tun, systemProxy: !tun}
		e.conn.lifecycle.Unlock()
		settings := DefaultSettings()
		settings.Tun, settings.SystemProxy = !tun, tun
		if _, err := e.SetSettings(settings); err != nil {
			t.Fatal(err)
		}
		e.syncSystemProxy()
		e.conn.lifecycle.Lock()
		e.conn.running = nil
		e.conn.lifecycle.Unlock()
		if stub.attempts.Load() != 0 || stub.applies.Load() != 0 {
			t.Fatalf("changed System before replacing the runtime with TUN=%t", !tun)
		}
	}
}

func TestStopRetainsShutdownErrorAfterProxyRecovery(t *testing.T) {
	k := openKillSwitchTest(t, nil, tempDir(t), KillSwitchOff)
	startWithPendingStopProxy(t, k)
	k.conn.lifecycle.Lock()
	k.conn.running.network = failingCloseNetwork{err: errors.New("network close failed")}
	k.conn.lifecycle.Unlock()
	for _, pending := range []bool{true, false} {
		if _, err := k.StopConnection(); err != nil {
			t.Fatal(err)
		}
		state := waitState(t, k.states)
		if state.State != ConnectionIdle || state.ProxyReleaseFailed != pending || state.Error != ReasonStopFailed {
			t.Fatalf("proxy pending %t, expected independent shutdown failure: %+v", pending, state)
		}
	}
	if err := k.reserveInstall(); reason(err) != ReasonStopFailed {
		t.Fatalf("update after an unconfirmed shutdown: %v", err)
	}
}

func TestStopRetriesSystemProxyRelease(t *testing.T) {
	for _, tc := range []struct {
		name       string
		guardFails bool
	}{
		{name: "proxy"},
		{name: "proxy and kill switch", guardFails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &fakeGuard{rights: true}
			k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
			proxy := startWithPendingStopProxy(t, k)
			k.conn.lifecycle.Lock()
			var err error
			if tc.guardFails {
				err = k.armBlock()
				g.failDisarm.Store(true)
			}
			k.conn.lifecycle.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			stop := func() ConnectionState {
				t.Helper()
				if _, err := k.StopConnection(); err != nil {
					t.Fatal(err)
				}
				return waitState(t, k.states)
			}
			state := stop()
			if state.State != ConnectionIdle || !state.ProxyReleaseFailed {
				t.Fatalf("stop lost the pending proxy restore: %+v", state)
			}
			if tc.guardFails {
				if block := k.KillSwitchState(); block.Error != ReasonKillSwitchReleaseFailed {
					t.Fatalf("stop lost the independent block failure: %+v", block)
				}
			} else {
				if state.Error != ReasonSystemProxyReleaseFailed {
					t.Fatalf("unexpected stop error: %+v", state)
				}
				if err := k.reserveInstall(); reason(err) != ReasonSystemProxyReleaseFailed {
					t.Fatalf("installation must wait for proxy recovery: %v", err)
				}
				if err := k.stopForDataChange(false); reason(err) != ReasonSystemProxyReleaseFailed {
					t.Fatalf("data changes must wait for proxy recovery: %v", err)
				}
			}
			if proxy.attempts.Load() != 1 || !proxy.Active() {
				t.Fatal("proxy recovery must stay pending until the next stop")
			}
			g.failDisarm.Store(false)
			if state := stop(); state.State != ConnectionIdle || state.ProxyReleaseFailed || state.Error != "" || proxy.Active() {
				t.Fatalf("retry left a pending proxy restore: %+v", state)
			}
			if err := k.reserveInstall(); err != nil {
				t.Fatalf("install after confirmed stop: %v", err)
			}
			k.cancelInstall()
		})
	}
}
