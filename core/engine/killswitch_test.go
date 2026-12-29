package engine

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"PorosCore/config"
	"PorosCore/internal/marker"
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
	taken        bool
	arms         int
	disarms      int
	finds        atomic.Int32
	failFind     atomic.Bool
	loseArmReply bool
	failDisarm   atomic.Bool
	whileRun     bool
	engine       *Engine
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
	lost       chan struct{}
	once       sync.Once
	failDisarm atomic.Bool
	disarms    atomic.Int32
}

func (b *fakeLocalBlock) Lost() <-chan struct{} { return b.lost }
func (b *fakeLocalBlock) lose()                 { b.once.Do(func() { close(b.lost) }) }
func (b *fakeLocalBlock) Disarm() error {
	b.disarms.Add(1)
	b.lose()
	if b.failDisarm.Load() {
		return errors.New("local release failed")
	}
	return nil
}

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
	g.finds.Add(1)
	if g.failFind.Load() {
		return nil, errors.New("guard lookup failed")
	}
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
	if g.loseArmReply {
		return nil, errGuardUnconfirmed
	}
	return g.block, nil
}

func (l *fakeLink) Lost() <-chan struct{} { return l.lost }
func (l *fakeLink) Reason() string        { return l.reason }
func (l *fakeLink) Close() error          { return nil }

func (l *fakeLink) Compatible() bool         { return l.compatible.Load() }
func (l *fakeLink) Changed() <-chan struct{} { return l.changed }

// setCompatible is the guard finding or losing the driver of WinDivert.
func (l *fakeLink) setCompatible(on bool) {
	l.compatible.Store(on)
	l.changed <- struct{}{}
}

func (l *fakeLink) Disarm() error {
	l.guard.mu.Lock()
	defer l.guard.mu.Unlock()
	l.guard.disarms++
	if l.guard.failDisarm.Load() {
		return errors.New("missing acknowledgment")
	}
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
	k := ksTest{states: make(chan ConnectionState, 64), blocks: make(chan KillSwitchState, 64)}
	var guard Guard
	if g != nil {
		guard = g
	}
	e, err := Open(Config{DataDir: dir, MixedPort: freePort(t), Guard: guard, Window: window, Notify: func(method string, params any) {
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

func TestSystemProtectionWaitsForProxyConfirmation(t *testing.T) {
	k := openKillSwitchTest(t, nil, tempDir(t), KillSwitchConnected)
	if !k.sysProxy.Supported() {
		t.Skip("no system proxy in this session")
	}
	// Refuse Apply before it can touch the real system proxy.
	k.foreignUser = true
	setSettings(t, k.Engine, func(s *Settings) { s.SystemProxy = true })
	k.StartConnection()
	state := waitState(t, k.states)
	if state.Error != ReasonSystemProxyFailed || state.SystemProxy || k.KillSwitchState().On {
		t.Fatalf("unconfirmed system proxy: %+v, %+v", state, k.KillSwitchState())
	}
	for len(k.blocks) > 0 {
		if (<-k.blocks).On {
			t.Fatal("protection was announced before confirmation")
		}
	}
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

func TestReconnectReportsBothServerAndProtectionFailures(t *testing.T) {
	k := openKillSwitchTest(t, &fakeGuard{}, tempDir(t), KillSwitchConnected)
	k.StartConnection()
	if state := waitState(t, k.states); state.State != ConnectionRunning || !k.KillSwitchState().On {
		t.Fatalf("expected a protected connection: %+v", state)
	}

	// The selected server disappears and another listener owns the new refusal port.
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	setSettings(t, k.Engine, func(s *Settings) {
		s.Server = ""
		s.ProxyPort = busy.Addr().(*net.TCPAddr).Port
	})
	if state := waitState(t, k.states); state.State != ConnectionRunning || !state.RestartRequired || !k.KillSwitchState().On {
		t.Fatalf("the new port must wait for the protected reconnect: %+v", state)
	}
	k.StartConnection()
	if state := waitState(t, k.states); state.State != ConnectionIdle || state.Error != ReasonNoServer {
		t.Fatalf("lost the original connection error: %+v", state)
	}
	if block := k.KillSwitchState(); block.Error != ReasonKillSwitchFailed || block.On || block.Full || refusing(k.Engine) {
		t.Fatalf("failed refusal reported as protected or without its own error: %+v", block)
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
	if !windowsTun {
		// The independent guard is not a network helper. An explicit request
		// for system protection with TUN selected must not be accepted.
		s, _ := k.Settings()
		s.KillSwitch = KillSwitchConnected
		if _, err := k.SetSettings(s); reason(err) != ReasonTunUnavailable {
			t.Fatalf("TUN protection without a helper: %v", err)
		}
		setSettings(t, k.Engine, func(s *Settings) { s.Tun = false })
		setMode(t, k.Engine, KillSwitchConnected)
		waitIdle(false)
		setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	} else {
		setMode(t, k.Engine, KillSwitchConnected)
	}
	waitIdle(true)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = false })
	waitIdle(false)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	waitIdle(true)
	k.close()
	waitIdle(false)
}

// Simulate the mark that the previous core of a window left on failure.
func restoreHeldConnection(t *testing.T, e *Engine) {
	t.Helper()
	setMode(t, e, KillSwitchConnected)
	e.ks.marked = true
	e.StartKillSwitch()
	if !refusing(e) {
		t.Fatal("the previous connection must be held until Stop")
	}
}

func TestKillSwitchConnectedWaitsForAConnection(t *testing.T) {
	k := openKillSwitchTest(t, &fakeGuard{}, tempDir(t), KillSwitchConnected)
	k.StartKillSwitch()
	if k.KillSwitchState().On || refusing(k.Engine) {
		t.Fatal("an idle launch must not block")
	}
	settings, _ := k.Settings()
	settings.KillSwitch = legacyKillSwitch
	if _, err := k.SetSettings(settings); reason(err) != ReasonInvalidValue {
		t.Fatalf("retired mode accepted: %v", err)
	}
	restoreHeldConnection(t, k.Engine)
	k.StopConnection()
	waitBlock(t, k.Engine, false)
	if refusing(k.Engine) {
		t.Fatal("Stop must release held traffic")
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

func openTunGuardTest(t *testing.T, g *fakeGuard) ksTest {
	t.Helper()
	// Keep even an elevated Windows test from opening a real adapter.
	if windowsTun && elevated() && !marker.Taken(marker.Tun) {
		held, err := marker.Hold(marker.Tun)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(held.Release)
	}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	setSettings(t, k.Engine, func(s *Settings) { s.Tun = true })
	return k
}

func restoreHeldTun(t *testing.T, k ksTest) {
	t.Helper()
	restoreHeldConnection(t, k.Engine)
	if !windowsTun {
		// Only Windows automatically arms an independent guard on refusal.
		// Model that guard explicitly: real helper guards must not retry a prompt.
		k.conn.lifecycle.Lock()
		_ = k.armBlock()
		k.conn.lifecycle.Unlock()
	}
}

func TestKillSwitchWithTunWithoutItsTun(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openTunGuardTest(t, g)
	want := ReasonTunUnavailable
	if windowsTun {
		want = ReasonNeedsElevation
		if elevated() {
			want = ReasonTunTaken
		}
	}
	k.StartConnection()
	if state := waitState(t, k.states); state.State != ConnectionIdle || state.Error != want {
		t.Fatalf("TUN without rights: want %s, got %+v", want, state)
	}
	if g.on() || k.KillSwitchState().On {
		t.Fatal("a start that never ran left a block")
	}

	restoreHeldTun(t, k)
	state := waitBlock(t, k.Engine, true)
	if !g.on() || !state.Full || !refusing(k.Engine) {
		t.Fatalf("held without TUN privileges: %+v, block %v", state, g.on())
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

func TestKillSwitchHeldTunAsksForRights(t *testing.T) {
	g := &fakeGuard{}
	k := openTunGuardTest(t, g)
	restoreHeldTun(t, k)
	deadline := time.Now().Add(5 * time.Second)
	for !refusing(k.Engine) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	state := k.KillSwitchState()
	if state.Error != ReasonKillSwitchNeedsElevation || !state.On || !refusing(k.Engine) {
		t.Fatalf("the refusal runs without its TUN and asks for rights: %+v", state)
	}

	unsupported := openTunGuardTest(t, nil)
	restoreHeldTun(t, unsupported)
	deadline = time.Now().Add(5 * time.Second)
	for unsupported.KillSwitchState().Error == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if state := unsupported.KillSwitchState(); state.Error != ReasonKillSwitchFailed {
		t.Errorf("without a guard the block fails: %+v", state)
	}

	// The block of another Poros on the computer: rights would not help, and the reason says whose it is.
	taken := openTunGuardTest(t, &fakeGuard{taken: true, rights: true})
	restoreHeldTun(t, taken)
	deadline = time.Now().Add(5 * time.Second)
	for taken.KillSwitchState().Error == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if state := taken.KillSwitchState(); state.Error != ReasonKillSwitchTaken {
		t.Errorf("the block of another Poros: %+v", state)
	}
}

func TestRestoreConnectionOnLaunch(t *testing.T) {
	for _, action := range []string{"exit", "stop", "disabled", "handover", "other-server", "held"} {
		t.Run(action, func(t *testing.T) {
			dir := tempDir(t)
			g := &fakeGuard{}
			first := openWindowTest(t, g, dir, KillSwitchConnected, 42)
			if first.Info().ResumeServer != "" {
				t.Fatal("a new profile has no previous connection")
			}
			first.StartConnection()
			state := waitState(t, first.states)
			if state.State != ConnectionRunning || state.ServerID == "" {
				t.Fatalf("first connection: %v", state.Error)
			}
			switch action {
			case "stop":
				first.StopConnection()
			case "disabled":
				setSettings(t, first.Engine, func(s *Settings) { s.AutoConnect = false })
			case "handover":
				first.HandOver()
			case "other-server":
				useServer(t, first.Engine, "trojan://test@127.0.0.1:12345?security=none#other")
			case "held":
				setSettings(t, first.Engine, func(s *Settings) { s.Server = "" })
				first.StartConnection()
				if waitState(t, first.states).State != ConnectionIdle || !refusing(first.Engine) {
					t.Fatal("the failed reconnect did not hold traffic")
				}
				setSettings(t, first.Engine, func(s *Settings) { s.Server = state.ServerID })
			}
			first.close()
			next := openWindowTest(t, g, dir, KillSwitchConnected, 43)
			want := ""
			if action == "exit" {
				want = state.ServerID
			}
			if got := next.Info().ResumeServer; got != want {
				t.Fatalf("resume server %q, want %q", got, want)
			}
			next.StopConnection()
			if next.Info().ResumeServer != "" {
				t.Fatal("a manual action must consume the startup request")
			}
			next.close()
			if last := openWindowTest(t, g, dir, KillSwitchConnected, 44); last.Info().ResumeServer != "" {
				t.Fatal("a second launch without a connection reused a stale request")
			}
		})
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

func TestKillSwitchStopAfterLinkLoss(t *testing.T) {
	for _, mode := range []string{"alive", "gone", "unreachable", "local"} {
		t.Run(mode, func(t *testing.T) {
			g := &fakeGuard{rights: true}
			if _, err := g.Arm(); err != nil {
				t.Fatal(err)
			}
			g.rights = mode == "local"
			k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
			k.ks.rearmed = k.now()
			k.conn.lifecycle.Lock()
			err := k.armBlock()
			k.conn.lifecycle.Unlock()
			if err != nil {
				t.Fatal(err)
			}

			// A broken pipe does not imply the window's guard has exited.
			before := g.finds.Load()
			lost := g.current()
			if mode == "gone" {
				lost.fail("guard exited")
			} else {
				g.mu.Lock()
				g.block = &fakeLink{guard: g, lost: make(chan struct{}), changed: make(chan struct{}, 1)}
				g.mu.Unlock()
				lost.once.Do(func() { close(lost.lost) })
			}
			deadline := time.After(3 * time.Second)
			for k.KillSwitchState().Error == "" {
				select {
				case <-k.blocks:
				case <-deadline:
					t.Fatal("missed control channel failure")
				}
			}
			if state := k.KillSwitchState(); !state.GuardUnknown || state.On != (mode == "local") || state.Error != ReasonKillSwitchFailed {
				t.Fatalf("only the surviving local block can confirm protection: %+v", state)
			}
			if err := k.reserveInstall(); reason(err) != ReasonUpdateDisconnect {
				t.Errorf("update before Stop: %v", err)
				k.cancelInstall()
			}
			if !k.loginBlocked(false) {
				t.Error("sign-in allowed while the independent block is unconfirmed")
			}
			if k.db.lock != nil {
				if _, err := k.prepareHandover(handoverRequest{Protection: "prepare"}); reason(err) != ReasonProfileBusy {
					t.Fatalf("profile change before Stop: %v", err)
				}
			}
			if mode == "alive" {
				file, err := k.CreateBackup(BackupParts{Parts: []string{BackupProfiles}})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := k.RestoreBackup(BackupRestore{Text: file.Text}); reason(err) != ReasonKillSwitchReleaseFailed {
					t.Fatalf("restore before Stop: %v", err)
				}
				if k.profileGeneration.Load() != 0 || !g.on() {
					t.Fatal("restore changed the profile or released the guard without confirmation")
				}
			}
			if mode == "unreachable" {
				g.failFind.Store(true)
				k.StopConnection()
				if state := waitState(t, k.states); state.Error != ReasonKillSwitchReleaseFailed || !g.on() {
					t.Fatalf("unconfirmed stop: %+v", state)
				}
				if err := k.reserveInstall(); reason(err) != ReasonKillSwitchReleaseFailed {
					t.Fatalf("update after failed lookup: %v", err)
				}
				g.failFind.Store(false)
				before++
			}
			k.StopConnection()
			if state := waitState(t, k.states); state.Error != "" || g.on() || k.KillSwitchState().needsStop() || k.KillSwitchState().Error != "" {
				t.Fatalf("Stop left a block or error behind: %+v, %+v, active=%v", state, k.KillSwitchState(), g.on())
			}
			if g.finds.Load() != before+1 {
				t.Fatal("Stop must check the window's guard exactly once")
			}
			if arms, _ := g.counts(); arms != 1 {
				t.Fatal("Stop started a new guard")
			}
			if err := k.reserveInstall(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKillSwitchStartupLookupFailure(t *testing.T) {
	for _, tc := range []struct {
		mode, failure, update string
	}{
		{KillSwitchOff, ReasonKillSwitchReleaseFailed, ReasonKillSwitchReleaseFailed},
		{KillSwitchConnected, ReasonKillSwitchFailed, ReasonUpdateDisconnect},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			g := &fakeGuard{rights: true}
			if _, err := g.Arm(); err != nil {
				t.Fatal(err)
			}
			g.failFind.Store(true)
			k := openKillSwitchTest(t, g, tempDir(t), tc.mode)
			k.StartKillSwitch()
			if state := k.KillSwitchState(); state.On || state.Error != tc.failure || state.GuardUnknown != (tc.mode != KillSwitchOff) {
				t.Fatalf("previous block treated as removed: %+v", state)
			}
			if err := k.reserveInstall(); reason(err) != tc.update {
				t.Fatalf("update during failed lookup: %v", err)
			}
			g.failFind.Store(false)
			k.StopConnection()
			if state := waitState(t, k.states); state.Error != "" || g.on() {
				t.Fatalf("Stop could not release the previous guard: %+v", state)
			}
		})
	}
}

func TestKillSwitchUnconfirmedStopPreventsInstallation(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	k.conn.lifecycle.Lock()
	err := k.armBlock()
	k.conn.lifecycle.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	g.failDisarm.Store(true)
	k.StopConnection()
	if state := waitState(t, k.states); state.Error != ReasonKillSwitchReleaseFailed {
		t.Fatalf("stop: %+v", state)
	}
	if block := k.KillSwitchState(); !g.on() || block.On || block.Error != ReasonKillSwitchReleaseFailed {
		t.Fatalf("an unconfirmed block must not be reported as active or cleared: %+v", block)
	}
	if err := k.reserveInstall(); reason(err) != ReasonKillSwitchReleaseFailed {
		t.Fatalf("an update must wait for the block to be removed: %v", err)
	}
	g.failDisarm.Store(false)
	k.StopConnection()
	if state := waitState(t, k.states); state.Error != "" || g.on() || k.KillSwitchState().Error != "" {
		t.Fatalf("retry: %+v, %+v", state, k.KillSwitchState())
	}
	if err := k.reserveInstall(); err != nil {
		t.Fatal(err)
	}
	if arms, disarms := g.counts(); arms != 1 || disarms != 2 {
		t.Fatalf("expected a retry on the existing guard, got %d starts and %d stops", arms, disarms)
	}
}

func TestKillSwitchUnconfirmedLocalRelease(t *testing.T) {
	for _, mode := range []string{"stop", "lost", "both"} {
		t.Run(mode, func(t *testing.T) {
			g := &fakeGuard{rights: true}
			k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
			k.conn.lifecycle.Lock()
			err := k.armBlock()
			k.conn.lifecycle.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			local := g.local
			local.failDisarm.Store(true)
			initialFinds := g.finds.Load()
			if mode == "lost" {
				local.lose()
				deadline := time.After(3 * time.Second)
				for k.KillSwitchState().Error == "" {
					select {
					case <-k.blocks:
					case <-deadline:
						t.Fatal("local release failure was not observed")
					}
				}
				if block := k.KillSwitchState(); !block.On || block.Error != ReasonKillSwitchReleaseFailed {
					t.Fatalf("the independent guard should still protect the system: %+v", block)
				}
			}
			g.failDisarm.Store(mode == "both")
			for i := 0; i < 2; i++ {
				k.StopConnection()
				if state := waitState(t, k.states); state.Error != ReasonKillSwitchReleaseFailed {
					t.Fatalf("stop %d: %+v", i, state)
				}
				if block := k.KillSwitchState(); block.On || block.Error != ReasonKillSwitchReleaseFailed {
					t.Fatalf("pending local cleanup is not an active block: %+v", block)
				}
				if reason(k.reserveInstall()) != ReasonKillSwitchReleaseFailed {
					t.Fatal("update allowed with unconfirmed local release")
				}
				g.failDisarm.Store(false)
			}
			if g.on() {
				t.Fatal("local failure prevented the independent guard from stopping")
			}
			local.failDisarm.Store(false)
			k.StopConnection()
			if state := waitState(t, k.states); state.Error != "" || k.KillSwitchState().Error != "" {
				t.Fatalf("retry: %+v, %+v", state, k.KillSwitchState())
			}
			var expected int32
			if mode == "both" {
				expected = 1
			}
			if got := g.finds.Load() - initialFinds; got != expected {
				t.Fatalf("looked up the independent guard %d times, want %d", got, expected)
			}
			if g.local != local || local.disarms.Load() < 3 {
				t.Fatal("retry must check the same local block")
			}
			if err := k.reserveInstall(); err != nil {
				t.Fatal(err)
			}
		})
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
	if !k.KillSwitchState().Full || reason(k.reserveInstall()) != ReasonUpdateDisconnect {
		t.Fatal("a local block must prevent installation")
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
	k := openTunGuardTest(t, g)
	restoreHeldTun(t, k)
	waitBlock(t, k.Engine, true)
	if !refusing(k.Engine) {
		t.Fatal("the refusal did not start")
	}
	primary := g.current()
	local := g.local
	if primary == nil || local == nil {
		t.Fatalf("missing guard or local block: %+v", k.KillSwitchState())
	}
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
	k := openTunGuardTest(t, g)
	k.ks.mu.Lock()
	k.ks.rearmEvery = time.Second
	k.ks.mu.Unlock()
	restoreHeldTun(t, k)
	waitBlock(t, k.Engine, true)
	if !g.on() {
		t.Fatalf("missing guard: %+v", k.KillSwitchState())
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
	k := openTunGuardTest(t, g)
	k.ks.mu.Lock()
	k.ks.rearmEvery = 200 * time.Millisecond
	k.ks.mu.Unlock()
	restoreHeldTun(t, k)
	waitBlock(t, k.Engine, true)
	if !g.on() {
		t.Fatalf("missing guard: %+v", k.KillSwitchState())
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
