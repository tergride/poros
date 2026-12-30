package engine

import (
	"context"
	"errors"
	"log"
	"net"
	"strconv"

	"PorosCore/config"
	"PorosCore/internal/marker"
	"PorosCore/internal/netmon"
	"PorosCore/internal/network"
	"PorosCore/profile"
)

// The plan belongs to one attempt. A later write may mark the applied route stale,
// but it cannot replace a profile or endpoint during authentication.
type connectionPlan struct {
	settings  Settings
	route     serverRoute
	preset    config.Preset
	endpoints []profile.Profile
}

func startIntentChanged(a, b Settings) bool {
	return a.Server != b.Server || a.Preset != b.Preset || a.Tun != b.Tun ||
		a.SystemProxy != b.SystemProxy || a.KillSwitch != b.KillSwitch
}

func (e *Engine) checkStartIntent(ctx context.Context) error {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	return e.conn.checkIntent(ctx)
}

// A browser response can already be in the reply channel when settings change.
// Recheck before spending a code, changing protection or starting the engines.
func (c *connection) checkIntent(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a := c.applied; a != nil && a.intentChanged {
		if a.login {
			return failure(ReasonLoginCancelled, "F5 login no longer matches the connection")
		}
		return failure(ReasonStartFailed, "connection selection or protection changed during startup")
	}
	return nil
}

func (e *Engine) prepareConnection(ctx context.Context) (*connectionPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if e.KillSwitchState().Error == ReasonKillSwitchReleaseFailed {
		return nil, failure(ReasonKillSwitchReleaseFailed, "system block removal is not confirmed")
	}
	// Keep the settings snapshot and its event ordered with settings.changed.
	e.writeMu.Lock()
	if err := e.checkStartIntent(ctx); err != nil {
		e.writeMu.Unlock()
		return nil, err
	}
	settings, err := e.Settings()
	if err == nil && settings.Server != "" {
		e.beginApplied(ctx, settings)
	}
	e.writeMu.Unlock()
	if err != nil {
		return nil, err
	}
	if err := e.checkPlatform(ctx, settings); err != nil {
		return nil, err
	}
	if settings.Tun && settings.KillSwitch == KillSwitchConnected && (elevated() || e.helperGuard()) && !e.mayNeedBrowserLogin() {
		if err = e.checkStartIntent(ctx); err != nil {
			return nil, err
		}
		if err = e.armBeforeTunnel(); err != nil {
			return nil, err
		}
	}
	plan, err := e.readConnectionPlan(ctx, settings)
	if err != nil {
		return nil, err
	}
	if err := checkTunAccess(settings); err != nil {
		return nil, err
	}
	return plan, nil
}

func (e *Engine) checkPlatform(ctx context.Context, settings Settings) error {
	if err := checkServiceTunnel(ctx, settings); err != nil {
		return err
	}
	if settings.Tun && !windowsTun {
		if problems := tunPreflight(settings); problems != "" {
			return failure(ReasonTunUnavailable, "TUN is unavailable: %s", problems)
		}
		if (settings.KillSwitch != KillSwitchOff && !e.helperGuard()) || network.Status() != "ready" || netmon.DefaultInterface() == nil {
			return failure(ReasonTunUnavailable, "TUN requires a compatible mode, an installed helper and an active network")
		}
	}
	if settings.SystemProxy && !e.sysProxy.Supported() {
		return failure(ReasonSystemProxyUnavailable, "the system proxy is not available in this session")
	}
	return nil
}

// Check contention before asking for rights. The current connection must not own a TUN.
func checkTunAccess(settings Settings) error {
	if settings.Tun && marker.Taken(marker.Tun) {
		return tunTaken()
	}
	if settings.Tun && nativeWindowsTun && !elevated() {
		return failure(ReasonNeedsElevation, "TUN needs administrator rights")
	}
	return nil
}

// Resolve the route, including the secrets check, from one short read transaction.
// Keep its IDs ordered with edits, without holding the store across a login or network operation.
func (e *Engine) readConnectionPlan(ctx context.Context, settings Settings) (*connectionPlan, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	if err := e.checkStartIntent(ctx); err != nil {
		return nil, err
	}
	plan, err := e.loadConnectionPlan(settings)
	if err != nil {
		return nil, err
	}
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if err := e.conn.checkIntent(ctx); err != nil {
		return nil, err
	}
	e.conn.applied.servers = plan.route.ids
	e.conn.applied.endpoints = plan.preset.Endpoints
	return plan, nil
}

func (e *Engine) loadConnectionPlan(settings Settings) (*connectionPlan, error) {
	if settings.Server == "" {
		return nil, failure(ReasonNoServer, "no server is chosen")
	}
	plan := &connectionPlan{settings: settings}
	err := e.db.View(func(tx *profileTx) error {
		records, err := loadEndpoints(tx)
		if err != nil {
			return err
		}
		if err := checkSecrets(settings, records); err != nil {
			return err
		}
		route, found, err := readServerRoute(tx, settings.Server)
		var missing missingLink
		switch {
		case errors.As(err, &missing):
			return failure(ReasonNoServer, "%v", err)
		case err != nil:
			return err
		case !found:
			return failure(ReasonNoServer, "the chosen server is no longer in its subscription")
		}
		preset, found, err := e.presetTx(tx, settings.Preset)
		if err != nil {
			return err
		}
		if !found {
			return failure(ReasonStartFailed, "the preset %q is gone", settings.Preset)
		}
		enabled := enabledEndpoints(records)
		plan.route = route
		plan.preset = withEndpoints(preset, enabled)
		plan.endpoints = make([]profile.Profile, len(enabled))
		for i, endpoint := range enabled {
			plan.endpoints[i] = endpoint.Profile
		}
		return nil
	})
	return plan, err
}

// The caller holds writeMu. Do not spend a code, start a login or claim resources
// until the switch has been accepted. Startup repeats these checks after handoff.
func (e *Engine) checkTunnelSwitch(settings Settings) error {
	if e.KillSwitchState().Error == ReasonKillSwitchReleaseFailed {
		return failure(ReasonKillSwitchReleaseFailed, "system block removal is not confirmed")
	}
	plan, err := e.loadConnectionPlan(settings)
	if err != nil {
		return err
	}
	if err := checkTunAccess(settings); err != nil {
		return err
	}
	return plan.checkSpoof(config.Entry(plan.route.server, plan.route.links))
}

func (plan *connectionPlan) checkSpoof(entry profile.Profile) error {
	if !elevated() && tuningOf(plan.settings).Spoofs(entry, plan.settings.RealityOnXray) {
		return failure(ReasonSpoofNeedsElevation, "a forged TLS handshake needs administrator rights")
	}
	return nil
}

func (e *Engine) prepareNetwork(ctx context.Context, plan *connectionPlan) (uint16, uint16, error) {
	settings := plan.settings
	server := plan.route.server
	entry := config.Entry(server, plan.route.links)
	if err := plan.checkSpoof(entry); err != nil {
		return 0, 0, err
	}
	onXray := config.RunsOnXray(entry, settings.RealityOnXray)
	log.Printf("connection: starting %s on %s, TUN %t, System %t, kill switch %s, IPv6 %t, preset %s, %d endpoints",
		server.Type, coreName(onXray), settings.Tun, settings.SystemProxy, settings.KillSwitch, settings.IPv6, settings.Preset, len(plan.endpoints))
	listen := "127.0.0.1"
	if settings.AllowLAN {
		listen = "0.0.0.0"
	}
	port := e.proxyPort(settings)
	if !portFree(net.JoinHostPort(listen, strconv.Itoa(int(port)))) {
		return 0, 0, portBusy(port)
	}
	systemPort, err := e.systemPortOf(settings)
	if err != nil {
		return 0, 0, err
	}
	e.clearFailure()
	if settings.Tun && nativeWindowsTun && !waitTunGone(ctx, tunGoneTimeout) {
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		return 0, 0, failure(ReasonTunBusy, "Windows still holds the TUN adapter of an earlier start; try again, or restart Windows if it stays")
	}
	if settings.Tun && nativeWindowsTun {
		if removed, err := removeStaleTun(); err != nil {
			log.Printf("connection: the TUN adapter an earlier run left behind could not be removed: %v", err)
		} else if removed {
			log.Print("connection: removed the TUN adapter an earlier run left behind")
		}
	}
	// Recheck after adapter cleanup, which can take seconds. An existing pair of blocks is reused.
	guarded := settings.KillSwitch != KillSwitchOff
	if err := e.checkStartIntent(ctx); err != nil {
		return 0, 0, err
	}
	if guarded && settings.Tun {
		if err = e.armBlock(); err != nil {
			return 0, 0, err
		}
	}
	return port, systemPort, nil
}
