package engine

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/common/trafficcontrol"
	"github.com/sagernet/sing/common/control"

	"PorosCore/config"
	"PorosCore/internal/boxbox"
	"PorosCore/internal/jsonrpc"
	"PorosCore/profile"

	// Xray's protocols and transports register themselves.
	_ "PorosCore/internal/distro/all"
)

// resolveTimeout bounds the lookup of addresses Xray dials.
const resolveTimeout = 10 * time.Second

// singBoxLogLevel keeps the log to warnings and errors; the debug log adds every connection.
func singBoxLogLevel(debug bool) string {
	if debug {
		return "info"
	}
	return "warn"
}

type connection struct {
	// mu guards state, applied, replacing, serial and cancelStart. A newer start or a stop raises serial and cancels the start that
	// runs, and a request that is no longer the last one leaves the state to the one that is.
	mu           sync.Mutex
	state        ConnectionState
	serial       uint64
	resumeServer string
	applied      *appliedConnection
	replacing    *queuedReplacement
	installing   bool
	dataChange   string
	closing      bool
	cancelStart  context.CancelFunc
	stopDone     chan struct{}
	login        *pendingLogin
	// lifecycle runs one start or stop at a time and guards running.
	lifecycle sync.Mutex
	running   *runningConnection
	// Recovery may fail alongside a separate connection or guard error.
	proxyReleaseFailed atomic.Bool
	// box is the running sing-box, for downloads through the connection that must not wait for a start.
	box atomic.Pointer[boxbox.Box]
	// tracker follows its connections while the statistics are on, for lists that must not wait for a start either.
	tracker atomic.Pointer[trafficcontrol.Manager]
	// onXray tells that Xray runs the server of the connection.
	onXray atomic.Bool
	// history counts the traffic of the connection for the history while it is kept.
	history atomic.Pointer[historyTracker]
}

// connError is a failed start: a reason for the interface and the details.
type connError struct {
	reason string
	text   string
}

func (e connError) Error() string { return e.text }

func failure(reason, format string, args ...any) error {
	return connError{reason: reason, text: fmt.Sprintf(format, args...)}
}

func (e *Engine) ConnectionState() ConnectionState {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	return e.conn.state
}

// setState announces a state; the caller holds conn.mu, so that events leave in the order of the changes.
func (e *Engine) setState(state ConnectionState) {
	state.RequestID = e.conn.serial
	state.ProxyReleaseFailed = e.conn.proxyReleaseFailed.Load()
	if state.State == ConnectionIdle {
		e.conn.applied = nil
	}
	state.RestartRequired = state.State == ConnectionRunning && e.conn.applied.needsRestart()
	e.conn.state = state
	e.notify(EventConnectionChanged, state)
}

// StartConnection connects with the current settings in the background; a running connection is replaced.
func (e *Engine) StartConnection() (ConnectionState, error) {
	return e.requestConnection(ConnectionStart{})
}

// Connection starts, installation and data changes must check the same reservations under conn.mu.
// Stop stays available so that a data change can drain an active session.
func (c *connection) reservationError() error {
	switch {
	case c.closing:
		return context.Canceled
	case c.installing:
		return jsonrpc.Failed(ReasonUpdateInstalling, "Poros is installing an update")
	case c.dataChange == ReasonCleanupInProgress:
		return jsonrpc.Failed(c.dataChange, "Poros is removing traces")
	case c.dataChange != "":
		return jsonrpc.Failed(c.dataChange, "Poros is replacing profile data")
	}
	return nil
}

// The caller holds writeMu and conn.mu so the selection cannot change between admission and tracking.
func (e *Engine) startConnectionLocked(settings Settings) (ConnectionState, error) {
	if err := e.conn.reservationError(); err != nil {
		return ConnectionState{}, err
	}
	replacing := e.conn.replacing
	if e.conn.state.State == ConnectionRunning {
		replacing = &queuedReplacement{state: e.conn.state, applied: e.conn.applied}
	}
	serial := e.nextRequest()
	e.conn.replacing = replacing
	e.conn.applied = &appliedConnection{settings: settings}
	ctx, cancel := context.WithCancel(context.Background())
	e.conn.cancelStart = cancel
	e.setState(ConnectionState{State: ConnectionStarting})
	go e.runStart(ctx, serial)
	return e.conn.state, nil
}

// nextRequest makes a request the last one and cancels a start that runs; the caller holds conn.mu.
func (e *Engine) nextRequest() uint64 {
	e.conn.serial++
	e.conn.resumeServer = ""
	e.conn.applied = nil
	e.conn.replacing = nil
	if e.conn.cancelStart != nil {
		e.conn.cancelStart()
		e.conn.cancelStart = nil
	}
	return e.conn.serial
}

// StopConnection disconnects in the background; a start that runs is cancelled where it can be.
func (e *Engine) StopConnection() (ConnectionState, error) {
	e.conn.mu.Lock()
	if e.conn.closing {
		e.conn.mu.Unlock()
		return ConnectionState{}, context.Canceled
	}
	serial := e.nextRequest()
	done := make(chan struct{})
	e.conn.stopDone = done
	active := e.conn.state.State != ConnectionIdle
	e.conn.state.RequestID = serial
	if active {
		state := e.conn.state
		state.State = ConnectionStopping
		state.Login = nil
		e.setState(state)
	}
	state := e.conn.state
	e.conn.mu.Unlock()
	go func() {
		// A Stop with nothing up changes no address.
		e.runStop(serial, active || e.KillSwitchState().needsStop())
		e.conn.mu.Lock()
		if e.conn.stopDone == done {
			e.conn.stopDone = nil
		}
		close(done)
		e.conn.mu.Unlock()
	}()
	return state, nil
}

// onDefaultInterface reconnects a connection on Xray when the network changes: its sockets are bound to the old
// interface. sing-box follows the network on its own.
func (e *Engine) onDefaultInterface(iface *control.Interface, _ int) {
	generation := e.latency.network.Add(1)
	// Without a network the addresses found before are no longer the user's: they go until it comes back.
	if iface == nil {
		e.clearNetworkCheck()
		return
	}
	// The monitor waits for its callbacks, and a start may hold the lifecycle for long.
	go e.refreshInterface(generation, iface.Name, e.conn.box.Load())
}

func (e *Engine) refreshInterface(generation uint64, name string, observed *boxbox.Box) {
	if e.rebindConnection(generation, name, observed) {
		return
	}
	e.conn.mu.Lock()
	current := !e.conn.closing && generation == e.latency.network.Load()
	e.conn.mu.Unlock()
	if current {
		e.requestNetworkCheck()
	}
}

// A network notification may rebind the observed session, never accept a pending selection or mode.
func (e *Engine) rebindConnection(generation uint64, name string, observed *boxbox.Box) bool {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	running := e.conn.running
	if observed == nil || observed != e.conn.box.Load() || running == nil || running.iface == "" || running.iface == name {
		return false
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	settings, err := e.Settings()
	if err != nil {
		return false
	}
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	state := e.conn.state
	if state.State != ConnectionRunning || generation != e.latency.network.Load() {
		return false
	}
	target := ConnectionTarget{Server: state.ServerID, Preset: state.Preset, Tun: state.Tun}
	if !target.matches(settings) {
		return false
	}
	_, err = e.startConnectionLocked(settings)
	return err == nil
}

// tunGoneTimeout covers Windows removing the adapter of a core that was killed with the TUN up.
const tunGoneTimeout = 10 * time.Second

// waitTunGone waits until no adapter has the name of Poros's TUN: sing-box would otherwise take over an adapter
// that is about to disappear, with its routes still pointing into it.
func waitTunGone(ctx context.Context, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := net.InterfaceByName(config.TunName); err != nil {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// prepareTun waits for the TUN of an earlier start to go and removes an adapter an earlier run left behind; false
// is a TUN that cannot come up now.
func prepareTun(ctx context.Context) bool {
	if !waitTunGone(ctx, tunGoneTimeout) {
		return false
	}
	if removed, err := removeStaleTun(); err != nil {
		log.Printf("connection: the TUN adapter an earlier run left behind could not be removed: %v", err)
	} else if removed {
		log.Print("connection: removed the TUN adapter an earlier run left behind")
	}
	return true
}

// tunFailed tells a start that failed on the TUN, in the words of sing-box's tun inbound.
func tunFailed(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "tun interface") || strings.Contains(text, "tun stack")
}

func coreName(onXray bool) string {
	if onXray {
		return "Xray"
	}
	return "sing-box"
}

// A clean exit can restore one launch. A failed start, a crash or a later
// manual stop must never reuse the previous session's intent.
func (e *Engine) takeResumeServer() error {
	return e.db.Update(func(tx *profileTx) error {
		value, err := tx.get(bucketMeta, keyResumeServer)
		if err != nil {
			return err
		}
		e.conn.resumeServer = string(value)
		return tx.remove(bucketMeta, keyResumeServer)
	})
}

func (e *Engine) serverProfile(id string) (p profile.Profile, found bool, err error) {
	err = e.db.View(func(tx *profileTx) error {
		place, err := findServer(tx, id)
		if place.found() {
			p, found = place.servers[place.index].Profile, true
		}
		return err
	})
	return p, found, err
}

// resolveHosts looks up transport addresses before the tunnel starts, preferring IPv4.
func resolveHosts(ctx context.Context, resolver *net.Resolver, hosts []string, ipv4Only, dohOnly bool) (map[string]netip.Addr, error) {
	resolved := make(map[string]netip.Addr, len(hosts))
	for _, host := range hosts {
		addr, err := netip.ParseAddr(host)
		switch {
		case err == nil:
			addr = addr.Unmap()
		case dohOnly:
			// PF permits only the bootstrap HTTPS resolvers outside the tunnel.
			addr, err = lookupDoH(ctx, host, ipv4Only)
		default:
			addr, err = lookupPast(ctx, resolver, host, ipv4Only)
		}
		if err != nil {
			return nil, err
		}
		resolved[host] = addr
	}
	return resolved, nil
}

func (e *Engine) permitServers(in config.Input) (func(), error) {
	filter, ok := e.guard.(interface {
		permitServers(GuardLink, config.Input) (func(), error)
	})
	if !ok {
		return nil, failure(ReasonKillSwitchFailed, "PF guard unavailable")
	}
	e.ks.mu.Lock()
	link := e.ks.link
	e.ks.mu.Unlock()
	return filter.permitServers(link, in)
}
