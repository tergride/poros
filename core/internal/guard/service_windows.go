//go:build windows && amd64 && poros_tun_service

package guard

import (
	"errors"
	"unsafe"

	"PorosCore/internal/winipcfg"

	"golang.org/x/sys/windows"
)

// ServiceBlock owns one dynamic WFP session. Its caller holds the signed
// worker image open and supplies the account obtained from the pipe peer.
type ServiceBlock struct {
	local   *LocalBlock
	filters *wfpBackend
}

func ArmWorker(image string, user *windows.SID) (*ServiceBlock, error) {
	id, err := appIDFromFile(image)
	if err != nil {
		return nil, err
	}
	defer fwpmFreeMemory0(unsafe.Pointer(&id))
	app, err := appPermitForUser(id, user)
	if err != nil {
		return nil, err
	}
	active, err := newBackend()
	if err != nil {
		return nil, err
	}
	filters := active.(*wfpBackend)
	events := make(chan Event, 16)
	if _, err = filters.armForApp(&config{AllowLAN: true}, events, app); err != nil {
		return nil, errors.Join(err, filters.Disarm())
	}
	block := &ServiceBlock{local: watchLocalBlock(active, events), filters: filters}
	if err := block.Verify(); err != nil {
		if closeErr := block.Disarm(); closeErr != nil {
			return block, errors.Join(err, closeErr)
		}
		return nil, err
	}
	return block, nil
}

func (b *ServiceBlock) Lost() <-chan struct{} { return b.local.Lost() }

func (b *ServiceBlock) Verify() error {
	if err := b.filters.verify(); err != nil {
		return err
	}
	if err := confirmProviderGone(b.filters.provider); err != errProviderPresent {
		if err == nil {
			return errors.New("the kill switch provider is missing")
		}
		return err
	}
	return nil
}

func (b *ServiceBlock) Disarm() error {
	if err := b.local.Disarm(); err != nil {
		return err
	}
	return confirmProviderGone(b.filters.provider)
}

// Only the service knows which adapter it created. Never grant by name or
// network range, even when Windows leaves an old Wintun alias behind.
func (b *ServiceBlock) SetTunnel(id windows.GUID) error {
	if id == (windows.GUID{}) {
		return b.filters.replaceTuns(nil)
	}
	luid, err := winipcfg.LUIDFromGUID(&id)
	if err != nil {
		return err
	}
	row, err := luid.Interface()
	if err != nil {
		return err
	}
	adapter, err := ownedTunnel(id, luid, row)
	if err != nil {
		return err
	}
	return b.filters.replaceTuns([]tunAdapter{adapter})
}

func ownedTunnel(id windows.GUID, luid winipcfg.LUID, row *winipcfg.MibIfRow2) (tunAdapter, error) {
	if id == (windows.GUID{}) || luid == 0 || row == nil || row.InterfaceGUID != id ||
		row.InterfaceLUID != luid || row.InterfaceIndex == 0 || row.Type != winipcfg.IfTypePropVirtual {
		return tunAdapter{}, errors.New("unexpected service tunnel interface")
	}
	return tunAdapter{luid: uint64(luid), index: row.InterfaceIndex}, nil
}
