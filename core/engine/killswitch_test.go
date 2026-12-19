package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"PorosCore/config"
)

// fakeGuard keeps a block that is only a flag, the way the guard process keeps it for a window: a new engine on the
// same guard finds the block the previous one left.
type fakeGuard struct {
	mu      sync.Mutex
	rights  bool
	block   *fakeLink
	local   *fakeLocalBlock
	waiting atomic.Bool
	// taken is the block of another Poros on the computer.
	taken    bool
	arms     int
	disarms  int
	whileRun bool
	engine   *Engine
	// keptFor is the updater the block was kept for.
	keptFor int
}

type fakeLink struct {
	guard      *fakeGuard
	lost       chan struct{}
	once       sync.Once
	reason     string
	compatible atomic.Bool
	changed    chan struct{}
}

type fakeLocalBlock struct {
	lost chan struct{}
	once sync.Once
}

func (b *fakeLocalBlock) Lost() <-chan struct{} { return b.lost }
func (b *fakeLocalBlock) Disarm()               { b.once.Do(func() { close(b.lost) }) }

func (g *fakeGuard) ArmLocal() (LocalBlock, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.rights {
		return nil, nil
	}
	g.local = &fakeLocalBlock{lost: make(chan struct{})}
	return g.local, nil
}

func (g *fakeGuard) Find() (GuardLink, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.block == nil {
		return nil, nil
	}
	return g.block, nil
}

func (g *fakeGuard) setStandby(want bool) { g.waiting.Store(want && g.rights) }

func (g *fakeGuard) Arm() (GuardLink, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.block != nil {
		return g.block, nil
	}
	if g.taken {
		return nil, errGuardTaken
	}
	if !g.rights {
		return nil, errGuardRights
	}
	g.arms++
	g.waiting.Store(false)
	// The block must be on before the connection: it is armed while nothing runs yet.
	if g.engine != nil && g.engine.conn.box.Load() != nil {
		g.whileRun = true
	}
	g.block = &fakeLink{guard: g, lost: make(chan struct{}), changed: make(chan struct{}, 1)}
	return g.block, nil
}

func (l *fakeLink) Lost() <-chan struct{} { return l.lost }
func (l *fakeLink) Reason() string        { return l.reason }
func (l *fakeLink) Close() error          { return nil }

func (l *fakeLink) Compatible() bool         { return l.compatible.Load() }
func (l *fakeLink) Changed() <-chan struct{} { return l.changed }

func (l *fakeLink) KeepFor(updater int) error {
	l.guard.mu.Lock()
	defer l.guard.mu.Unlock()
	l.guard.keptFor = updater
	return nil
}

// setCompatible is the guard finding or losing the driver of WinDivert.
func (l *fakeLink) setCompatible(on bool) {
	l.compatible.Store(on)
	l.changed <- struct{}{}
}

func (l *fakeLink) Disarm() error {
	l.guard.mu.Lock()
	defer l.guard.mu.Unlock()
	l.guard.disarms++
	l.guard.block = nil
	l.once.Do(func() { close(l.lost) })
	return nil
}

// fail is the guard losing its rules: the block goes away on its own.
func (l *fakeLink) fail(reason string) {
	l.guard.mu.Lock()
	l.guard.block = nil
	l.reason = reason
	l.guard.mu.Unlock()
	l.once.Do(func() { close(l.lost) })
}

func (g *fakeGuard) on() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.block != nil
}

func (g *fakeGuard) current() *fakeLink {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.block
}

func (g *fakeGuard) counts() (arms, disarms int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.arms, g.disarms
}

type ksTest struct {
	*Engine
	states chan ConnectionState
	blocks chan KillSwitchState
	close  func()
}

// openKillSwitchTest opens an engine with the guard and a server for its connection; the server is not there,
// which a start does not notice. A nil guard is a core without a kill switch.
func openKillSwitchTest(t *testing.T, g *fakeGuard, dir, mode string) ksTest {
	t.Helper()
	return openWindowTest(t, g, dir, mode, 0)
}

// openWindowTest opens the engine as a core of the Poros window with the PID window.
func openWindowTest(t *testing.T, g *fakeGuard, dir, mode string, window int) ksTest {
	t.Helper()
	return openUpdatedWindowTest(t, g, dir, mode, window, 0)
}

// openUpdatedWindowTest opens the engine as a core of the window that the update of the window previous started.
func openUpdatedWindowTest(t *testing.T, g *fakeGuard, dir, mode string, window, previous int) ksTest {
	t.Helper()
	k := ksTest{states: make(chan ConnectionState, 64), blocks: make(chan KillSwitchState, 64)}
	var guard Guard
	if g != nil {
		guard = g
	}
	e, err := Open(Config{DataDir: dir, MixedPort: freePort(t), Guard: guard, Window: window, PreviousWindow: previous, Notify: func(method string, params any) {
		switch method {
		case EventConnectionChanged:
			k.states <- params.(ConnectionState)
		case EventKillSwitchChanged:
			k.blocks <- params.(KillSwitchState)
		}
	}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	k.Engine = e
	k.close = sync.OnceFunc(func() { e.Close() })
	t.Cleanup(k.close)
	e.presets = append(e.presets,
		presetRecord{ID: "through", Preset: config.Preset{Name: "Through", DefaultOutbound: config.OutboundProxy}},
		// split sends 127.0.0.1 directly and the rest through the server.
		presetRecord{ID: "split", Preset: config.Preset{Name: "Split", DefaultOutbound: config.OutboundProxy, Rules: []config.Rule{
			{Action: config.ActionRoute, Outbound: config.OutboundDirect, IPCIDR: []string{"127.0.0.1/32"}},
		}}})
	if g != nil {
		g.mu.Lock()
		g.engine = e
		g.mu.Unlock()
	}
	if settings, _ := e.Settings(); settings.Server == "" {
		useServer(t, e, fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=none#local", freePort(t)))
	}
	setMode(t, e, mode)
	return k
}

func setMode(t *testing.T, e *Engine, mode string) {
	t.Helper()
	settings, _ := e.Settings()
	settings.KillSwitch = mode
	if _, err := e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
}

// waitBlock waits for the kill switch to say the block is on or off.
func waitBlock(t *testing.T, e *Engine, on bool) KillSwitchState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		state := e.KillSwitchState()
		if state.On == on {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("the block did not turn on=%v: %+v", on, state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func setSettings(t *testing.T, e *Engine, change func(*Settings)) {
	t.Helper()
	settings, _ := e.Settings()
	change(&settings)
	if _, err := e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
}

// refusing tells whether the refusal of the kill switch runs.
func refusing(e *Engine) bool {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	return e.conn.running != nil && e.conn.running.refusing
}

// failReconnect makes the next start fail, as a lost connection does: the server is gone.
func failReconnect(t *testing.T, k ksTest) ConnectionState {
	t.Helper()
	setSettings(t, k.Engine, func(s *Settings) { s.Server = "" })
	k.StartConnection()
	return waitState(t, k.states)
}

func TestKillSwitchTellsTheCompatibleMode(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	e := k.Engine
	if err := e.armBlock(); err != nil {
		t.Fatal(err)
	}
	link := g.current()
	wait := func(want bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); e.KillSwitchState().Compatible != want; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("compatible must be %t: %+v", want, e.KillSwitchState())
			}
		}
	}
	wait(false)
	link.setCompatible(true)
	wait(true)
	link.setCompatible(false)
	wait(false)
	link.setCompatible(true)
	wait(true)
	// The mode is of the block: it goes with it.
	e.conn.lifecycle.Lock()
	e.disarmBlock()
	e.conn.lifecycle.Unlock()
	wait(false)
}

func TestKillSwitchWithoutTunNeedsNoRights(t *testing.T) {
	g := &fakeGuard{}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	if k.KillSwitchState().On {
		t.Fatal("the connected mode holds nothing before a Start")
	}
	k.StartConnection()
	if state := waitState(t, k.states); state.State != ConnectionRunning || state.Error != "" {
		t.Fatalf("a connection without TUN needs no rights for the kill switch: %+v", state)
	}
	if state := k.KillSwitchState(); !state.On || state.Full || state.Error != "" || g.on() {
		t.Fatalf("the kill switch guards the connection without a block of Windows: %+v, block %v", state, g.on())
	}
	k.StopConnection()
	waitState(t, k.states)
	if state := k.KillSwitchState(); state != (KillSwitchState{}) || refusing(k.Engine) {
		t.Fatalf("Stop lets everything go: %+v", state)
	}
}

func TestKillSwitchRefusesTheServerAfterALostConnection(t *testing.T) {
	direct := webPage(t)
	k := openKillSwitchTest(t, &fakeGuard{}, tempDir(t), KillSwitchConnected)
	setSettings(t, k.Engine, func(s *Settings) { s.Preset = "split" })
	k.StartConnection()
	waitState(t, k.states)

	state := failReconnect(t, k)
	if state.State != ConnectionIdle || state.Error != ReasonNoServer {
		t.Fatalf("the reconnect must fail: %+v", state)
	}
	if !refusing(k.Engine) || !k.KillSwitchState().On || k.KillSwitchState().Full {
		t.Fatalf("a lost connection brings the refusal up: %+v", k.KillSwitchState())
	}
	// The preset still works: its direct site opens, and what went through the server is refused.
	if body, err := fetchThrough(k.Engine, direct); err != nil || body != "through the server" {
		t.Errorf("the direct site of the preset: %q, %v", body, err)
	}
	if _, err := fetchThrough(k.Engine, "http://127.0.0.2:1/"); err == nil {
		t.Error("the traffic of the server went out")
	}

	k.StopConnection()
	waitState(t, k.states)
	if refusing(k.Engine) || k.KillSwitchState().On {
		t.Fatalf("Stop ends the refusal: %+v", k.KillSwitchState())
	}
	if _, err := fetchThrough(k.Engine, direct); err == nil {
		t.Error("the local proxy still answers after Stop")
	}
}

func TestKillSwitchFirstFailedStartHoldsNothing(t *testing.T) {
	k := openKillSwitchTest(t, &fakeGuard{}, tempDir(t), KillSwitchConnected)
	failReconnect(t, k)
	if refusing(k.Engine) || k.KillSwitchState().On {
		t.Fatalf("a start that never ran has nothing to hold: %+v", k.KillSwitchState())
	}
}

func TestKillSwitchStandbyOnlyBetweenTunConnections(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	waitIdle := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for g.waiting.Load() != want && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if g.waiting.Load() != want || k.KillSwitchState().On || g.on() {
			t.Fatalf("want standby %t without a block, got %t, %+v", want, g.waiting.Load(), k.KillSwitchState())
		}
	}
	k.StartKillSwitch()
	waitIdle(false)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	waitIdle(true)
	k.conn.lifecycle.Lock()
	err := k.armBlock()
	k.conn.lifecycle.Unlock()
	if err != nil || g.waiting.Load() || !g.on() || !k.KillSwitchState().Full {
		t.Fatalf("activation: %+v, %v", k.KillSwitchState(), err)
	}
	k.StopConnection()
	waitIdle(true)
	setMode(t, k.Engine, KillSwitchOff)
	waitIdle(false)
	setMode(t, k.Engine, KillSwitchConnected)
	waitIdle(true)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = false })
	waitIdle(false)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	waitIdle(true)
	k.close()
	waitIdle(false)
}

func TestKillSwitchAlways(t *testing.T) {
	k := openKillSwitchTest(t, &fakeGuard{}, tempDir(t), KillSwitchAlways)
	k.StartKillSwitch()
	if !refusing(k.Engine) || !k.KillSwitchState().On {
		t.Fatalf("the always mode refuses from the start: %+v", k.KillSwitchState())
	}
	k.StartConnection()
	if state := waitState(t, k.states); state.State != ConnectionRunning || refusing(k.Engine) {
		t.Fatalf("the connection replaces the refusal: %+v", state)
	}
	k.StopConnection()
	waitState(t, k.states)
	if !refusing(k.Engine) {
		t.Fatal("Stop brings the refusal back in the always mode")
	}

	// Connected without a lost connection holds nothing; always refuses again; off lets everything go.
	setMode(t, k.Engine, KillSwitchConnected)
	waitBlock(t, k.Engine, false)
	setMode(t, k.Engine, KillSwitchAlways)
	waitBlock(t, k.Engine, true)
	if !refusing(k.Engine) {
		t.Fatal("always without a connection refuses at once")
	}
	setMode(t, k.Engine, KillSwitchOff)
	waitBlock(t, k.Engine, false)
	if refusing(k.Engine) {
		t.Fatal("off left the refusal running")
	}
}

func TestKillSwitchModeWhileConnected(t *testing.T) {
	k := openKillSwitchTest(t, &fakeGuard{}, tempDir(t), KillSwitchOff)
	k.StartConnection()
	waitState(t, k.states)
	if k.KillSwitchState().On {
		t.Fatal("the kill switch is off")
	}
	// The mode takes effect without a reconnect.
	setMode(t, k.Engine, KillSwitchConnected)
	waitBlock(t, k.Engine, true)
	setMode(t, k.Engine, KillSwitchOff)
	waitBlock(t, k.Engine, false)
	if k.ConnectionState().State != ConnectionRunning {
		t.Fatal("the connection must keep running")
	}
}

// Tests run without administrator rights, so the TUN never comes up: they see what a core that came back without
// rights sees.
func TestKillSwitchWithTunWithoutItsTun(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	k.StartConnection()
	if state := waitState(t, k.states); state.Error != ReasonNeedsElevation {
		t.Fatalf("TUN without rights: %+v", state)
	}
	if g.on() || k.KillSwitchState().On {
		t.Fatal("a start that never ran left a block")
	}

	// Always with TUN holds the block of Windows while its TUN cannot come up: the whole internet waits.
	setMode(t, k.Engine, KillSwitchAlways)
	state := waitBlock(t, k.Engine, true)
	if !g.on() || !state.Full || !refusing(k.Engine) {
		t.Fatalf("always with TUN and no TUN: %+v, block %v", state, g.on())
	}
	// Without TUN in the settings the refusal comes again without the block.
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = false })
	deadline := time.Now().Add(5 * time.Second)
	for (g.on() || k.KillSwitchState().Full) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if state := k.KillSwitchState(); g.on() || state.Full || !state.On || !refusing(k.Engine) {
		t.Fatalf("without TUN: %+v, block %v", state, g.on())
	}
}

func TestKillSwitchAlwaysWithTunAsksForRights(t *testing.T) {
	g := &fakeGuard{}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchOff)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	setMode(t, k.Engine, KillSwitchAlways)
	deadline := time.Now().Add(5 * time.Second)
	for !refusing(k.Engine) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	state := k.KillSwitchState()
	if state.Error != ReasonKillSwitchNeedsElevation || !state.On || !refusing(k.Engine) {
		t.Fatalf("the refusal runs without its TUN and asks for rights: %+v", state)
	}

	unsupported := openKillSwitchTest(t, nil, tempDir(t), KillSwitchOff)
	setSettings(t, unsupported.Engine, func(s *Settings) { s.Tun = true })
	setMode(t, unsupported.Engine, KillSwitchAlways)
	deadline = time.Now().Add(5 * time.Second)
	for unsupported.KillSwitchState().Error == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if state := unsupported.KillSwitchState(); state.Error != ReasonKillSwitchFailed {
		t.Errorf("without a guard the block fails: %+v", state)
	}

	// The block of another Poros on the computer: rights would not help, and the reason says whose it is.
	taken := openKillSwitchTest(t, &fakeGuard{taken: true, rights: true}, tempDir(t), KillSwitchOff)
	setSettings(t, taken.Engine, func(s *Settings) { s.Tun = true })
	setMode(t, taken.Engine, KillSwitchAlways)
	deadline = time.Now().Add(5 * time.Second)
	for taken.KillSwitchState().Error == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if state := taken.KillSwitchState(); state.Error != ReasonKillSwitchTaken {
		t.Errorf("the block of another Poros: %+v", state)
	}
}

func TestKillSwitchGoesOnWithTheNextCoreOfTheWindow(t *testing.T) {
	g := &fakeGuard{rights: true}
	dir := tempDir(t)
	first := openWindowTest(t, g, dir, KillSwitchConnected, 42)
	first.StartConnection()
	waitState(t, first.states)
	// The shell replaces the core: what the kill switch held goes to the next one.
	first.HandOver()
	first.close()

	next := openWindowTest(t, g, dir, KillSwitchConnected, 42)
	next.StartKillSwitch()
	if !refusing(next.Engine) || !next.KillSwitchState().On {
		t.Fatalf("the next core of the window refuses: %+v", next.KillSwitchState())
	}
	// A core that exits for good takes its mark along.
	next.close()
	last := openWindowTest(t, g, dir, KillSwitchConnected, 42)
	last.StartKillSwitch()
	if refusing(last.Engine) || last.KillSwitchState().On {
		t.Fatalf("Exit let the kill switch go: %+v", last.KillSwitchState())
	}

	// The mark of another window is a Poros that is gone.
	last.StartConnection()
	waitState(t, last.states)
	last.HandOver()
	last.close()
	other := openWindowTest(t, g, dir, KillSwitchConnected, 43)
	other.StartKillSwitch()
	if refusing(other.Engine) {
		t.Fatal("a core of another window took over the refusal")
	}
	if _, err := os.Stat(filepath.Join(dir, markFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the mark of another window must go: %v", err)
	}
}

type unavailableUpdateGuard struct{ GuardLink }

func (unavailableUpdateGuard) KeepFor(int) error { return errors.New("guard refused update") }

func TestKillSwitchRejectsUnprotectedUpdate(t *testing.T) {
	e := &Engine{}
	e.ks.guarding, e.ks.tun = true, true
	for _, link := range []GuardLink{nil, unavailableUpdateGuard{}} {
		e.ks.link = link
		_, err := e.Handlers()[MethodUpdatesHandOver](t.Context(), json.RawMessage(`{"updater":7}`))
		if reason(err) != ReasonUpdateProtection || e.ks.handover.Load() {
			t.Fatalf("failed transfer must leave the session intact: %v", err)
		}
	}
	e.ks.link, e.ks.tun = nil, false
	if err := e.HandOverUpdate(7); err != nil || !e.ks.handover.Load() {
		t.Fatalf("proxy without TUN: %v", err)
	}
	if err := e.HandOverUpdate(0); err != nil || e.ks.handover.Load() {
		t.Fatalf("canceled update: %v", err)
	}
}

// An update leaves what the kill switch holds to the window the updater starts, and the block of Windows to the
// updater meanwhile; with nothing held Poros goes as on exit.
func TestKillSwitchGoesOnAfterAnUpdate(t *testing.T) {
	g := &fakeGuard{rights: true}
	dir := tempDir(t)
	first := openWindowTest(t, g, dir, KillSwitchConnected, 42)
	first.HandOverUpdate(7)
	if first.ks.handover.Load() {
		t.Fatal("the connected mode holds nothing without a connection, yet the core handed it over")
	}
	first.StartConnection()
	waitState(t, first.states)
	// The block of a connection with TUN, which runs without it here: the tests have no rights.
	first.conn.lifecycle.Lock()
	err := first.armBlock()
	first.conn.lifecycle.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	first.HandOverUpdate(7)
	first.close()
	g.mu.Lock()
	keptFor := g.keptFor
	g.mu.Unlock()
	if keptFor != 7 || !g.on() {
		t.Fatalf("the block must stay for the updater: kept for %d, on %v", keptFor, g.on())
	}

	next := openUpdatedWindowTest(t, g, dir, KillSwitchConnected, 43, 42)
	next.StartKillSwitch()
	if !refusing(next.Engine) || !next.KillSwitchState().On {
		t.Fatalf("the window after the update refuses: %+v", next.KillSwitchState())
	}
	// The mark is of the new window from then on, for its next core.
	next.HandOver()
	next.close()
	again := openWindowTest(t, g, dir, KillSwitchConnected, 43)
	again.StartKillSwitch()
	if !refusing(again.Engine) {
		t.Fatalf("the next core of the new window refuses: %+v", again.KillSwitchState())
	}
	again.StopConnection()
	waitState(t, again.states)
	if refusing(again.Engine) || again.KillSwitchState().On {
		t.Fatalf("Stop lets it go: %+v", again.KillSwitchState())
	}
}

func TestKillSwitchLocalBlockOutlivesTheGuard(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	arm := func() {
		t.Helper()
		k.conn.lifecycle.Lock()
		defer k.conn.lifecycle.Unlock()
		if err := k.armBlock(); err != nil {
			t.Fatal(err)
		}
	}
	arm()
	local := g.local
	if local == nil {
		t.Fatal("the core has no block of its own")
	}
	g.current().fail("guard stopped")
	for deadline := time.Now().Add(5 * time.Second); k.KillSwitchState().Error == ""; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the core missed the guard failure")
		}
	}
	if !k.KillSwitchState().Full || reason(k.HandOverUpdate(7)) != ReasonUpdateProtection {
		t.Fatal("the local block must hold but cannot protect an update")
	}
	arm()
	if g.local != local || k.KillSwitchState().Error != "" {
		t.Fatal("the new guard must join the existing local block")
	}
	select {
	case <-local.Lost():
		t.Fatal("the local block went away during the guard restart")
	default:
	}
	g.current().fail("guard stopped again")
	k.conn.lifecycle.Lock()
	k.disarmBlock()
	k.conn.lifecycle.Unlock()
	select {
	case <-local.Lost():
	default:
		t.Fatal("Stop left the local block on")
	}
}

func TestKillSwitchRestoresTheLocalBlock(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchOff)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	setMode(t, k.Engine, KillSwitchAlways)
	waitBlock(t, k.Engine, true)
	if !refusing(k.Engine) {
		t.Fatal("the refusal did not start")
	}
	primary := g.current()
	local := g.local
	local.Disarm()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		k.ks.mu.Lock()
		replacement := k.ks.local
		k.ks.mu.Unlock()
		if replacement != nil && replacement != local {
			k.close()
			select {
			case <-replacement.Lost():
			default:
				t.Fatal("the local block outlived its core")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the local block was not restored")
		}
	}
	if g.current() != primary {
		t.Fatal("the independent guard must stay on")
	}
}

func TestKillSwitchBlockComesBackAfterAFailure(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchOff)
	k.ks.mu.Lock()
	k.ks.rearmEvery = time.Second
	k.ks.mu.Unlock()
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	setMode(t, k.Engine, KillSwitchAlways)
	waitBlock(t, k.Engine, true)
	for !g.on() {
		time.Sleep(10 * time.Millisecond)
	}

	g.current().fail("the rules were removed")
	failed := false
	timeout := time.After(5 * time.Second)
	for !failed || !g.on() {
		select {
		case state := <-k.blocks:
			failed = failed || state.Error == ReasonKillSwitchFailed && state.ErrorText == "the rules were removed"
		case <-timeout:
			t.Fatalf("the failure was not told, or the block did not come back: %+v", k.KillSwitchState())
		case <-time.After(10 * time.Millisecond):
		}
	}
	// A second failure soon after is told, and the block comes back only once the interval since the last try has
	// passed: one that keeps failing is not tried in a loop, nor left off.
	g.current().fail("again")
	time.Sleep(100 * time.Millisecond)
	if state := k.KillSwitchState(); state.ErrorText != "again" || g.on() {
		t.Errorf("after a second failure: %+v, on %v", state, g.on())
	}
	for deadline := time.Now().Add(5 * time.Second); !g.on(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the block did not come back after the second failure: %+v", k.KillSwitchState())
		}
	}
	if arms, _ := g.counts(); arms != 3 {
		t.Errorf("the block was armed %d times, want 3", arms)
	}
}

// A try to bring the block back that fails is repeated while the connection still wants the block.
func TestKillSwitchBlockTriesAgainWhileItFails(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchOff)
	k.ks.mu.Lock()
	k.ks.rearmEvery = 200 * time.Millisecond
	k.ks.mu.Unlock()
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	setMode(t, k.Engine, KillSwitchAlways)
	waitBlock(t, k.Engine, true)
	for !g.on() {
		time.Sleep(10 * time.Millisecond)
	}

	// Another Poros takes the block for a while, as a guard that cannot start would.
	g.mu.Lock()
	g.taken = true
	g.mu.Unlock()
	g.current().fail("the rules were removed")
	time.Sleep(700 * time.Millisecond)
	if g.on() {
		t.Fatal("the block came back while it could not")
	}
	g.mu.Lock()
	g.taken = false
	g.mu.Unlock()
	for deadline := time.Now().Add(5 * time.Second); !g.on(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the block did not come back once it could: %+v", k.KillSwitchState())
		}
	}
}
