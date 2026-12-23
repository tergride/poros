package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"PorosCore/config"
	"PorosCore/internal/boxmain"
	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/marker"
)

// The kill switch keeps the traffic of the server from going out directly: after a lost connection, and in the
// always mode while there is none, a refusal runs instead, the connection of the preset with a refusal in place of
// the server, so that the TUN, the system proxy and the local proxy stay up and the rest of the preset still
// works. Without the TUN it needs no rights. With the TUN a block of Windows covers the moments without Poros's
// TUN: a reconnect, a core that failed, a core that came back without rights.

// Guard keeps the system block in a process of its own that lives as long as the Poros window: the block
// outlasts a core that fails or is replaced, and the next core of the window joins it.
type Guard interface {
	// Find joins the block that is on for this window; it is nil without one.
	Find() (GuardLink, error)
	// Arm turns the block on, or joins the one that is on; without administrator rights it fails with
	// errGuardRights, and with the block of another Poros on the computer with errGuardTaken.
	Arm() (GuardLink, error)
	// ArmLocal mirrors the guard's rules in this core, or returns nil without rights.
	ArmLocal() (LocalBlock, error)
}

// LocalBlock covers a guard restart. Only the guard can protect a core restart or an update.
type LocalBlock interface {
	Lost() <-chan struct{}
	Disarm()
}

// GuardLink is the core's line to a block that is on.
type GuardLink interface {
	// Lost is closed when the block goes away; Reason then says why, "" when it was turned off.
	Lost() <-chan struct{}
	Reason() string
	// Compatible tells whether the block lets out the packets WinDivert sends on; Changed has a value after that
	// changed.
	Compatible() bool
	Changed() <-chan struct{}
	// Disarm turns the block off.
	Disarm() error
	// Close lets go of the block and leaves it on.
	Close() error
	// KeepFor keeps the block on across an update: while the updater with that PID runs, and then for the window
	// it starts.
	KeepFor(updater int) error
}

var errGuardRights = errors.New("the kill switch needs administrator rights")

// errGuardTaken is a block of Windows that another Poros on the computer holds: two blocks would shut out each other's
// Poros.
var errGuardTaken = errors.New("another Poros on this computer, as of another Windows user, holds a block of Windows")

// rearmInterval spaces the attempts to bring back a block that went away, so that one that keeps failing, as while
// the firewall service restarts, is not tried in a loop.
const rearmInterval = 30 * time.Second

// markFile tells the next core of the same window that the kill switch held traffic: a core that failed or was
// replaced leaves it, and the next one brings the refusal back instead of giving the system proxy back.
const markFile = "kill-switch.json"

type killSwitch struct {
	// mu guards the fields below. Arming and disarming happen under the connection's lifecycle, one at a time;
	// only a block that went away is let go without it.
	mu    sync.Mutex
	link  GuardLink
	local LocalBlock
	// guarding is a connection or a refusal that runs under the kill switch; tun, that it has Poros's TUN up.
	guarding, tun, activating bool
	// failure is why the kill switch does not hold what its mode asks for, with the details in English.
	failure, failureText string
	state                KillSwitchState
	closed               bool
	// rearmed is the last try to bring the block back, and rearm the next one, waiting for its turn.
	rearmed time.Time
	rearm   *time.Timer
	// rearmEvery stands in for rearmInterval in tests.
	rearmEvery time.Duration
	// window is the PID of the Poros window, 0 without one, and previous that of the window before an update;
	// resume is the mark of either found at the open.
	window, previous int
	resume           bool
	// handover is a core that is being replaced: it leaves the system proxy and the mark to the next one.
	handover atomic.Bool
}

func (e *Engine) KillSwitchState() KillSwitchState {
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	return e.ks.state
}

// announceKillSwitch tells what the kill switch holds; the caller holds ks.mu, so that events leave in the order of
// the changes.
func (e *Engine) announceKillSwitch() {
	block := e.ks.link != nil || e.ks.local != nil
	state := KillSwitchState{
		On:         !e.ks.activating && (e.ks.guarding || block),
		Activating: e.ks.activating,
		Full:       block && !e.ks.tun,
		Compatible: e.ks.link != nil && e.ks.link.Compatible(),
		Error:      e.ks.failure,
		ErrorText:  e.ks.failureText,
	}
	if state == e.ks.state {
		return
	}
	e.ks.state = state
	e.notify(EventKillSwitchChanged, state)
}

// setGuarding records what runs under the kill switch and keeps the mark for the next core of the window. The
// caller holds the lifecycle.
func (e *Engine) setGuarding(on, tun bool) {
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	if on != e.ks.guarding && e.ks.window != 0 {
		e.writeMark(on)
	}
	e.ks.guarding, e.ks.tun = on, tun
	e.announceKillSwitch()
}

// clearFailure forgets why the kill switch failed before, as a new attempt begins.
func (e *Engine) clearFailure() {
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	e.ks.failure, e.ks.failureText = "", ""
	e.announceKillSwitch()
}

// failKillSwitch tells why the kill switch does not hold what its mode asks for.
func (e *Engine) failKillSwitch(reason string, err error) {
	log.Printf("kill switch: %v", err)
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	e.ks.failure, e.ks.failureText = reason, err.Error()
	e.announceKillSwitch()
}

func (e *Engine) writeMark(on bool) {
	path := filepath.Join(e.dataDir, markFile)
	if !on {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("kill switch: %v", err)
		}
		return
	}
	data, _ := json.Marshal(map[string]int{"window": e.ks.window})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		log.Printf("kill switch: %v", err)
	}
}

// readMark tells whether the mark names this window, or the one that installed the update this window started
// after; one of another window, a Poros that is gone, is removed.
func (e *Engine) readMark() bool {
	path := filepath.Join(e.dataDir, markFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var mark struct {
		Window int `json:"window"`
	}
	if json.Unmarshal(data, &mark) == nil && mark.Window != 0 && (mark.Window == e.ks.window || mark.Window == e.ks.previous) {
		return true
	}
	_ = os.Remove(path)
	return false
}

// syncStandby runs under the connection lifecycle. An idle guard has no link and must never
// count as protection, including when a core or an update takes over.
func (e *Engine) syncStandby(settings Settings) {
	g, ok := e.guard.(interface{ setStandby(bool) })
	if !ok {
		return
	}
	e.ks.mu.Lock()
	free := !e.ks.closed && e.ks.link == nil && e.ks.local == nil
	e.ks.mu.Unlock()
	g.setStandby(free && settings.Tun && settings.KillSwitch == KillSwitchConnected &&
		(e.conn.running == nil || !e.conn.running.tun))
}

// armBlock turns the block of Windows on, or keeps it on; its error is that of a failed start. The caller holds
// the lifecycle.
func (e *Engine) armBlock() error {
	e.ks.mu.Lock()
	on, closed := e.ks.link != nil, e.ks.closed
	e.ks.mu.Unlock()
	if on {
		return e.armLocalBlock()
	}
	var link GuardLink
	err := errors.New("system kill switch unavailable")
	switch {
	case closed:
		err = errors.New("the core is closing")
	case e.guard != nil:
		if _, ok := e.guard.(pfPermission); ok {
			e.ks.mu.Lock()
			e.ks.activating = true
			e.announceKillSwitch()
			e.ks.mu.Unlock()
		}
		link, err = e.guard.Arm()
		e.ks.mu.Lock()
		e.ks.activating = false
		e.ks.mu.Unlock()
	}
	if err != nil {
		reason := ReasonKillSwitchFailed
		switch {
		case errors.Is(err, errGuardRights):
			reason = ReasonKillSwitchNeedsElevation
		case errors.Is(err, errGuardTaken):
			reason = ReasonKillSwitchTaken
		}
		e.failKillSwitch(reason, err)
		return failure(reason, "%v", err)
	}
	e.ks.mu.Lock()
	e.holdLink(link)
	e.ks.mu.Unlock()
	return e.armLocalBlock()
}

// The guard must own the block first, so another Poros cannot acquire it while
// this core is starting. Keep the same local session across guard restarts.
func (e *Engine) armLocalBlock() error {
	e.ks.mu.Lock()
	on := e.ks.local != nil
	e.ks.mu.Unlock()
	if on {
		return nil
	}
	local, err := e.guard.ArmLocal()
	if err != nil {
		e.failKillSwitch(ReasonKillSwitchFailed, fmt.Errorf("local block: %w", err))
		e.ks.mu.Lock()
		e.scheduleRearm()
		e.ks.mu.Unlock()
		return failure(ReasonKillSwitchFailed, "local block: %v", err)
	}
	if local == nil {
		return nil
	}
	e.ks.mu.Lock()
	e.ks.local = local
	if e.ks.link != nil {
		e.ks.failure, e.ks.failureText = "", ""
	}
	e.announceKillSwitch()
	e.ks.mu.Unlock()
	go e.watchLocalBlock(local)
	return nil
}

func (e *Engine) watchLocalBlock(local LocalBlock) {
	<-local.Lost()
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	if e.ks.local != local {
		return
	}
	e.ks.local = nil
	e.ks.failure, e.ks.failureText = ReasonKillSwitchFailed, "the local block of Windows went away"
	e.announceKillSwitch()
	e.scheduleRearm()
}

// holdLink makes link the block of this core and follows it; the caller holds ks.mu.
func (e *Engine) holdLink(link GuardLink) {
	log.Print("kill switch: the system block is on")
	e.ks.link = link
	e.ks.failure, e.ks.failureText = "", ""
	e.announceKillSwitch()
	go e.watchLink(link)
}

// watchLink follows a block until it goes away and tells the changes of its mode. One that was turned off or let go
// is no longer the core's link; one that failed comes back.
func (e *Engine) watchLink(link GuardLink) {
	for lost := false; !lost; {
		select {
		case <-link.Lost():
			lost = true
		case <-link.Changed():
			e.ks.mu.Lock()
			if e.ks.link == link {
				e.announceKillSwitch()
			}
			e.ks.mu.Unlock()
		}
	}
	e.ks.mu.Lock()
	if e.ks.link != link {
		e.ks.mu.Unlock()
		return
	}
	e.ks.link = nil
	reason := link.Reason()
	if reason == "" {
		reason = "the kill switch process stopped"
	}
	e.ks.failure, e.ks.failureText = ReasonKillSwitchFailed, reason
	if e.helperGuard() {
		// Owner rules are gone. Never retry a privileged prompt in a loop.
		e.ks.guarding = false
	} else {
		e.scheduleRearm()
	}
	e.announceKillSwitch()
	e.ks.mu.Unlock()
	log.Printf("kill switch: the block went away: %s", reason)
}

// scheduleRearm tries to bring the block back at once, or once rearmInterval has passed since the last try, and
// again the same way while the tries fail and the connection still wants the block. The caller holds ks.mu.
func (e *Engine) scheduleRearm() {
	if e.ks.closed || e.ks.rearm != nil {
		return
	}
	var wait time.Duration
	if !e.ks.rearmed.IsZero() {
		wait = max(0, cmp.Or(e.ks.rearmEvery, rearmInterval)-e.now().Sub(e.ks.rearmed))
	}
	e.ks.rearm = time.AfterFunc(wait, func() {
		e.ks.mu.Lock()
		e.ks.rearm = nil
		e.ks.rearmed = e.now()
		closed := e.ks.closed
		e.ks.mu.Unlock()
		if !closed && e.rearmBlock() {
			e.ks.mu.Lock()
			e.scheduleRearm()
			e.ks.mu.Unlock()
		}
	})
}

// rearmBlock turns the block back on for a connection that runs with TUN under the kill switch. It tells whether
// the block is still wanted and did not come back.
func (e *Engine) rearmBlock() bool {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	settings, err := e.Settings()
	running := e.conn.running
	if err != nil || settings.KillSwitch == KillSwitchOff || running == nil {
		return false
	}
	// A pending TUN setting takes effect on reconnect. A refusal without rights
	// still needs the block while it waits for its TUN.
	if !running.tun && !(running.refusing && settings.Tun) {
		return false
	}
	return e.armBlock() != nil
}

// disarmBlock turns the block of Windows off. The caller holds the lifecycle.
func (e *Engine) disarmBlock() {
	e.ks.mu.Lock()
	link := e.ks.link
	e.ks.link = nil
	local := e.ks.local
	e.ks.local = nil
	e.ks.mu.Unlock()
	if link == nil && local == nil {
		return
	}
	log.Print("kill switch: turning the system block off")
	if local != nil {
		local.Disarm()
	}
	var err error
	if link != nil {
		err = link.Disarm()
	}
	if err != nil {
		log.Printf("kill switch: %v", err)
	}
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	if err != nil {
		e.ks.failure, e.ks.failureText = ReasonKillSwitchFailed, err.Error()
	}
	e.announceKillSwitch()
}

// releaseKillSwitch lets everything go: the connection or refusal, the system proxy, the block, the failure. The
// caller holds the lifecycle.
func (e *Engine) releaseKillSwitch() error {
	err := e.stopRunning(false)
	e.disarmBlock()
	e.clearFailure()
	e.setGuarding(false, false)
	return err
}

// StartKillSwitch brings back what the previous core of this window held, the block it left on or the refusal its
// mark tells of, and starts the refusal in the always mode. A block found with the setting off goes off.
func (e *Engine) StartKillSwitch() {
	e.conn.lifecycle.Lock()
	if e.helperGuard() {
		// An authorization prompt can outlast the shell's hello deadline.
		// Keep connection attempts serialized while the shell starts.
		go e.restoreProtection()
		return
	}
	e.restoreProtection()
}

func (e *Engine) restoreProtection() {
	defer e.conn.lifecycle.Unlock()
	settings, err := e.Settings()
	if err != nil {
		return
	}
	var link GuardLink
	if e.guard != nil {
		if link, err = e.guard.Find(); err != nil {
			log.Printf("kill switch: %v", err)
		}
	}
	if settings.KillSwitch == KillSwitchOff {
		if link != nil {
			if err = link.Disarm(); err != nil {
				log.Printf("kill switch: %v", err)
			}
		}
		return
	}
	if link != nil {
		e.ks.mu.Lock()
		e.holdLink(link)
		e.ks.mu.Unlock()
	}
	if settings.KillSwitch == KillSwitchAlways || e.ks.resume || link != nil {
		if e.ks.resume || link != nil {
			log.Print("kill switch: the previous core of this window held the traffic of the server")
		}
		e.startRefusal(settings)
	} else {
		e.syncStandby(settings)
	}
}

// syncKillSwitch applies a new mode at once, without a reconnect: connected guards a running connection, always
// the whole run of Poros.
func (e *Engine) syncKillSwitch(previous string) {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	settings, err := e.Settings()
	if err != nil {
		return
	}
	defer e.syncStandby(settings)
	running := e.conn.running
	switch {
	case settings.KillSwitch == KillSwitchOff:
		if running != nil && running.refusing {
			_ = e.releaseKillSwitch()
			return
		}
		e.disarmBlock()
		e.clearFailure()
		e.setGuarding(false, false)
	case running == nil && settings.KillSwitch == KillSwitchAlways:
		e.startRefusal(settings)
	case running == nil:
	case running.refusing && previous == KillSwitchAlways && settings.KillSwitch == KillSwitchConnected:
		// Without a lost connection there is nothing for the connected mode to hold.
		_ = e.releaseKillSwitch()
	default:
		if running.tun {
			_ = e.armBlock()
		}
		e.setGuarding(true, running.tun)
	}
}

// afterFailedStart decides what a failed start leaves. A kill switch that held traffic before, or holds it always,
// brings the refusal up; otherwise no connection ran for it to guard, and everything goes. A cancelled start is
// left to the request that cancelled it. The caller holds the lifecycle.
func (e *Engine) afterFailedStart(held, cancelled bool) {
	if cancelled {
		return
	}
	settings, err := e.Settings()
	if err == nil && (settings.KillSwitch == KillSwitchAlways || held && settings.KillSwitch == KillSwitchConnected) {
		e.startRefusal(settings)
		return
	}
	_ = e.releaseKillSwitch()
	e.syncStandby(settings)
}

// startRefusal brings up the refusal of the kill switch on the TUN, the system proxy and the local proxy the
// settings ask for. The TUN needs rights: without them the block of Windows, if there is one, holds alone. The
// caller holds the lifecycle and nothing runs.
func (e *Engine) startRefusal(settings Settings) {
	e.ks.mu.Lock()
	closed := e.ks.closed
	e.ks.mu.Unlock()
	if closed {
		return
	}
	e.clearFailure()
	// The rules of the endpoints that are on go to the server here, and are refused with the rest of its traffic.
	preset, _, found, err := e.connectionPreset(settings.Preset)
	if err != nil || !found {
		preset = config.Preset{Name: "Refusal", DefaultOutbound: config.OutboundProxy}
	}
	tun := false
	if settings.Tun && e.helperGuard() {
		if err := e.armBlock(); err != nil {
			e.setGuarding(false, false)
			return
		}
	}
	if settings.Tun && windowsTun {
		// The block holds while the TUN comes up, and alone if it cannot. The TUN of another Poros on the computer
		// leaves the refusal without one.
		_ = e.armBlock()
		tun = elevated() && !marker.Taken(marker.Tun) && prepareTun(context.Background())
	}
	listen := "127.0.0.1"
	if settings.AllowLAN {
		listen = "0.0.0.0"
	}
	port := e.proxyPort(settings)
	if !portFree(net.JoinHostPort(listen, strconv.Itoa(int(port)))) {
		e.refusalFailed(settings, portBusy(port))
		return
	}
	systemPort, err := e.systemPortOf(settings)
	if err != nil {
		e.refusalFailed(settings, err)
		return
	}
	configs, err := config.Build(config.Input{
		Refuse:      true,
		Preset:      withDefaultDNS(preset, settings),
		DNS:         dnsOf(settings),
		Tun:         tun,
		TunOptions:  tunOf(settings),
		AllowLAN:    settings.AllowLAN,
		Auth:        proxyAuthOf(settings),
		SystemPort:  systemPort,
		DisableIPv6: !settings.IPv6,
		MixedPort:   port,
		LogLevel:    singBoxLogLevel(settings.DebugLog),
	})
	var singBox []byte
	if err == nil {
		singBox, err = configs.SingBoxJSON()
	}
	running := &runningConnection{tun: tun, refusing: true, port: port, systemPort: systemPort}
	if err == nil {
		running.marks, err = holdMarks(port, tun)
	}
	if err == nil {
		if running.box, running.cancel, err = boxmain.Create(singBox, nil); err != nil {
			running.marks.release()
		}
	}
	if err != nil {
		e.refusalFailed(settings, fmt.Errorf("sing-box: %w", err))
		return
	}
	running.stopTraffic = func() {}
	e.conn.running = running
	if tun {
		e.noteTun()
	}
	log.Printf("kill switch: refusing the traffic of the server, TUN %t, System %t", tun, settings.SystemProxy)
	e.setGuarding(true, tun)
	if !settings.Tun {
		e.disarmBlock()
	}
	e.syncProxyOf(settings)
}

// restartRefusal brings a running refusal up again with the settings: no one is asked to apply them, as for a
// connection.
func (e *Engine) restartRefusal() {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	settings, err := e.Settings()
	if err != nil {
		return
	}
	if e.conn.running == nil || !e.conn.running.refusing {
		e.syncStandby(settings)
		return
	}
	_ = e.stopRunning(true)
	e.startRefusal(settings)
}

// refusalFailed leaves what still holds: the block of Windows with the TUN on. A system proxy would point at a
// port that is not Poros's, so it goes. The caller holds the lifecycle.
func (e *Engine) refusalFailed(settings Settings, err error) {
	if clearErr := e.sysProxy.Clear(); clearErr != nil {
		log.Printf("kill switch: system proxy: %v", clearErr)
	}
	e.failKillSwitch(ReasonKillSwitchFailed, fmt.Errorf("the refusal did not start: %w", err))
	e.ks.mu.Lock()
	block := e.ks.link != nil || e.ks.local != nil
	e.ks.mu.Unlock()
	e.setGuarding(block && settings.Tun, false)
}

// closeKillSwitch lets go of the block as the core exits: it stays on until the window goes, or the next core
// of the window turns it off. The mark stays only for a core that takes over.
func (e *Engine) closeKillSwitch() {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	e.syncStandby(Settings{})
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	e.ks.closed = true
	if e.ks.rearm != nil {
		e.ks.rearm.Stop()
		e.ks.rearm = nil
	}
	if e.ks.link != nil {
		e.ks.link.Close()
		e.ks.link = nil
	}
	if e.ks.local != nil {
		e.ks.local.Disarm()
		e.ks.local = nil
	}
	if !e.ks.handover.Load() && e.ks.window != 0 {
		e.writeMark(false)
	}
}

// HandOver tells the core that another core of the window replaces it: it leaves the system proxy and the mark of
// the kill switch as they are, so that nothing goes out directly in between.
func (e *Engine) HandOver() {
	log.Print("handing over to the next core")
	e.ks.handover.Store(true)
}

// HandOverUpdate leaves what the kill switch holds to the Poros the updater starts: the system proxy and the mark,
// as for the next core of the window, and the block of Windows, which stays on while the updater runs and then for
// the next window. With nothing held Poros goes as it does on exit.
func (e *Engine) HandOverUpdate(updater int) error {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	if updater == 0 {
		e.ks.handover.Store(false)
		return nil
	}
	e.ks.mu.Lock()
	guarding, tun, link, local := e.ks.guarding, e.ks.tun, e.ks.link, e.ks.local
	e.ks.mu.Unlock()
	if !guarding && link == nil && local == nil {
		return nil
	}
	if link != nil {
		if err := link.KeepFor(updater); err != nil {
			return jsonrpc.Failed(ReasonUpdateProtection, "cannot keep the block during the update: %v", err)
		}
	} else if tun || local != nil {
		return jsonrpc.Failed(ReasonUpdateProtection, "the block of Windows is missing")
	}
	e.HandOver()
	return nil
}
