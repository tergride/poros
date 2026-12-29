package engine

import "testing"

func TestKillSwitchStopAfterUnconfirmedArm(t *testing.T) {
	g := &fakeGuard{rights: true, loseArmReply: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	k.conn.lifecycle.Lock()
	err := k.armBlock()
	k.conn.lifecycle.Unlock()
	if err == nil || !g.on() {
		t.Fatalf("expected the guard to outlive its first reply: %v", err)
	}
	if block := k.KillSwitchState(); block.Error != ReasonKillSwitchFailed || block.On || !block.GuardUnknown || !block.needsStop() {
		t.Fatalf("unconfirmed guard must allow Stop without claiming protection: %+v", block)
	}
	if err = k.reserveInstall(); err == nil {
		t.Fatal("allowed an update before confirming the guard state")
	}
	g.failFind.Store(true)
	k.StopConnection()
	if state := waitState(t, k.states); state.Error != ReasonKillSwitchReleaseFailed || !g.on() {
		t.Fatalf("failed lookup must leave the guard available to retry: %+v", state)
	}
	g.failFind.Store(false)
	k.StopConnection()
	if state := waitState(t, k.states); state.Error != "" || g.on() || k.KillSwitchState().needsStop() {
		t.Fatalf("failed to stop the original guard: %+v", state)
	}
	if arms, disarms := g.counts(); arms != 1 || disarms != 1 {
		t.Fatalf("unexpected guard replacements: %d arms, %d disarms", arms, disarms)
	}
}
