package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"PorosCore/internal/boxmain"
)

type failingCloseNetwork struct {
	err  error
	lost <-chan struct{}
}

func (n failingCloseNetwork) Close() error          { return n.err }
func (n failingCloseNetwork) Lost() <-chan struct{} { return n.lost }

type missingReleaseAck struct {
	err   error
	calls int
}

func (*missingReleaseAck) Error() string { return "missing release acknowledgement" }
func (m *missingReleaseAck) ConfirmRelease(context.Context) error {
	m.calls++
	return m.err
}

type lostTunnel struct{ failingCloseNetwork }

func (lostTunnel) Revoke() error { return nil }

func TestStopRetriesLostTunnelAcknowledgement(t *testing.T) {
	guard := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, guard, tempDir(t), KillSwitchOff)
	if _, err := k.StartConnection(); err != nil {
		t.Fatal(err)
	}
	if state := waitState(t, k.states); state.State != ConnectionRunning {
		t.Fatalf("start: %+v", state)
	}
	ack := &missingReleaseAck{err: errors.New("adapter still present")}
	lost := make(chan struct{})
	close(lost)
	k.conn.lifecycle.Lock()
	r := k.conn.running
	r.network = lostTunnel{failingCloseNetwork{err: ack, lost: lost}}
	r.tun = true
	err := k.armBlock()
	k.conn.lifecycle.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	k.watchNetwork(r)
	if s := waitState(t, k.states); s.Error != ReasonTunUnavailable || ack.calls != 0 {
		t.Fatalf("loss: %+v, checks: %d", s, ack.calls)
	}
	stop := func() ConnectionState {
		t.Helper()
		if _, err := k.StopConnection(); err != nil {
			t.Fatal(err)
		}
		return waitState(t, k.states)
	}
	guard.failDisarm.Store(true)
	if s := stop(); s.Error != ReasonStopFailed || !guard.on() || ack.calls != 0 {
		t.Fatalf("checked release before disarming the guard: %+v, checks: %d", s, ack.calls)
	}
	guard.failDisarm.Store(false)
	if s := stop(); s.Error != ReasonStopFailed || guard.on() || ack.calls != 1 {
		t.Fatalf("unconfirmed stop: %+v, checks: %d", s, ack.calls)
	}
	if err := k.reserveInstall(); reason(err) != ReasonStopFailed {
		t.Fatalf("installation before confirmation: %v", err)
	}
	ack.err = nil
	if s := stop(); s.State != ConnectionIdle || s.Error != "" || s.ErrorText != "" || ack.calls != 2 {
		t.Fatalf("confirmed stop: %+v, checks: %d", s, ack.calls)
	}
	if err := k.stopForDataChange(false); err != nil {
		t.Fatalf("confirmed release still blocks a data change: %v", err)
	}
}

func TestRunningConnectionCloseTimeout(t *testing.T) {
	port := freePort(t)
	held, err := holdMarks(port, false)
	if err != nil {
		t.Fatal(err)
	}
	defer held.release()
	box, cancel, err := boxmain.Create([]byte(`{"outbounds":[{"type":"direct","tag":"direct"}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	networkErr := errors.New("test network close failed")
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		// Release only after checking the marker. synctest waits for the close goroutine to finish.
		defer close(release)
		r := &runningConnection{
			box:     box,
			marks:   held,
			network: failingCloseNetwork{err: networkErr},
			cancel: func() {
				<-release
				cancel()
			},
		}
		result := make(chan error, 1)
		start := time.Now()
		go func() { result <- r.close(time.Second) }()
		select {
		case err := <-result:
			if elapsed := time.Since(start); elapsed != time.Second {
				t.Errorf("close took %v, want one second", elapsed)
			}
			if !errors.Is(err, networkErr) || shutdownFailure(err) != ReasonStopTimeout {
				t.Errorf("expected both timeout and network close errors, got %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("close waited for the blocked cancellation past its timeout")
		}
		again, err := holdMarks(port, false)
		if err != nil {
			t.Fatalf("the blocked connection kept the port marker: %v", err)
		}
		again.release()
	})
	if box.Context().Err() == nil {
		cancel()
		box.Close()
		t.Fatal("the blocked cancellation did not finish")
	}
}

type heldView struct {
	revoked, closed chan struct{}
}

func (n *heldView) Close() error          { close(n.closed); return nil }
func (n *heldView) Revoke() error         { close(n.revoked); return nil }
func (n *heldView) Lost() <-chan struct{} { return n.revoked }

func TestRunningConnectionRetainsViewOnTimeout(t *testing.T) {
	box, cancel, err := boxmain.Create([]byte(`{"outbounds":[{"type":"direct","tag":"direct"}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		reader := make(chan struct{})
		view := &heldView{revoked: make(chan struct{}), closed: make(chan struct{})}
		r := &runningConnection{box: box, network: view, cancel: func() { <-reader; cancel() }}
		if err := r.close(time.Second); !errors.Is(err, errCloseTimeout) {
			t.Errorf("stop: %v", err)
		}
		select {
		case <-view.revoked:
		default:
			t.Error("the adapter owner was not notified")
		}
		select {
		case <-view.closed:
			t.Error("closed the mapping before the reader exited")
		default:
		}
		close(reader)
		synctest.Wait()
		select {
		case <-view.closed:
		default:
			t.Error("the mapping outlived its reader")
		}
	})
}

func TestStopBeforeRunningPublication(t *testing.T) {
	guarded := make(chan struct{})
	release := make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	e, states := openConnectionTestWith(t, func(method string, data any) {
		if method == EventKillSwitchChanged && data.(KillSwitchState).On {
			// The engines are live when protection is announced, before Running.
			close(guarded)
			<-release
		}
	})
	defer resume()
	useServer(t, e, "trojan://secret@127.0.0.1:1?security=none#local")
	setMode(t, e, KillSwitchConnected)
	start, err := e.StartConnection()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-guarded:
	case <-time.After(5 * time.Second):
		t.Fatal("the connection did not reach the guard")
	}
	if e.conn.box.Load() == nil || e.ConnectionState().State != ConnectionStarting {
		t.Fatal("expected a pending start with live engines")
	}
	stopping, err := e.StopConnection()
	resume()
	if err != nil || stopping.State != ConnectionStopping || stopping.RequestID <= start.RequestID {
		t.Fatalf("stop: %+v, %v", stopping, err)
	}
	if s := waitState(t, states); s.State != ConnectionIdle || s.Error != "" || s.RequestID != stopping.RequestID {
		t.Fatalf("the old start outlived Stop: %+v", s)
	}
	if e.conn.box.Load() != nil || e.KillSwitchState().On {
		t.Fatal("Stop left a runtime or protection behind")
	}
}

func TestOverlappingStopsKeepRuntimeFailure(t *testing.T) {
	k := openKillSwitchTest(t, nil, tempDir(t), KillSwitchOff)
	if _, err := k.StartConnection(); err != nil {
		t.Fatal(err)
	}
	if state := waitState(t, k.states); state.State != ConnectionRunning {
		t.Fatalf("start: %+v", state)
	}
	k.conn.lifecycle.Lock()
	r := k.conn.running
	r.network = failingCloseNetwork{err: errors.New("unconfirmed network close")}
	cancel := r.cancel
	r.cancel = func() {
		// The second Stop supersedes the first while it still owns the runtime.
		if _, err := k.StopConnection(); err != nil {
			t.Error(err)
		}
		cancel()
	}
	k.conn.lifecycle.Unlock()
	first, err := k.StopConnection()
	if err != nil {
		t.Fatal(err)
	}
	state := waitState(t, k.states)
	if state.RequestID <= first.RequestID || state.State != ConnectionIdle || state.Error != ReasonStopFailed ||
		!strings.Contains(state.ErrorText, "unconfirmed network close") {
		t.Fatalf("the second Stop lost the runtime failure: %+v", state)
	}
	if err := k.reserveInstall(); reason(err) != ReasonStopFailed {
		t.Fatalf("installation after overlapping stops: %v", err)
	}
}

func TestNetworkLossBelongsToOneConnection(t *testing.T) {
	k := openKillSwitchTest(t, nil, tempDir(t), KillSwitchOff)
	start := func() ConnectionState {
		t.Helper()
		if _, err := k.StartConnection(); err != nil {
			t.Fatal(err)
		}
		s := waitState(t, k.states)
		if s.State != ConnectionRunning || s.Error != "" {
			t.Fatalf("start: %+v", s)
		}
		return s
	}
	first := start()
	lost := make(chan struct{})
	close(lost)
	k.conn.lifecycle.Lock()
	r := k.conn.running
	r.network = failingCloseNetwork{err: errors.New("test close failed"), lost: lost}
	k.conn.lifecycle.Unlock()
	k.watchNetwork(r)
	if s := waitState(t, k.states); s.State != ConnectionIdle || s.RequestID != first.RequestID ||
		s.Error != ReasonTunUnavailable || !strings.Contains(s.ErrorText, "test close failed") {
		t.Fatalf("network loss: %+v", s)
	}
	if err := k.stopForDataChange(false); reason(err) != ReasonStopFailed {
		t.Fatalf("data change after a failed network close: %v", err)
	}
	if err := k.reserveInstall(); reason(err) != ReasonStopFailed {
		t.Fatalf("install after a failed network close: %v", err)
	}
	next := start()
	k.watchNetwork(r)
	if s := k.ConnectionState(); s.State != ConnectionRunning || s.RequestID != next.RequestID || len(k.states) != 0 {
		t.Fatalf("an old network notification affected the new connection: %+v", s)
	}
	if err := k.stopForDataChange(true); err != nil {
		t.Fatalf("confirmed shutdown of the new connection: %v", err)
	}
}
