package engine

import (
	"time"

	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/network"
)

const stopWait = 20 * time.Second

type handoverRequest struct {
	Protection string `json:"protection,omitempty"`
	Stop       bool   `json:"stop,omitempty"`
	Tunnel     string `json:"tunnel,omitempty"`
}

// Only the native supervisor can reserve the interval between a confirmed
// stop and the replacement core. A normal handover keeps existing protection.
func (e *Engine) prepareHandover(req handoverRequest) (any, error) {
	if req.Tunnel != "" {
		if !serviceTun || network.WorkerRole() != "installed" || req.Protection != "" || req.Stop {
			return nil, jsonrpc.Failed(ReasonInvalidValue, "unexpected tunnel handover")
		}
		return nil, e.handoverTunnel(req.Tunnel)
	}
	if req.Protection == "" && !req.Stop {
		if serviceTun && network.WorkerRole() == "installed" {
			if err := e.returnToPortable(); err != nil {
				return nil, err
			}
		}
		e.HandOver()
		return nil, nil
	}
	if e.db.lock == nil {
		return nil, jsonrpc.Failed(ReasonInvalidValue, "the profile uses system protection")
	}
	switch req.Protection {
	case "cancel":
		e.finishDataChange(ReasonProfileBusy)
		return nil, nil
	case "prepare":
		if err := e.reserveDataChange(ReasonProfileBusy, req.Stop); err != nil {
			return nil, err
		}
		if err := e.stopForDataChange(req.Stop); err != nil {
			e.finishDataChange(ReasonProfileBusy)
			return nil, err
		}
		e.conn.lifecycle.Lock()
		block := e.KillSwitchState()
		busy := block.needsStop() || e.conn.running != nil || e.sysProxy.Active()
		e.conn.lifecycle.Unlock()
		if busy {
			e.finishDataChange(ReasonProfileBusy)
			return nil, jsonrpc.Failed(ReasonProfileBusy, "the connection is still in use")
		}
		return nil, nil
	default:
		return nil, jsonrpc.Failed(ReasonInvalidValue, "unknown profile operation")
	}
}

// The installed replacement checks service availability before opening the
// profile. Give up the adapter first, keeping the window's WFP block in place.
func (e *Engine) handoverTunnel(phase string) error {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	switch phase {
	case "cancel":
		e.conn.mu.Lock()
		if e.conn.dataChange == ReasonTunBusy {
			// A commit reply can time out after the old worker has accepted it.
			e.ks.handover.Store(false)
			e.conn.dataChange = ""
		}
		e.conn.mu.Unlock()
		return nil
	case "commit":
		e.conn.mu.Lock()
		pending := e.conn.dataChange == ReasonTunBusy && e.conn.state.State == ConnectionIdle && e.conn.stopDone == nil
		e.conn.mu.Unlock()
		if !pending || e.conn.running != nil {
			return jsonrpc.Failed(ReasonTunBusy, "the tunnel handover changed")
		}
		if err := e.checkTunnelHandover(); err != nil {
			return err
		}
		e.HandOver()
		return nil
	case "prepare":
	default:
		return jsonrpc.Failed(ReasonInvalidValue, "unknown tunnel handover")
	}
	if err := e.reserveDataChange(ReasonTunBusy, true); err != nil {
		return err
	}
	previous := e.ConnectionState()
	if previous.State != ConnectionRunning && previous.State != ConnectionIdle || e.conn.running != nil && !e.conn.running.tun {
		e.finishDataChange(ReasonTunBusy)
		return jsonrpc.Failed(ReasonTunBusy, "the connection is changing")
	}
	if err := e.checkShutdown(previous); err != nil {
		e.finishDataChange(ReasonTunBusy)
		return err
	}
	err := e.stopRunning(keepSystemProxy)
	state := ConnectionState{State: ConnectionIdle}
	if err != nil {
		state.Error, state.ErrorText = e.stopFailure(err), err.Error()
		err = jsonrpc.Failed(state.Error, "could not confirm tunnel shutdown")
	} else {
		err = e.checkTunnelHandover()
	}
	e.conn.mu.Lock()
	if e.conn.serial == previous.RequestID {
		e.setState(state)
	} else {
		err = jsonrpc.Failed(ReasonTunBusy, "the tunnel handover was superseded")
	}
	e.conn.mu.Unlock()
	if err != nil {
		e.finishDataChange(ReasonTunBusy)
	}
	return err
}

func (e *Engine) checkTunnelHandover() error {
	settings, err := e.Settings()
	if err != nil {
		return err
	}
	if !settings.Tun || e.sysProxy.Active() {
		return jsonrpc.Failed(ReasonTunBusy, "the tunnel mode changed")
	}
	block := e.KillSwitchState()
	if block.Error != "" || block.GuardUnknown || block.Activating ||
		(settings.KillSwitch != KillSwitchOff || block.On) && !block.Full {
		return jsonrpc.Failed(ReasonKillSwitchFailed, "the tunnel block is unconfirmed")
	}
	return nil
}

// A portable replacement cannot issue privileged requests. Confirm the
// release in the installed worker, keeping System pointed at the same port
// while the verified replacement takes over the profile.
func (e *Engine) returnToPortable() error {
	if err := e.reserveDataChange(ReasonProfileBusy, true); err != nil {
		return err
	}
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	e.ks.mu.Lock()
	held := e.ks.mayHaveSystemBlock()
	e.ks.mu.Unlock()
	if !held {
		return nil
	}
	settings, err := e.Settings()
	if err != nil || settings.Tun {
		e.finishDataChange(ReasonProfileBusy)
		if err != nil {
			return err
		}
		return jsonrpc.Failed(ReasonTunBusy, "disconnect the protected tunnel first")
	}
	if err = e.stopRunning(keepSystemProxy); err == nil {
		err = e.disarmBlock()
	}
	if err == nil {
		return nil
	}
	_ = e.clearSystemProxy()
	reason := e.stopFailure(err)
	e.conn.mu.Lock()
	e.setState(ConnectionState{State: ConnectionIdle, Error: reason, ErrorText: err.Error()})
	e.conn.mu.Unlock()
	e.finishDataChange(ReasonProfileBusy)
	return jsonrpc.Failed(reason, "could not confirm the protected tunnel stopped")
}

// Reserve before checking idle. Waiting for Stop must not hold writeMu or lifecycle.
func (e *Engine) reserveDataChange(reason string, stop bool) error {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if err := e.conn.reservationError(); err != nil {
		return err
	}
	if !stop && e.conn.state.State != ConnectionIdle {
		return jsonrpc.Failed(ReasonProfileBusy, "stopping the current connection requires confirmation")
	}
	e.conn.dataChange = reason
	if e.conn.state.State == ConnectionIdle && e.conn.cancelStart != nil {
		// A canceled login may still have a continuation in the window.
		e.nextRequest()
		e.setState(e.conn.state)
	}
	return nil
}

func (e *Engine) finishDataChange(reason string) {
	e.conn.mu.Lock()
	if e.conn.dataChange == reason {
		e.conn.dataChange = ""
	}
	e.conn.mu.Unlock()
}

// A failed connection may still have a refusal in place. Only an explicit
// Stop may release that protection when changing the profile password.
func (e *Engine) stopForDataChange(releaseHeld bool) error {
	if releaseHeld || e.ConnectionState().State != ConnectionIdle {
		if _, err := e.StopConnection(); err != nil {
			return err
		}
	}
	// Stop can start and finish in idle. Wait for the latest request itself,
	// including a repeated Stop that superseded the one we issued.
	timer := time.NewTimer(stopWait)
	defer timer.Stop()
	for {
		e.conn.mu.Lock()
		done, state := e.conn.stopDone, e.conn.state
		e.conn.mu.Unlock()
		if done == nil {
			if state.State != ConnectionIdle {
				return jsonrpc.Failed(ReasonStopFailed, "the connection did not stop before the data change")
			}
			return e.checkShutdown(state)
		}
		select {
		case <-done:
		case <-timer.C:
			return jsonrpc.Failed(ReasonStopTimeout, "the connection did not stop before the data change")
		}
	}
}

func (e *Engine) checkShutdown(state ConnectionState) error {
	if e.KillSwitchState().Error == ReasonKillSwitchReleaseFailed {
		return jsonrpc.Failed(ReasonKillSwitchReleaseFailed, "system block removal is not confirmed")
	}
	if state.ProxyReleaseFailed {
		return jsonrpc.Failed(ReasonSystemProxyReleaseFailed, "system proxy recovery is not confirmed")
	}
	// A lost helper or failed reconnect can be the primary connection error.
	e.conn.mu.Lock()
	closeErr := e.conn.lastCloseErr
	e.conn.mu.Unlock()
	if reason := shutdownFailure(closeErr); reason != "" {
		return jsonrpc.Failed(reason, "could not confirm that the connection stopped")
	}
	switch state.Error {
	case ReasonStopFailed, ReasonStopTimeout, ReasonKillSwitchReleaseFailed, ReasonSystemProxyReleaseFailed:
		return jsonrpc.Failed(state.Error, "could not confirm that the connection stopped")
	}
	return nil
}
