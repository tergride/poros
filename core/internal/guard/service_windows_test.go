//go:build windows && amd64 && poros_tun_service

package guard

import (
	"testing"

	"PorosCore/internal/winipcfg"
	"golang.org/x/sys/windows"
)

func TestServiceTunnelMatchesTheCreatedAdapter(t *testing.T) {
	id := windows.GUID{Data1: 1}
	const luid winipcfg.LUID = 1<<42 + 7
	row := winipcfg.MibIfRow2{InterfaceGUID: id, InterfaceLUID: luid, InterfaceIndex: 9, Type: winipcfg.IfTypePropVirtual}
	if got, err := ownedTunnel(id, luid, &row); err != nil || got != (tunAdapter{uint64(luid), 9}) {
		t.Fatalf("adapter = %+v, %v", got, err)
	}
	for _, change := range []func(*winipcfg.MibIfRow2){
		func(r *winipcfg.MibIfRow2) { r.InterfaceGUID.Data1++ },
		func(r *winipcfg.MibIfRow2) { r.InterfaceLUID++ },
		func(r *winipcfg.MibIfRow2) { r.InterfaceIndex = 0 },
		func(r *winipcfg.MibIfRow2) { r.Type = winipcfg.IfTypeEthernetCSMACD },
	} {
		other := row
		change(&other)
		if _, err := ownedTunnel(id, luid, &other); err == nil {
			t.Fatal("unexpected interface admitted")
		}
	}
}

func TestServiceTunnelCannotUpdateAClosedBlock(t *testing.T) {
	b := &ServiceBlock{filters: &wfpBackend{}}
	if err := b.SetTunnel(windows.GUID{}); err == nil {
		t.Fatal("closed block acknowledged removal")
	}
}
