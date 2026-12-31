//go:build windows && amd64 && poros_tun_service

package network

import (
	"context"
	"errors"
	"strings"

	"PorosCore/internal/winipcfg"

	"golang.org/x/sys/windows"
)

type adapterIdentity struct {
	id   windows.GUID
	luid winipcfg.LUID
}

func (a adapterIdentity) valid() bool {
	return a.id != (windows.GUID{}) && a.luid != 0
}

func activeAdapter() adapterIdentity {
	rows, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err == nil {
		for i := range rows {
			r := &rows[i]
			if r.Alias() == InterfaceName && r.Type == winipcfg.IfTypePropVirtual && r.OperStatus == winipcfg.IfOperStatusUp {
				return adapterIdentity{id: r.InterfaceGUID, luid: r.InterfaceLUID}
			}
		}
	}
	return adapterIdentity{}
}

type lostRelease struct {
	cause   error
	adapter adapterIdentity
}

func (l *lostRelease) Error() string { return l.cause.Error() }
func (l *lostRelease) Unwrap() error { return l.cause }

// A restarted service has no record of the old lease. Require both a fresh
// authenticated idle reply and independent evidence from Windows.
func (l *lostRelease) ConfirmRelease(ctx context.Context) error {
	if !l.adapter.valid() {
		return ErrCleanup
	}
	if err := CheckService(ctx); err != nil {
		return err
	}
	return l.adapter.confirmGone()
}

func (a adapterIdentity) confirmGone() error {
	instance := `SWD\Wintun\` + a.id.String()
	class, err := windows.GUIDFromString("{4D36E972-E325-11CE-BFC1-08002BE10318}")
	if err != nil {
		return err
	}
	devices, err := windows.SetupDiGetClassDevsEx(&class, "SWD", 0, windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return err
	}
	defer devices.Close()
	for i := 0; ; i++ {
		device, err := devices.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			break
		}
		if err != nil {
			return err
		}
		id, err := devices.DeviceInstanceID(device)
		if err != nil || strings.EqualFold(id, instance) {
			return ErrCleanup
		}
	}
	class, err = windows.GUIDFromString("{CAC88484-7515-4C03-82E6-71A87ABAC361}")
	if err != nil {
		return err
	}
	_, err = windows.CM_Get_Device_Interface_List(instance, &class, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if !errors.Is(err, windows.ERROR_NO_SUCH_DEVICE_INTERFACE) {
		return ErrCleanup
	}
	rows, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err != nil {
		return err
	}
	addresses, err := winipcfg.GetUnicastIPAddressTable(windows.AF_UNSPEC)
	if err != nil {
		return err
	}
	routes, err := winipcfg.GetIPForwardTable2(windows.AF_UNSPEC)
	if err != nil {
		return err
	}
	if !a.retired(rows, addresses, routes) {
		return ErrCleanup
	}
	return nil
}

// IP Helper can retain the disconnected row after the device disappears.
// Neither a replacement with the same GUID nor a retained route is safe.
func (a adapterIdentity) retired(rows []winipcfg.MibIfRow2, addresses []winipcfg.MibUnicastIPAddressRow, routes []winipcfg.MibIPforwardRow2) bool {
	for i := range rows {
		r := &rows[i]
		if r.InterfaceGUID != a.id && r.InterfaceLUID != a.luid {
			continue
		}
		if r.InterfaceGUID != a.id || r.InterfaceLUID != a.luid || r.Alias() != InterfaceName ||
			r.Type != winipcfg.IfTypePropVirtual || r.MediaConnectState != winipcfg.MediaConnectStateUnknown ||
			r.OperStatus != winipcfg.IfOperStatusDown || r.AdminStatus != winipcfg.NetIfAdminStatusUp {
			return false
		}
	}
	for _, address := range addresses {
		if address.InterfaceLUID == a.luid {
			return false
		}
	}
	for _, route := range routes {
		if route.InterfaceLUID == a.luid {
			return false
		}
	}
	return true
}
