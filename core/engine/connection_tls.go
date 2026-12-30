package engine

import (
	"runtime"

	"PorosCore/config"
)

func spoofUnavailable() error {
	return failure(ReasonSpoofUnavailable, "this connection needs confirmation to proceed without TLS spoofing")
}

func needsTLSConsent(s Settings, route serverRoute) bool {
	return (runtime.GOOS == "windows" || !elevated()) &&
		tuningOf(s).Spoofs(config.Entry(route.server, route.links), s.RealityOnXray)
}

func (e *Engine) needsTLSConsent() (bool, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	s, err := e.Settings()
	if err != nil {
		return false, err
	}
	return e.routeNeedsTLSConsent(s), nil
}

// An invalid route is reported by the normal startup checks. No login or
// network change is needed to tell whether this route requires a prompt.
func (e *Engine) routeNeedsTLSConsent(settings Settings) bool {
	if settings.Server == "" {
		return false
	}
	route, found, err := e.serverWithLinks(settings.Server)
	return err == nil && found && needsTLSConsent(settings, route)
}
