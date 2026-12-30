//go:build windows && amd64 && (with_wintun_shared || poros_tun_service)

package tun

import (
	"testing"

	"github.com/sagernet/sing-tun/internal/winipcfg"
)

func TestSharedAdapterRetiredRow(t *testing.T) {
	row := winipcfg.MibIfRow2{
		Type: winipcfg.IfTypePropVirtual, AdminStatus: winipcfg.NetIfAdminStatusUp,
		OperStatus: winipcfg.IfOperStatusDown, MediaConnectState: winipcfg.MediaConnectStateUnknown,
	}
	if !disconnectedSharedAdapter(&row) {
		t.Fatal("expected to check whether the device has disappeared")
	}
	for _, change := range []func(*winipcfg.MibIfRow2){
		func(r *winipcfg.MibIfRow2) { r.Type = winipcfg.IfTypeTunnel },
		func(r *winipcfg.MibIfRow2) { r.AdminStatus = winipcfg.NetIfAdminStatusDown },
		func(r *winipcfg.MibIfRow2) { r.OperStatus = winipcfg.IfOperStatusUp },
		func(r *winipcfg.MibIfRow2) { r.MediaConnectState = winipcfg.MediaConnectStateDisconnected },
		func(r *winipcfg.MibIfRow2) { r.MediaConnectState = winipcfg.MediaConnectStateConnected },
	} {
		other := row
		change(&other)
		if disconnectedSharedAdapter(&other) {
			t.Fatal("accepted a conflicting or disabled interface")
		}
	}
}
