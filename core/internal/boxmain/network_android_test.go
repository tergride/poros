package boxmain

import (
	"testing"

	"github.com/sagernet/sing/common/control"
)

func TestAndroidNetworkHandover(t *testing.T) {
	platform := androidVPN{network: &AndroidNetwork{}}
	monitor := platform.CreateDefaultInterfaceMonitor(nil)
	if monitor == nil || monitor.DefaultInterface() != nil {
		t.Fatal("expected an offline monitor before the first link")
	}
	calls := 0
	listener := monitor.RegisterCallback(func(iif *control.Interface, _ int) {
		calls++
		if monitor.DefaultInterface() != iif {
			t.Fatal("stale network during callback")
		}
	})
	platform.network.Update("wlan0", 2, 1500)
	wifi := monitor.DefaultInterface()
	platform.network.Update("rmnet0", 3, 1400)
	mobile := monitor.DefaultInterface()
	if wifi == nil || mobile == nil || wifi.Index != 2 || mobile.Index != 3 || mobile.MTU != 1400 {
		t.Fatal("handover did not publish independent snapshots")
	}
	platform.network.Update("", 0, 0)
	if monitor.DefaultInterface() != nil || calls != 3 {
		t.Fatal("missing disconnect")
	}
	monitor.UnregisterCallback(listener)
	platform.network.Update("wlan0", 2, 1500)
	if calls != 3 {
		t.Fatal("stale network observer")
	}
}
