//go:build windows && amd64 && (with_wintun_shared || poros_tun_service)

package tun

import (
	"testing"

	"github.com/sagernet/sing-tun/internal/winipcfg"
)

func TestSharedAdapterRetainedNetworkState(t *testing.T) {
	addresses := []winipcfg.MibUnicastIPAddressRow{{InterfaceLUID: 41}, {InterfaceLUID: 42}}
	routes := []winipcfg.MibIPforwardRow2{{InterfaceLUID: 40}, {InterfaceLUID: 43}}
	if !sharedIPInUse(42, addresses, routes) || !sharedIPInUse(43, addresses, routes) {
		t.Fatal("address or route of a retired adapter still present")
	}
	if sharedIPInUse(44, addresses, routes) || sharedIPInUse(44, nil, nil) {
		t.Fatal("unrelated network state blocks a new adapter")
	}
}

func TestSharedAdapterRetiredRow(t *testing.T) {
	row := winipcfg.MibIfRow2{
		InterfaceLUID: 42, Type: winipcfg.IfTypePropVirtual, AdminStatus: winipcfg.NetIfAdminStatusUp,
		OperStatus: winipcfg.IfOperStatusDown, MediaConnectState: winipcfg.MediaConnectStateUnknown,
	}
	if !disconnectedSharedAdapter(&row, 0) || !disconnectedSharedAdapter(&row, 42) || disconnectedSharedAdapter(&row, 43) {
		t.Fatal("expected to check whether the device has disappeared")
	}
	cold := row
	cold.AdminStatus = winipcfg.NetIfAdminStatusDown
	cold.OperStatus = winipcfg.IfOperStatusNotPresent
	if !disconnectedSharedAdapter(&cold, 0) || !disconnectedSharedAdapter(&cold, 42) || disconnectedSharedAdapter(&cold, 43) {
		t.Fatal("expected to check the absent device left by a power cut")
	}
	cold.AdminStatus = winipcfg.NetIfAdminStatusUp
	if disconnectedSharedAdapter(&cold, 42) {
		t.Fatal("accepted inconsistent state after a power cut")
	}
	for _, change := range []func(*winipcfg.MibIfRow2){
		func(r *winipcfg.MibIfRow2) { r.InterfaceLUID = 0 },
		func(r *winipcfg.MibIfRow2) { r.Type = winipcfg.IfTypeTunnel },
		func(r *winipcfg.MibIfRow2) { r.AdminStatus = winipcfg.NetIfAdminStatusDown },
		func(r *winipcfg.MibIfRow2) { r.OperStatus = winipcfg.IfOperStatusUp },
		func(r *winipcfg.MibIfRow2) { r.MediaConnectState = winipcfg.MediaConnectStateDisconnected },
		func(r *winipcfg.MibIfRow2) { r.MediaConnectState = winipcfg.MediaConnectStateConnected },
	} {
		other := row
		change(&other)
		if disconnectedSharedAdapter(&other, 42) {
			t.Fatal("accepted a conflicting or disabled interface")
		}
	}
}
