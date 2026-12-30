package engine

import (
	"errors"
	"log"
)

type systemProxy interface {
	Supported() bool
	Active() bool
	Apply(host string, port uint16) error
	Clear() error
}

func (e *Engine) applySystemProxy() error {
	if e.foreignUser {
		return errors.New("the core runs as another account than Poros: its system proxy would be that account's")
	}
	port := e.mixedPort
	if running := e.conn.running; running != nil {
		port = running.systemProxyPort()
	}
	return e.sysProxy.Apply("127.0.0.1", port)
}

func (e *Engine) clearSystemProxy() error {
	err := e.sysProxy.Clear()
	e.conn.proxyReleaseFailed.Store(err != nil)
	return err
}

// A refusal can be restored or replaced while the connection stays idle.
func (e *Engine) publishProxyRecovery() {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	state := e.conn.state
	if state.State == ConnectionIdle && state.ProxyReleaseFailed != e.conn.proxyReleaseFailed.Load() {
		if state.Error == ReasonSystemProxyReleaseFailed {
			state.Error, state.ErrorText = "", ""
		}
		e.setState(state)
	}
}

// syncProxyOf points the system proxy at Poros when the settings ask for it and gives it back otherwise. Apply may
// set some connections before failing on others, and Clear still sees them. The caller holds the lifecycle.
func (e *Engine) syncProxyOf(settings Settings) error {
	var err error
	if settings.SystemProxy {
		err = e.applySystemProxy()
		if err == nil {
			e.conn.proxyReleaseFailed.Store(false)
		}
	} else {
		err = e.clearSystemProxy()
	}
	running := e.conn.running
	running.systemProxy = settings.SystemProxy && err == nil
	if !running.tun {
		// Keep any previous block through the handshake and the OS proxy change.
		// On a cold start, nothing protects System until that change is confirmed.
		e.setGuarding(running.protects(settings), running)
		if !settings.Tun && (!settings.SystemProxy || err == nil || settings.KillSwitch == KillSwitchOff) {
			_ = e.disarmBlock()
		}
	}
	return err
}

func (r *runningConnection) protects(settings Settings) bool {
	return settings.KillSwitch == KillSwitchConnected && (r.tun || !settings.SystemProxy || r.systemProxy)
}

// syncSystemProxy sets or clears the system proxy of a running connection or refusal after the setting changed.
func (e *Engine) syncSystemProxy() {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	running := e.conn.running
	settings, err := e.Settings()
	if running == nil || err != nil {
		return
	}
	// A TUN switch replaces the runtime. Keep its predecessor's proxy until
	// preflight succeeds, and never enable System on a still-running tunnel.
	if running.tun != settings.Tun && !running.refusing || running.tun && settings.SystemProxy {
		return
	}
	if !e.conn.proxyReleaseFailed.Load() && settings.SystemProxy == running.systemProxy && settings.SystemProxy == e.sysProxy.Active() {
		return
	}
	err = e.syncProxyOf(settings)
	if running.refusing {
		e.publishProxyRecovery()
		if err != nil {
			log.Printf("kill switch: system proxy: %v", err)
		}
		return
	}
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	state := e.conn.state
	old := e.conn.replacing
	if old != nil {
		state = old.state
	}
	if state.State != ConnectionRunning {
		return
	}
	state.SystemProxy = running.systemProxy
	if state.Error == ReasonSystemProxyFailed || state.Error == ReasonSystemProxyReleaseFailed {
		state.Error, state.ErrorText = "", ""
	}
	if err != nil && state.Error == "" {
		state.Error, state.ErrorText = proxyFailure(settings.SystemProxy), err.Error()
	}
	if old != nil {
		old.state = state
		return
	}
	e.setState(state)
}

func proxyFailure(applying bool) string {
	if applying {
		return ReasonSystemProxyFailed
	}
	return ReasonSystemProxyReleaseFailed
}
