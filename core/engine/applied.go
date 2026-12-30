package engine

import (
	"context"
	"slices"
)

// appliedConnection belongs to one start and its running session. Only the result of the comparison
// crosses the API. conn.mu protects the snapshot, including while a browser login is pending.
type appliedConnection struct {
	settings             Settings
	servers, endpoints   []string
	changed, edited      bool
	intentChanged, login bool
	withoutSpoof         bool
}

func (a *appliedConnection) needsRestart() bool {
	return a != nil && (a.changed || a.edited)
}

// Server selection has its own reconnect path. The system proxy and kill switch can change in place.
func connectionSettingsChanged(a, b Settings) bool {
	return a.Tun != b.Tun || tunChanged(a, b) || a.Preset != b.Preset || a.AllowLAN != b.AllowLAN ||
		proxyChanged(a, b) || a.IPv6 != b.IPv6 || a.RealityOnXray != b.RealityOnXray || dnsChanged(a, b) ||
		a.WARP != b.WARP || a.WARPMode != b.WARPMode || a.WARPWireGuard != b.WARPWireGuard || a.WARPMASQUE != b.WARPMASQUE ||
		a.MuxDefault != b.MuxDefault || a.MuxProtocol != b.MuxProtocol || a.MuxConcurrency != b.MuxConcurrency ||
		a.FragmentDefault != b.FragmentDefault || a.FingerprintDefault != b.FingerprintDefault ||
		a.SpoofDefault != b.SpoofDefault || a.SpoofSNI != b.SpoofSNI || a.SpoofMethod != b.SpoofMethod ||
		a.QUICIdleTimeout != b.QUICIdleTimeout || a.QUICKeepAlive != b.QUICKeepAlive ||
		a.QUICStreamWindow != b.QUICStreamWindow || a.QUICConnectionWindow != b.QUICConnectionWindow ||
		a.QUICMaxStreams != b.QUICMaxStreams || a.QUICInitialPacketSize != b.QUICInitialPacketSize || a.QUICDisablePMTUD != b.QUICDisablePMTUD ||
		a.NTP != b.NTP || a.NTPServer != b.NTPServer || a.NTPPort != b.NTPPort || a.NTPInterval != b.NTPInterval || a.NTPOutbound != b.NTPOutbound ||
		a.XraySystemCerts != b.XraySystemCerts || a.InsecureDefault != b.InsecureDefault ||
		a.DebugLog != b.DebugLog || a.Stats != b.Stats || a.TrafficHistory != b.TrafficHistory
}

// A newer request cancels ctx under conn.mu. Do not publish an older start over its successor.
func (e *Engine) beginApplied(ctx context.Context, settings Settings) {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	approved := e.conn.applied != nil && e.conn.applied.withoutSpoof
	e.conn.applied = &appliedConnection{settings: settings, withoutSpoof: approved}
	state := e.conn.state
	state.Preset = settings.Preset
	e.setState(state)
}

// A change of settings can be undone. An edit of a route stays pending until the next start.
func (e *Engine) updateApplied(change func(*appliedConnection)) {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if old := e.conn.replacing; old != nil && old.applied != nil {
		change(old.applied)
	}
	a := e.conn.applied
	if a == nil {
		return
	}
	change(a)
	if state := e.conn.state; state.State == ConnectionRunning && state.RestartRequired != a.needsRestart() {
		e.setState(state)
	}
}

func (e *Engine) routeEdited(used func(*appliedConnection) bool) {
	e.updateApplied(func(a *appliedConnection) {
		if len(a.servers) != 0 && used(a) {
			a.edited = true
		}
	})
}

func (e *Engine) presetEdited(id string) {
	e.routeEdited(func(a *appliedConnection) bool { return a.settings.Preset == id })
}

func (e *Engine) serversEdited(ids map[string]bool) {
	e.routeEdited(func(a *appliedConnection) bool {
		return slices.ContainsFunc(a.servers, func(id string) bool { return ids[id] })
	})
}

func (e *Engine) endpointEdited(id string, on bool) {
	e.routeEdited(func(a *appliedConnection) bool { return on || slices.Contains(a.endpoints, id) })
}
