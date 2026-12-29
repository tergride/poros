package engine

import (
	"context"
	"reflect"
	"testing"
)

func checkProfileHandoverReleased(t *testing.T, e *Engine) {
	t.Helper()
	e.conn.mu.Lock()
	err := e.conn.reservationError()
	e.conn.mu.Unlock()
	if err != nil {
		t.Fatalf("the connection is still reserved: %v", err)
	}
}

func TestProfileHandoverReservesUntilCancel(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	e.client.Transport = feedTransport{}
	file, err := e.CreateBackup(BackupParts{Parts: []string{BackupSettings}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	active := ConnectionState{State: ConnectionRunning, ServerID: "test-server", RequestID: 5}
	e.conn.mu.Lock()
	e.conn.serial, e.conn.state, e.conn.cancelStart = active.RequestID, active, cancel
	e.conn.mu.Unlock()

	handlers := e.Handlers()
	handover := handlers[MethodAppHandOver]
	if _, err := handover(t.Context(), []byte(`{"protection":"prepare","stop":false}`)); reason(err) != ReasonProfileBusy {
		t.Fatalf("prepare without permission to stop: %v", err)
	}
	if !reflect.DeepEqual(e.ConnectionState(), active) || ctx.Err() != nil {
		t.Fatal("refusing the handover changed the active connection")
	}
	checkProfileHandoverReleased(t, e)
	if _, err := handover(t.Context(), []byte(`{"protection":"prepare","stop":true}`)); err != nil {
		t.Fatal(err)
	}
	if got := e.ConnectionState(); got.State != ConnectionIdle || got.RequestID == active.RequestID || ctx.Err() == nil {
		t.Fatal("prepare returned before the active request stopped")
	}
	if _, err := e.StartConnection(); reason(err) != ReasonProfileBusy {
		t.Fatalf("start during handover: %v", err)
	}
	e.upd.mu.Lock()
	e.upd.ready.Version = "0.1.1"
	e.upd.state.setReady(e.upd.ready)
	e.upd.mu.Unlock()
	if _, err := handlers[MethodUpdatesInstall](t.Context(), []byte(`{"version":"0.1.1"}`)); reason(err) != ReasonProfileBusy {
		t.Fatalf("install during handover: %v", err)
	}
	if _, err := e.RestoreBackup(BackupRestore{Text: file.Text}); reason(err) != ReasonProfileBusy {
		t.Fatalf("restore during handover: %v", err)
	}
	if _, err := handover(t.Context(), []byte(`{"protection":"cancel"}`)); err != nil {
		t.Fatal(err)
	}
	checkProfileHandoverReleased(t, e)
}

func TestProfileHandoverRejectsUnconfirmedStop(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	e.conn.mu.Lock()
	e.conn.state.Error = ReasonStopTimeout
	e.conn.mu.Unlock()
	handover := e.Handlers()[MethodAppHandOver]
	if _, err := handover(t.Context(), []byte(`{"protection":"prepare","stop":true}`)); reason(err) != ReasonStopTimeout {
		t.Fatalf("prepare after an unconfirmed stop: %v", err)
	}
	checkProfileHandoverReleased(t, e)
}

func TestProfileHandoverRequiresConsentForIdleRefusal(t *testing.T) {
	k := openKillSwitchTest(t, &fakeGuard{}, tempDir(t), KillSwitchConnected)
	restoreHeldConnection(t, k.Engine)
	handover := k.Handlers()[MethodAppHandOver]
	if _, err := handover(t.Context(), []byte(`{"protection":"prepare","stop":false}`)); reason(err) != ReasonProfileBusy {
		t.Fatalf("prepare without permission to stop the refusal: %v", err)
	}
	if k.ConnectionState().State != ConnectionIdle || !k.KillSwitchState().On || !refusing(k.Engine) {
		t.Fatal("declining the stop must leave the idle refusal in place")
	}
	checkProfileHandoverReleased(t, k.Engine)
	confirmIdleProfileHandover(t, k.Engine)
}

func TestProfileHandoverRetriesIdleBlockRemoval(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	k.conn.lifecycle.Lock()
	err := k.armBlock()
	k.conn.lifecycle.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	g.failDisarm.Store(true)
	handover := k.Handlers()[MethodAppHandOver]
	if _, err := handover(t.Context(), []byte(`{"protection":"prepare","stop":true}`)); reason(err) != ReasonKillSwitchReleaseFailed {
		t.Fatalf("prepare without confirmed block removal: %v", err)
	}
	if !g.on() || k.KillSwitchState().Error != ReasonKillSwitchReleaseFailed {
		t.Fatal("the failed removal must stay visible")
	}
	checkProfileHandoverReleased(t, k.Engine)
	g.failDisarm.Store(false)
	confirmIdleProfileHandover(t, k.Engine)
	if g.on() {
		t.Fatal("the retry left the guard active")
	}
}

func confirmIdleProfileHandover(t *testing.T, e *Engine) {
	t.Helper()
	handover := e.Handlers()[MethodAppHandOver]
	if _, err := handover(t.Context(), []byte(`{"protection":"prepare","stop":true}`)); err != nil {
		t.Fatal(err)
	}
	if state := e.ConnectionState(); state.State != ConnectionIdle || state.Error != "" {
		t.Fatalf("prepare returned without a confirmed stop: %+v", state)
	}
	if block := e.KillSwitchState(); block.On || block.Activating || block.Error != "" || refusing(e) {
		t.Fatalf("prepare returned before idle protection stopped: %+v", block)
	}
	if err := e.reserveInstall(); reason(err) != ReasonProfileBusy {
		t.Fatalf("install during profile handover: %v", err)
	}
	if _, err := handover(t.Context(), []byte(`{"protection":"cancel"}`)); err != nil {
		t.Fatal(err)
	}
	checkProfileHandoverReleased(t, e)
}
