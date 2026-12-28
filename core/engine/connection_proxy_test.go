package engine

import (
	"errors"
	"sync/atomic"
	"testing"
)

type pendingStopProxy struct{ attempts atomic.Int32 }

func (*pendingStopProxy) Supported() bool { return true }
func (p *pendingStopProxy) Active() bool  { return p.attempts.Load() < 2 }

func (*pendingStopProxy) Apply(string, uint16) error {
	return errors.New("unexpected proxy activation")
}

func (p *pendingStopProxy) Clear() error {
	if p.attempts.Add(1) == 1 {
		return errors.New("proxy restore not confirmed")
	}
	return nil
}

func TestStopRetainsShutdownErrorAfterProxyRecovery(t *testing.T) {
	k := openKillSwitchTest(t, nil, tempDir(t), KillSwitchOff)
	if _, err := k.StartConnection(); err != nil {
		t.Fatal(err)
	}
	if state := waitState(t, k.states); state.State != ConnectionRunning || state.Error != "" {
		t.Fatalf("start: %+v", state)
	}
	k.conn.lifecycle.Lock()
	k.sysProxy = &pendingStopProxy{}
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
			setSettings(t, k.Engine, func(s *Settings) { s.SystemProxy, s.Tun, s.CheckIP = false, false, false })
			if _, err := k.StartConnection(); err != nil {
				t.Fatal(err)
			}
			if state := waitState(t, k.states); state.State != ConnectionRunning || state.Error != "" {
				t.Fatalf("expected a local proxy only: %+v", state)
			}
			proxy := &pendingStopProxy{}
			k.conn.lifecycle.Lock()
			k.sysProxy = proxy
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
