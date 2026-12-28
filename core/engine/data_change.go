package engine

import (
	"time"

	"PorosCore/internal/jsonrpc"
)

const stopWait = 20 * time.Second

type handoverRequest struct {
	Protection string `json:"protection,omitempty"`
	Stop       bool   `json:"stop,omitempty"`
}

// Only the native supervisor can reserve the interval between a confirmed
// stop and the replacement core. A normal handover keeps existing protection.
func (e *Engine) prepareHandover(req handoverRequest) (any, error) {
	if req.Protection == "" && !req.Stop {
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
		if err := e.stopForDataChange(); err != nil {
			e.finishDataChange(ReasonProfileBusy)
			return nil, err
		}
		e.conn.lifecycle.Lock()
		block := e.KillSwitchState()
		busy := block.On || block.Activating || e.conn.running != nil || e.sysProxy.Active()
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

// stopForDataChange stops the connection and waits for it to be down.
func (e *Engine) stopForDataChange() error {
	if e.ConnectionState().State != ConnectionIdle {
		if _, err := e.StopConnection(); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(stopWait)
	for {
		state := e.ConnectionState()
		if state.State == ConnectionIdle {
			if e.KillSwitchState().Error == ReasonKillSwitchReleaseFailed {
				return jsonrpc.Failed(ReasonKillSwitchReleaseFailed, "system block removal is not confirmed")
			}
			if state.ProxyReleaseFailed {
				return jsonrpc.Failed(ReasonSystemProxyReleaseFailed, "system proxy recovery is not confirmed")
			}
			switch state.Error {
			case ReasonStopFailed, ReasonStopTimeout, ReasonKillSwitchReleaseFailed, ReasonSystemProxyReleaseFailed:
				return jsonrpc.Failed(state.Error, "could not confirm that the connection stopped")
			}
			return nil
		}
		if time.Now().After(deadline) {
			return jsonrpc.Failed(ReasonStopTimeout, "the connection did not stop before the data change")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
