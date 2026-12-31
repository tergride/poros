package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime"
	"sync"
	"time"

	"github.com/sagernet/sing-box/common/trafficcontrol"
	"github.com/xtls/xray-core/core"

	"PorosCore/config"
	"PorosCore/internal/boxbox"
	"PorosCore/internal/boxmain"
	"PorosCore/internal/probe"
	"PorosCore/internal/xray"
	"PorosCore/profile"
)

// stopTimeout bounds the close of the engines. A stalled TUN may require a core restart.
const stopTimeout = 10 * time.Second

var (
	errCloseTimeout = errors.New("the connection did not close in time")
	errCloseFailed  = errors.New("connection shutdown failed")
)

// Only a lost service acknowledgement can be verified again. A combined
// error must never inherit this capability from one of its causes.
type pendingRelease struct {
	cause error
	check func(context.Context) error
}

func (p *pendingRelease) Error() string { return p.cause.Error() }
func (p *pendingRelease) Unwrap() error { return p.cause }

type runningConnection struct {
	network interface {
		Close() error
		Lost() <-chan struct{}
	}
	box    *boxbox.Box
	cancel context.CancelFunc
	xray   *core.Instance
	// iface is the interface Xray's sockets are bound to.
	iface string
	tun   bool
	// A recovery file may already exist after a partial or unconfirmed proxy change.
	systemProxy bool
	// refusing is the refusal of the kill switch, which has no server.
	refusing      bool
	cancelReports context.CancelFunc
	reports       sync.WaitGroup
	// marks tell another Poros on the computer that the port of the local proxy, and the TUN, are taken.
	marks marks
	// port is that of the local proxy, systemPort that of the system proxy while the local one asks for a
	// password, else 0.
	port, systemPort uint16
}

// systemProxyPort is the port the system proxy of Windows points at.
func (r *runningConnection) systemProxyPort() uint16 {
	if r.systemPort != 0 {
		return r.systemPort
	}
	return r.port
}

func (e *Engine) launchConnection(ctx context.Context, plan *connectionPlan, built *connectionConfig, logins f5Logins) (ConnectionState, error) {
	settings := plan.settings
	guarded := settings.KillSwitch != KillSwitchOff
	running := &runningConnection{
		iface:      built.input.Interface,
		tun:        settings.Tun,
		port:       built.input.MixedPort,
		systemPort: built.input.SystemPort,
	}
	var trackers connectionTrackers
	if err := running.startEngines(ctx, built, guarded, trackers.attach(settings)); err != nil {
		return ConnectionState{}, err
	}
	// Once sing-box has started, even a canceled start goes through stopRunning.
	trafficCtx := e.publishConnection(running, guarded, trackers)
	if err := running.awaitReady(ctx, plan.endpoints, e.handleF5(logins, settings.Tun)); err != nil {
		return ConnectionState{}, err
	}
	if err := e.checkStartIntent(ctx); err != nil {
		return ConnectionState{}, err
	}
	state := ConnectionState{State: ConnectionRunning, ServerID: settings.Server, Tun: settings.Tun, Servers: plan.route.ids,
		Endpoints: plan.preset.Endpoints, Preset: settings.Preset}
	if err := e.syncProxyOf(settings); err != nil {
		if settings.SystemProxy && (runtime.GOOS == "linux" || runtime.GOOS == "darwin") {
			return ConnectionState{}, failure(ReasonSystemProxyFailed, "%v", err)
		}
		state.Error, state.ErrorText = proxyFailure(settings.SystemProxy), err.Error()
		log.Printf("connection: system proxy: %v", err)
	}
	state.SystemProxy = running.systemProxy
	state.Since = e.now().UnixMilli()
	running.reports.Go(func() { e.pingConnection(trafficCtx, running.box, settings.Server) })
	return state, nil
}

func (r *runningConnection) startEngines(ctx context.Context, built *connectionConfig, guarded bool, trackTraffic func(*boxbox.Box)) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			r.marks.release()
			if r.xray != nil {
				r.xray.Close()
			}
		}
	}()
	// Xray listens first: sing-box dials its bridge.
	if built.xray != nil {
		if r.xray, err = xray.CreateXrayInstance(string(built.xray)); err != nil {
			return failure(ReasonStartFailed, "Xray: %v", err)
		}
		if err = r.xray.Start(); err != nil {
			return failure(ReasonStartFailed, "Xray: %v", err)
		}
		if err = ctx.Err(); err != nil {
			return err
		}
	}
	if r.marks, err = holdMarks(r.port, r.tun); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if r.tun {
		err = r.openTunnel(ctx, built, guarded, trackTraffic)
	} else {
		r.box, r.cancel, err = boxmain.Create(built.singBox, trackTraffic)
	}
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if r.tun {
		return failure(ReasonTunUnavailable, "%v", err)
	}
	return failure(ReasonStartFailed, "sing-box: %v", err)
}

type connectionTrackers struct {
	counter *trafficCounter
	tracker *trafficcontrol.Manager
	history *historyTracker
}

// Attach before sing-box starts so the trackers see the first connection.
func (t *connectionTrackers) attach(settings Settings) func(*boxbox.Box) {
	if settings.Stats {
		t.counter = &trafficCounter{serverID: settings.Server}
	}
	return func(box *boxbox.Box) {
		if t.counter != nil {
			t.tracker = trafficcontrol.NewManager()
			box.Router().AppendTracker(t.counter)
			box.Router().AppendTracker(t.tracker)
		}
		if historyOn(settings) {
			t.history = newHistoryTracker(settings.Server)
			box.Router().AppendTracker(t.history)
		}
	}
}

// Both a real connection and a kill switch refusal own a runtime.
func (e *Engine) adoptRunning(r *runningConnection) {
	e.replaceRunning(r)
	if r.network != nil {
		go e.watchNetwork(r)
	}
	if r.tun {
		e.noteTun()
	}
}

func (e *Engine) publishConnection(r *runningConnection, guarded bool, trackers connectionTrackers) context.Context {
	e.adoptRunning(r)
	e.conn.box.Store(r.box)
	e.conn.tracker.Store(trackers.tracker)
	e.conn.history.Store(trackers.history)
	e.conn.onXray.Store(r.xray != nil)
	if r.tun {
		e.setGuarding(guarded, r)
	}
	trafficCtx, cancel := context.WithCancel(context.Background())
	r.cancelReports = cancel
	if trackers.counter != nil {
		e.traffic.mu.Lock()
		e.traffic.active = trackers.counter
		e.traffic.mu.Unlock()
		r.reports.Go(func() { e.reportTraffic(trafficCtx, trackers.counter) })
	}
	if trackers.history != nil {
		r.reports.Go(func() { e.keepHistory(trafficCtx, trackers.history) })
	}
	return trafficCtx
}

// A history flush may already have taken the counters. Wait for it before
// the final snapshot and before closing the session or its database.
func (r *runningConnection) stopTraffic() {
	if r.cancelReports != nil {
		r.cancelReports()
	}
	r.reports.Wait()
}

// The caller holds lifecycle. Once the proxy has been restored or deliberately
// handed over, no new work should reach the connection through the engine.
func (e *Engine) stopRunning(proxy proxyOnStop) error {
	var err error
	if proxy == restoreSystemProxy {
		err = e.clearSystemProxy()
	}
	r := e.conn.running
	if r == nil {
		return err
	}
	e.replaceRunning(nil)
	e.conn.box.Store(nil)
	e.conn.tracker.Store(nil)
	e.conn.onXray.Store(false)
	r.stopTraffic()
	e.recordHistory(e.conn.history.Swap(nil))
	closeErr := r.close(stopTimeout)
	if closeErr != nil {
		lost, retry := closeErr.(interface{ ConfirmRelease(context.Context) error })
		closeErr = fmt.Errorf("%w: %w", errCloseFailed, closeErr)
		if r.tun && retry {
			closeErr = &pendingRelease{cause: closeErr, check: lost.ConfirmRelease}
		}
	}
	e.conn.mu.Lock()
	e.conn.lastCloseErr = closeErr
	e.conn.mu.Unlock()
	if closeErr == nil && r.tun {
		e.tunnelStopped()
	}
	return errors.Join(closeErr, err)
}

func (r *runningConnection) close(timeout time.Duration) error {
	// Shared events and mappings must outlive the stack, even on timeout.
	owner, shared := r.network.(interface{ Revoke() error })
	done := make(chan error, 1)
	go func() {
		r.cancel()
		err := r.box.Close()
		var releaseErr error
		if shared {
			releaseErr = r.network.Close()
		}
		if r.xray != nil {
			err = errors.Join(err, r.xray.Close())
		}
		if err != nil {
			done <- errors.Join(err, releaseErr)
		} else {
			done <- releaseErr
		}
	}()
	var err error
	select {
	case err = <-done:
	case <-time.After(timeout):
		err = errCloseTimeout
		if shared {
			err = errors.Join(err, owner.Revoke())
		}
	}
	if !shared && r.network != nil {
		err = errors.Join(err, r.network.Close())
	}
	// A later start must not mistake our own marks for another Poros instance.
	r.marks.release()
	return err
}

// OpenVPN and OpenConnect refuse connections until their handshake is done.
func (r *runningConnection) awaitReady(ctx context.Context, endpoints []profile.Profile, auth probe.BrowserAuth) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := probe.AwaitTunnelsWithAuth(ctx, r.box, config.TagProxy, auth); err != nil && ctx.Err() == nil {
		return err
	}
	for i, endpoint := range endpoints {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := probe.AwaitTunnelsWithAuth(ctx, r.box, config.EndpointTag(i), auth); err != nil && ctx.Err() == nil {
			var problem connError
			if errors.As(err, &problem) {
				return problem
			}
			return failure(ReasonEndpointFailed, "%s: %v", endpoint.Name, err)
		}
	}
	return ctx.Err()
}
