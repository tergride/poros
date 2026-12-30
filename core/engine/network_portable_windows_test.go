//go:build windows && (!amd64 || !poros_tun_service)

package engine

import (
	"os"
	"testing"
)

func TestPortableWindowsNetworkCapabilities(t *testing.T) {
	e, _ := openConnectionTest(t)
	if g := NewGuard(os.Getppid(), "", ""); g != nil {
		t.Fatal("portable build offered a native guard")
	}
	info := e.Info()
	if info.TunSupported || info.TunRequiresElevation || info.CanElevate || info.TunStrictRouteSupported ||
		info.NativeGuard || info.HelperGuard || info.NetworkHelper != "" || info.WindowsTunCore != "" {
		t.Fatal("portable build offered TUN or a core elevation")
	}
	for _, action := range []string{"check", "install", "remove"} {
		if _, err := e.networkHelper(t.Context(), NetworkAction{Action: action}); reason(err) != ReasonTunUnavailable {
			t.Fatalf("unavailable helper accepted %s: %v", action, err)
		}
	}
	e.sysProxy = &pendingStopProxy{}
	for _, system := range []bool{false, true} {
		s := DefaultSettings()
		s.SystemProxy = system
		if err := e.checkPlatform(t.Context(), s); err != nil {
			t.Fatalf("ordinary connection unavailable with System=%t: %v", system, err)
		}
	}
}
