//go:build (linux && !android) || (darwin && !ios)

package engine

import (
	"testing"

	"PorosCore/internal/sysproxy"
)

func TestUnavailableDesktopModes(t *testing.T) {
	e, states := openConnectionTest(t)
	// No desktop session. A stored request must not silently become a local-only connection.
	e.sysProxy = &sysproxy.Proxy{}
	if info := e.Info(); info.CanElevate || info.TunSupported || info.SystemProxySupported {
		t.Fatal("unexpected capabilities without a network helper or proxy backend")
	}
	settings, err := e.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.SystemProxy = true
	settings.KillSwitch = KillSwitchOff
	for _, reason := range []string{ReasonTunUnavailable, ReasonSystemProxyUnavailable} {
		settings.Tun = reason == ReasonTunUnavailable
		if _, err := e.SetSettings(settings); err != nil {
			t.Fatal(err)
		}
		e.StartConnection()
		if got := waitState(t, states); got.State != ConnectionIdle || got.Error != reason {
			t.Fatalf("want idle with %s, got %+v", reason, got)
		}
		after, err := e.Settings()
		if err != nil || after.Tun != settings.Tun || !after.SystemProxy {
			t.Fatalf("saved modes changed after failed start: %v", err)
		}
	}
}
