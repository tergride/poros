package engine

import (
	"context"
	"errors"
	"log"
	"maps"
	"net/netip"
	"runtime"
	"slices"

	"PorosCore/config"
	"PorosCore/internal/netmon"
	"PorosCore/profile"
)

type connectionConfig struct {
	input         config.Input
	xray, singBox []byte
}

func (plan *connectionPlan) pfGuarded() bool {
	return runtime.GOOS == "darwin" && plan.settings.Tun && plan.settings.KillSwitch != KillSwitchOff
}

func (e *Engine) buildConnection(ctx context.Context, plan *connectionPlan, port, systemPort uint16, logins f5Logins) (*connectionConfig, error) {
	settings := plan.settings
	// fillOTP replaces profiles in place. Keep codes out of the plan and spend
	// HOTP only after the other prerequisites of this start have succeeded.
	server := []profile.Profile{plan.route.server}
	links, endpoints := slices.Clone(plan.route.links), slices.Clone(plan.endpoints)
	if err := e.fillOTP(ctx, server, links, endpoints); err != nil {
		return nil, err
	}
	in := config.Input{
		Server:        server[0],
		Links:         links,
		Preset:        withDefaultDNS(plan.preset, settings),
		DNS:           dnsOf(settings),
		WARP:          warpOf(settings),
		Endpoints:     endpoints,
		Tun:           settings.Tun,
		TunOptions:    tunOf(settings),
		AllowLAN:      settings.AllowLAN,
		Auth:          proxyAuthOf(settings),
		SystemPort:    systemPort,
		DisableIPv6:   !settings.IPv6,
		MixedPort:     port,
		RealityOnXray: settings.RealityOnXray,
		LogLevel:      singBoxLogLevel(settings.DebugLog),
		FindProcess:   settings.Stats,
		Tuning:        tuningOf(settings),
		NTP:           ntpOf(settings),
	}
	if plan.withoutSpoof {
		in.Tuning = in.Tuning.WithoutSpoof()
	}
	if settings.KillSwitch != KillSwitchOff && settings.Tun && !windowsTun {
		// Subnets routed around the TUN lose Poros's socket credentials.
		// Let the preset route them through its direct outbound instead.
		in.TunOptions.Routing = false
	}
	if err := e.prepareConnectionDialers(ctx, plan, &in); err != nil {
		return nil, err
	}
	configs, err := config.Build(in)
	var locked *config.KeyPasswordError
	if errors.As(err, &locked) {
		return nil, failure(ReasonKeyPassword, "%s: %v", locked.Server, locked.Err)
	}
	if errors.Is(err, profile.ErrUnsupported) {
		return nil, failure(ReasonServerUnsupported, "%v", err)
	}
	if err != nil {
		return nil, failure(ReasonStartFailed, "%v", err)
	}
	if err := logins.apply(&configs.SingBox); err != nil {
		return nil, err
	}
	singBox, err := configs.SingBoxJSON()
	if err != nil {
		return nil, err
	}
	return &connectionConfig{input: in, xray: configs.Xray, singBox: singBox}, nil
}

// Resolve each engine's transport addresses before the TUN changes the system DNS.
func (e *Engine) prepareConnectionDialers(ctx context.Context, plan *connectionPlan, in *config.Input) error {
	entry := config.Entry(plan.route.server, plan.route.links)
	pfGuarded := plan.pfGuarded()
	if config.RunsOnXray(entry, in.RealityOnXray) {
		bridge, err := newBridge()
		if err != nil {
			return err
		}
		in.Bridge = bridge
		// Without TUN, Xray follows the system routes.
		if iface := netmon.DefaultInterface(); iface != nil && in.Tun {
			in.Interface = iface.Name
		}
		resolveCtx, cancel := context.WithTimeout(ctx, resolveTimeout)
		in.Resolved, err = resolveHosts(resolveCtx, e.systemResolver(), config.XrayHosts(entry, in.RealityOnXray), in.DisableIPv6, pfGuarded)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return failure(ReasonStartFailed, "%v", err)
		}
	}
	if !in.Tun {
		return nil
	}
	// sing-box dials through the physical adapter. Fake addresses from another
	// client's DNS would only work through that client's TUN.
	resolveCtx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	hosts := config.ServerHosts(entry, in.Endpoints, in.RealityOnXray)
	var pinned map[string]netip.Addr
	var err error
	if (runtime.GOOS == "linux" && plan.settings.DNSDirect == "") || pfGuarded {
		// Once resolved sends all queries to the TUN, repeated bootstrap
		// lookups would expose the server name on the physical link.
		pinned, err = resolveHosts(resolveCtx, e.systemResolver(), hosts, in.DisableIPv6, pfGuarded)
	} else {
		pinned = pastFakes(resolveCtx, e.systemResolver(), hosts, in.DisableIPv6)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return failure(ReasonStartFailed, "%v", err)
	}
	if len(pinned) > 0 {
		log.Printf("connection: pinned %d server addresses before TUN startup", len(pinned))
		if in.Resolved == nil {
			in.Resolved = pinned
		} else {
			maps.Copy(in.Resolved, pinned)
		}
	}
	return nil
}
