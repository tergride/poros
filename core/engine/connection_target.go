package engine

import (
	"context"
	"errors"

	"PorosCore/internal/jsonrpc"
)

// The old session remains live until a replacement owns the lifecycle and can recheck its selection.
type queuedReplacement struct {
	state       ConnectionState
	applied     *appliedConnection
	routeEdited bool
}

func (c *connection) liveProxy() bool {
	if c.replacing != nil {
		return !c.replacing.state.Tun
	}
	return c.state.State == ConnectionRunning && !c.state.Tun
}

func (t ConnectionTarget) matches(s Settings) bool {
	return t.Server == s.Server && t.Preset == s.Preset && t.Tun == s.Tun && t.SystemProxy == s.SystemProxy
}

// A selection is saved separately so it survives a declined prompt. The previous start can reach
// idle while that save cancels a login. Only its request ID, not its transient state, can authorize
// the continuation. A Stop advances the ID even if the core is already idle.
func (e *Engine) requestConnection(req ConnectionStart) (ConnectionState, error) {
	target := req.Target
	e.conn.mu.Lock()
	before := e.conn.state
	proxy := e.conn.liveProxy()
	if target != nil && (target.RequestID != e.conn.serial || e.conn.cancelStart == nil) {
		e.conn.mu.Unlock()
		return before, nil
	}
	if err := e.conn.reservationError(); err != nil {
		e.conn.mu.Unlock()
		return ConnectionState{}, err
	}
	requestID := e.conn.serial
	e.conn.mu.Unlock()

	// A proxy that is still starting can reach Running while a targeted switch is checked.
	checkSwitch := (proxy || before.State == ConnectionStarting) && (target == nil || target.Tun)
	var checked Settings
	var refused error
	if checkSwitch {
		// Check the OS without holding either lock. A Stop can still cancel the switch.
		var err error
		checked, err = e.Settings()
		if err != nil {
			return ConnectionState{}, err
		}
		if checked.Tun {
			refused = e.checkPlatform(context.Background(), checked)
		}
	}

	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	settings, err := e.Settings()
	if err != nil {
		return ConnectionState{}, err
	}
	approval := req.WithoutSpoof
	if approval != nil && (approval.RequestID != requestID || !approval.matches(settings)) {
		return e.ConnectionState(), nil
	}
	if checkSwitch {
		if startIntentChanged(checked, settings) || tunChanged(checked, settings) {
			return e.ConnectionState(), nil
		}
		if settings.Tun && refused == nil && (target == nil || target.matches(settings)) {
			refused = e.checkTunnelSwitch(settings, approval != nil)
		}
	}
	consentNeeded := approval == nil && !(checkSwitch && settings.Tun) && e.routeNeedsTLSConsent(settings)
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if requestID != e.conn.serial || target != nil && !e.conn.accepts(*target, settings) {
		return e.conn.state, nil
	}
	if refused != nil && e.conn.liveProxy() {
		return e.conn.state, startRefusal(refused)
	}
	if consentNeeded {
		return e.conn.state, startRefusal(spoofUnavailable())
	}
	return e.startConnectionLocked(settings, approval != nil)
}

func startRefusal(err error) error {
	var failed connError
	if errors.As(err, &failed) {
		return jsonrpc.Failed(failed.reason, "%s", failed.text)
	}
	return jsonrpc.Failed(ReasonStartFailed, "could not check the selected connection")
}

// The caller holds conn.mu.
func (c *connection) accepts(target ConnectionTarget, settings Settings) bool {
	state := c.state
	if target.RequestID != c.serial || c.cancelStart == nil || !target.matches(settings) {
		return false
	}
	switch state.State {
	case ConnectionRunning:
		if state.ServerID == target.Server && state.Preset == target.Preset && state.Tun == target.Tun {
			return false
		}
	case ConnectionStarting:
		if a := c.applied; a != nil && !a.intentChanged && target.matches(a.settings) {
			return false
		}
	}
	return true
}
