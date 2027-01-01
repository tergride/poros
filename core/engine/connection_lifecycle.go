package engine

import (
	"context"
	"errors"
	"log"
	"time"

	"PorosCore/config"
)

type proxyOnStop uint8

const (
	restoreSystemProxy proxyOnStop = iota
	keepSystemProxy
)

// A newer selection may have arrived while this start waited for the lifecycle.
// A superseded attempt must not consume the old session or the newer request.
func (e *Engine) takeStart(serial uint64) bool {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if serial != e.conn.serial {
		return false
	}
	old := e.conn.replacing
	e.conn.replacing = nil
	if a := e.conn.applied; a != nil && a.intentChanged {
		if old != nil && e.conn.running != nil && !e.conn.running.refusing {
			e.conn.applied = old.applied
			e.latency.changedSerial = 0
			if old.routeEdited {
				e.latency.changedSerial = serial
			}
			e.setState(old.state)
		} else {
			e.setState(ConnectionState{State: ConnectionIdle, Error: ReasonStartFailed, ErrorText: "connection selection or protection changed before startup"})
		}
		return false
	}
	return true
}

func (e *Engine) runStart(ctx context.Context, serial uint64) {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	if !e.takeStart(serial) {
		return
	}
	held := e.needsRefusal()
	var stopErr error
	if e.conn.running != nil || e.sysProxy.Active() {
		settings, _ := e.Settings()
		proxy := restoreSystemProxy
		if settings.KillSwitch == KillSwitchConnected {
			proxy = keepSystemProxy
		}
		stopErr = e.stopRunning(proxy)
	}

	began := time.Now()
	state, err := e.startRunning(ctx)
	took := time.Since(began).Round(time.Millisecond)
	if err == nil {
		if reason := shutdownFailure(stopErr); reason != "" {
			state.Error, state.ErrorText = reason, stopErr.Error()
		}
		if err = e.publishStart(ctx, serial, state); err == nil {
			log.Printf("connection: running in %s", took)
			return
		}
	}
	state = e.failedStart(ctx, held, errors.Join(err, stopErr))
	if ctx.Err() != nil {
		log.Printf("connection: the start was cancelled after %s", took)
	} else {
		log.Printf("connection: the start failed after %s: %s", took, state.ErrorText)
	}
	_ = e.publishStart(ctx, serial, state)
}

// Before adoption startEngines owns partial resources. Afterwards every
// failure, including a superseded publication, rolls back here under lifecycle.
func (e *Engine) failedStart(ctx context.Context, held bool, err error) ConnectionState {
	state := ConnectionState{State: ConnectionIdle, Error: ReasonStartFailed}
	var failed connError
	if errors.As(err, &failed) {
		state.Error = failed.reason
	}
	if e.conn.running != nil {
		proxy := keepSystemProxy
		if state.Error == ReasonSystemProxyFailed {
			proxy = restoreSystemProxy
		}
		err = errors.Join(err, e.stopRunning(proxy))
	}
	state.ErrorText = err.Error()
	if !serviceTun && e.helperGuard() && state.Error == ReasonKillSwitchFailed && ctx.Err() == nil {
		// A refused prompt must stay visible and must not trigger another one.
		_ = e.releaseKillSwitch()
		e.failKillSwitch(state.Error, err)
	} else {
		e.afterFailedStart(held, ctx.Err() != nil)
	}
	return state
}

// The selection can change while the OS applies the proxy. Recheck under the same lock as publication.
func (e *Engine) publishStart(ctx context.Context, serial uint64, state ConnectionState) error {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if serial != e.conn.serial {
		return context.Canceled
	}
	if state.State == ConnectionRunning {
		if err := e.conn.checkIntent(ctx); err != nil {
			return err
		}
	}
	e.setState(state)
	go e.requestNetworkCheck()
	return nil
}

func shutdownFailure(err error) string {
	switch {
	case errors.Is(err, errCloseTimeout):
		return ReasonStopTimeout
	case errors.Is(err, errCloseFailed):
		return ReasonStopFailed
	}
	return ""
}

func (e *Engine) stopFailure(err error) string {
	if reason := shutdownFailure(err); reason != "" {
		return reason
	}
	if e.conn.proxyReleaseFailed.Load() {
		return ReasonSystemProxyReleaseFailed
	}
	return ReasonKillSwitchReleaseFailed
}

// A refusal or system block can change outside Stop while the connection
// stays idle. The caller holds lifecycle.
func (e *Engine) publishIdleRecovery(stopErr error) {
	block := e.KillSwitchState()
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	state := e.conn.state
	if state.State != ConnectionIdle {
		return
	}
	pending := e.conn.proxyReleaseFailed.Load()
	reason := shutdownFailure(stopErr)
	switch {
	case reason != "":
		state.Error, state.ErrorText = reason, stopErr.Error()
	case state.Error == ReasonSystemProxyReleaseFailed && !pending,
		state.Error == ReasonKillSwitchReleaseFailed && !block.needsStop() && block.Error == "":
		state.Error, state.ErrorText = "", ""
	}
	if state.ProxyReleaseFailed != pending || state.Error != e.conn.state.Error || state.ErrorText != e.conn.state.ErrorText {
		e.setState(state)
	}
}

func (e *Engine) runStop(serial uint64, changesNetwork bool) {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	e.conn.mu.Lock()
	latest, previous := serial == e.conn.serial, e.conn.state
	lastCloseErr := e.conn.lastCloseErr
	cleaning := e.conn.dataChange == ReasonCleanupInProgress
	e.conn.mu.Unlock()
	if !latest {
		return
	}
	state := ConnectionState{State: ConnectionIdle}
	// A second Stop can restore the proxy and filters, but cannot close a
	// runtime the previous Stop already handed off to a stalled engine.
	if previous.State == ConnectionIdle && (previous.Error == ReasonStopTimeout || previous.Error == ReasonStopFailed) {
		state.Error, state.ErrorText = previous.Error, previous.ErrorText
	} else if e.conn.running == nil && lastCloseErr != nil {
		state.Error, state.ErrorText = shutdownFailure(lastCloseErr), lastCloseErr.Error()
	}
	hadTun := e.conn.running != nil && e.conn.running.tun
	recheck, pending := lastCloseErr.(*pendingRelease)
	pending = pending && e.conn.running == nil && state.Error == ReasonStopFailed
	err := e.releaseKillSwitch()
	confirmed := false
	if pending && err == nil && !e.KillSwitchState().needsStop() && !e.sysProxy.Active() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		checkErr := recheck.check(ctx)
		confirmed = checkErr == nil && ctx.Err() == nil
		cancel()
	}
	if cleaning && err == nil && hadTun && !waitTunGone(context.Background(), tunGoneTimeout) {
		// Windows can forget a network only after its adapter disappears.
		log.Print("cleanup: the TUN adapter is still there")
	}
	if err != nil {
		if state.Error == "" {
			state.Error, state.ErrorText = e.stopFailure(err), err.Error()
		}
		log.Printf("connection: stop: %v", err)
	}
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if serial == e.conn.serial {
		if confirmed {
			e.conn.lastCloseErr = nil
			state.Error, state.ErrorText = "", ""
		}
		e.setState(state)
		if changesNetwork && !cleaning {
			go e.requestNetworkCheck()
		}
	}
}

// startRunning brings a connection up; the caller holds the lifecycle and nothing runs. Cancelling ctx stops it at
// the next step: sing-box opening the TUN cannot be interrupted, so what it opened is closed again.
func (e *Engine) startRunning(ctx context.Context) (ConnectionState, error) {
	plan, err := e.prepareConnection(ctx)
	if err != nil {
		return ConnectionState{}, err
	}
	settings := plan.settings
	gateways := config.F5Gateways(plan.route.server, plan.route.links, plan.endpoints)
	logins, err := e.prepareLogins(ctx, settings, gateways)
	if err != nil {
		return ConnectionState{}, err
	}
	if err = e.checkStartIntent(ctx); err != nil {
		return ConnectionState{}, err
	}
	port, systemPort, err := e.prepareNetwork(ctx, plan)
	if err != nil {
		return ConnectionState{}, err
	}
	built, err := e.buildConnection(ctx, plan, port, systemPort, logins)
	if err != nil {
		return ConnectionState{}, err
	}
	if err = e.checkStartIntent(ctx); err != nil {
		return ConnectionState{}, err
	}
	if plan.pfGuarded() {
		clearPending, err := e.permitServers(built.input)
		if err != nil {
			return ConnectionState{}, err
		}
		defer clearPending()
	}
	return e.launchConnection(ctx, plan, built, logins)
}

func (e *Engine) watchNetwork(r *runningConnection) {
	<-r.network.Lost()
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	if e.conn.running != r {
		return
	}
	err := e.stopRunning(restoreSystemProxy)
	if serviceTun {
		// A service or a worker may have failed while the independent
		// block still protects this window. Keep its recovery mark.
		e.tunnelStopped()
	} else if e.helperGuard() {
		e.setGuarding(false, nil)
	}
	if r.refusing {
		e.publishIdleRecovery(err)
		return
	}
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if e.conn.state.State == ConnectionRunning {
		e.setState(ConnectionState{State: ConnectionIdle, Error: ReasonTunUnavailable, ErrorText: errors.Join(errors.New("network helper stopped"), err).Error()})
	}
}

func (e *Engine) closeConnection() error {
	state := e.ConnectionState()
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	handover := e.ks.handover.Load()
	var err error
	if !handover && e.conn.running != nil && !e.conn.running.refusing && state.State == ConnectionRunning && state.ServerID != "" {
		err = e.db.Update(func(tx *profileTx) error {
			settings, err := readSettings(tx)
			if err != nil || !settings.AutoConnect || settings.Server != state.ServerID {
				return err
			}
			return tx.put(bucketMeta, keyResumeServer, []byte(state.ServerID))
		})
	}
	proxy := restoreSystemProxy
	if handover {
		proxy = keepSystemProxy
	}
	return errors.Join(err, e.stopRunning(proxy))
}
