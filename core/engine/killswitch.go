package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"PorosCore/config"
	"PorosCore/internal/marker"
)

// After a lost connection, the preset keeps working with a refusal in
// place of the server. A system block can also cover gaps between TUNs
// where the platform supports it.

// markFile tells the next core of the same window that the kill switch held traffic: a core that failed or was
// replaced leaves it, and the next one brings the refusal back instead of giving the system proxy back.
const markFile = "kill-switch.json"

type killSwitch struct {
	// mu guards the fields below. Arming and disarming happen under the connection's lifecycle, one at a time;
	// only a block that went away is let go without it.
	mu    sync.Mutex
	link  GuardLink
	local LocalBlock
	// The guard may outlive its control channel. Only a fresh lookup can settle this.
	guardUnknown bool
	// Retain the identity for a retry without counting it as protection.
	pendingLocal LocalBlock
	// The recovery mark outlives a lost block. Only a proxy refusal or an
	// independent system block can confirm protection while reconnecting.
	marked, proxy, tun, activating bool
	// failure is why the kill switch does not hold what its mode asks for, with the details in English.
	failure, failureText string
	// A lost acknowledgment is neither proof of protection nor permission to install an update.
	linkReleaseErr, localReleaseErr error
	state                           KillSwitchState
	closed                          bool
	// rearmed is the last try to bring the block back, and rearm the next one, waiting for its turn.
	rearmed time.Time
	rearm   *time.Timer
	// rearmEvery stands in for rearmInterval in tests.
	rearmEvery time.Duration
	window     int
	// handover is a core that is being replaced: it leaves the system proxy and the mark to the next one.
	handover atomic.Bool
}

func (k *killSwitch) releaseErr() error {
	return errors.Join(k.linkReleaseErr, k.localReleaseErr)
}

func (s KillSwitchState) needsStop() bool {
	return s.On || s.Activating || s.GuardUnknown || s.Error == ReasonKillSwitchReleaseFailed
}

func (k *killSwitch) mayHaveSystemBlock() bool {
	return k.link != nil || k.local != nil || k.guardUnknown || k.activating || k.releaseErr() != nil
}

func (e *Engine) KillSwitchState() KillSwitchState {
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	return e.ks.state
}

// announceKillSwitch tells what the kill switch holds; the caller holds ks.mu, so that events leave in the order of
// the changes.
func (e *Engine) announceKillSwitch() {
	block := !e.ks.activating && (e.ks.link != nil || e.ks.local != nil)
	state := KillSwitchState{
		On:           block || !e.ks.activating && e.ks.proxy,
		Activating:   e.ks.activating,
		GuardUnknown: e.ks.guardUnknown,
		Tunnel:       block && e.ks.tun,
		Full:         block && !e.ks.tun,
		Compatible:   e.ks.link != nil && e.ks.link.Compatible(),
		Error:        e.ks.failure,
		ErrorText:    e.ks.failureText,
	}
	if state.GuardUnknown && state.Error == "" {
		state.Error = ReasonKillSwitchFailed
	}
	if err := e.ks.releaseErr(); err != nil {
		state.Error, state.ErrorText = ReasonKillSwitchReleaseFailed, err.Error()
	}
	if state == e.ks.state {
		return
	}
	e.ks.state = state
	e.notify(EventKillSwitchChanged, state)
}

// A lost guard must not turn a protected reconnect into a cold start.
func (e *Engine) needsRefusal() bool {
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	return e.ks.marked || e.ks.state.On
}

// The caller holds the lifecycle. A live tunnel by itself does not block leaks.
func (e *Engine) setGuarding(on bool, running *runningConnection) {
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	if on != e.ks.marked && e.ks.window != 0 {
		e.writeMark(on)
	}
	e.ks.marked = on
	e.ks.tun = running != nil && running.tun
	e.ks.proxy = on && running != nil && !running.tun
	e.announceKillSwitch()
}

// Keep the mark and any surviving block across the gap between two runtimes.
func (e *Engine) tunnelStopped() {
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	e.ks.tun = false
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
	if errors.Is(err, errGuardUnconfirmed) {
		e.ks.guardUnknown = true
	}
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

// Only another core of this same window may resume its block.
func (e *Engine) readMark() bool {
	path := filepath.Join(e.dataDir, markFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var mark struct {
		Window int `json:"window"`
	}
	if json.Unmarshal(data, &mark) == nil && mark.Window != 0 && mark.Window == e.ks.window {
		return true
	}
	_ = os.Remove(path)
	return false
}

// releaseKillSwitch lets everything go: the connection or refusal, the system proxy, the block, the failure. The
// caller holds the lifecycle.
func (e *Engine) releaseKillSwitch() error {
	err := e.stopRunning(restoreSystemProxy)
	e.clearFailure()
	err = errors.Join(err, e.disarmBlock())
	e.setGuarding(false, nil)
	return err
}

// StartKillSwitch brings back what the previous core of this window held, the block it left on or the refusal its
// mark tells of. A block found with the setting off goes off.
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
			e.ks.mu.Lock()
			if settings.KillSwitch == KillSwitchOff {
				e.ks.linkReleaseErr = err
			} else {
				e.ks.guardUnknown = true
				e.ks.failure, e.ks.failureText = ReasonKillSwitchFailed, err.Error()
			}
			e.announceKillSwitch()
			e.ks.mu.Unlock()
		}
	}
	if settings.KillSwitch == KillSwitchOff {
		if link != nil {
			e.ks.mu.Lock()
			e.ks.link = link
			e.ks.mu.Unlock()
			_ = e.disarmBlock()
		}
		return
	}
	if link != nil {
		e.ks.mu.Lock()
		e.holdLink(link)
		e.ks.mu.Unlock()
	}
	if link != nil || e.needsRefusal() {
		log.Print("kill switch: the previous core of this window held the traffic of the server")
		e.startRefusal(settings)
	} else {
		e.syncStandby(settings)
	}
}

// syncKillSwitch applies the new mode without reconnecting.
func (e *Engine) syncKillSwitch() {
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
		e.clearFailure()
		_ = e.disarmBlock()
		e.setGuarding(false, running)
	case running != nil:
		if running.tun {
			_ = e.armBlock()
		}
		e.setGuarding(running.protects(settings), running)
	}
}

// Only a previously protected connection needs a refusal after a failed
// start. A cancelled start leaves that decision to the newer request.
func (e *Engine) afterFailedStart(held, cancelled bool) {
	if cancelled {
		return
	}
	settings, err := e.Settings()
	if err == nil && held && settings.KillSwitch == KillSwitchConnected {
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
	defer e.publishProxyRecovery()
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
			e.setGuarding(false, nil)
			return
		}
		tun = true
	}
	if settings.Tun && nativeWindowsTun {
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
	in := config.Input{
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
	}
	if tun && !windowsTun {
		in.TunOptions.Routing = false
	}
	configs, err := config.Build(in)
	var singBox []byte
	if err == nil {
		singBox, err = configs.SingBoxJSON()
	}
	running := &runningConnection{tun: tun, refusing: true, port: port, systemPort: systemPort}
	if err == nil && tun && runtime.GOOS == "darwin" {
		var clearPending func()
		clearPending, err = e.permitServers(in)
		if err == nil {
			defer clearPending()
		}
	}
	if err == nil {
		err = running.startEngines(context.Background(), &connectionConfig{singBox: singBox}, true, nil)
	}
	if err != nil {
		e.refusalFailed(settings, fmt.Errorf("sing-box: %w", err))
		return
	}
	e.adoptRunning(running)
	log.Printf("kill switch: refusing the traffic of the server, TUN %t, System %t", tun, settings.SystemProxy)
	if tun {
		e.setGuarding(true, running)
	}
	if err := e.syncProxyOf(settings); err != nil {
		e.failKillSwitch(ReasonKillSwitchFailed, fmt.Errorf("system proxy: %w", err))
	}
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
	_ = e.stopRunning(keepSystemProxy)
	e.startRefusal(settings)
}

// refusalFailed leaves what still holds: the block of Windows with the TUN on. A system proxy would point at a
// port that is not Poros's, so it goes. The caller holds the lifecycle.
func (e *Engine) refusalFailed(settings Settings, err error) {
	if clearErr := e.clearSystemProxy(); clearErr != nil {
		log.Printf("kill switch: system proxy: %v", clearErr)
	}
	e.failKillSwitch(ReasonKillSwitchFailed, fmt.Errorf("the refusal did not start: %w", err))
	e.ks.mu.Lock()
	block := e.ks.link != nil || e.ks.local != nil
	e.ks.mu.Unlock()
	e.setGuarding(block && settings.Tun, nil)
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
