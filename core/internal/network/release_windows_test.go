//go:build windows && amd64 && poros_tun_service

package network

import (
	"testing"

	"PorosCore/internal/winipcfg"

	"golang.org/x/sys/windows"
)

func TestRetiredServiceAdapter(t *testing.T) {
	a := adapterIdentity{id: windows.GUID{Data1: 1}, luid: 17}
	if !a.retired(nil, nil, nil) {
		t.Fatal("an absent interface with no IP state should be retired")
	}
	for _, row := range []winipcfg.MibIfRow2{
		{InterfaceGUID: a.id, InterfaceLUID: a.luid, OperStatus: winipcfg.IfOperStatusUp},
		{InterfaceGUID: a.id, InterfaceLUID: 21},
		{InterfaceGUID: windows.GUID{Data1: 2}, InterfaceLUID: a.luid},
	} {
		if a.retired([]winipcfg.MibIfRow2{row}, nil, nil) {
			t.Fatal("live or replaced adapter accepted")
		}
	}
	address := winipcfg.MibUnicastIPAddressRow{InterfaceLUID: a.luid}
	route := winipcfg.MibIPforwardRow2{InterfaceLUID: a.luid}
	if a.retired(nil, []winipcfg.MibUnicastIPAddressRow{address}, nil) ||
		a.retired(nil, nil, []winipcfg.MibIPforwardRow2{route}) {
		t.Fatal("retained IP state accepted after the interface disappeared")
	}
}
