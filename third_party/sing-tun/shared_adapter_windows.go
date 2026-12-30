//go:build amd64 && (with_wintun_shared || poros_tun_service)

package tun

import (
	"errors"
	"strings"

	"github.com/sagernet/sing-tun/internal/winipcfg"
	"github.com/sagernet/sing-tun/internal/wintun"
	"golang.org/x/sys/windows"
)

var ErrSharedAdapterPresent = errors.New("shared adapter identity unavailable")

// SharedAdapter owns the interface, but leaves the single ring registration
// to the caller. Configuration must wait until the packet reader is ready.
type SharedAdapter struct {
	native     NativeTun
	ID         windows.GUID
	Driver     uint32
	luid       winipcfg.LUID
	configured bool
}

func CreateSharedAdapter(options Options, check func(version uint32, err error, created bool) error) (*SharedAdapter, error) {
	if check == nil || options.Name == "" || options.FileDescriptor != 0 || options.EXP_ExternalConfiguration ||
		(options.AutoRoute && options.InterfaceMonitor == nil) || (options.StrictRoute && !options.AutoRoute) {
		return nil, errors.New("invalid shared adapter options")
	}
	version, err := wintun.RunningVersion()
	if err := check(version, err, false); err != nil {
		return nil, err
	}
	id := generateGUIDByDeviceName(options.Name)
	if present, err := sharedInterfacePresent(*id, options.Name, 0); err != nil {
		return nil, err
	} else if present {
		return nil, ErrSharedAdapterPresent
	}
	adapter, err := wintun.CreateAdapter(options.Name, TunnelType, id)
	if err != nil {
		return nil, err
	}
	luid := winipcfg.LUID(adapter.LUID())
	actual, err := luid.GUID()
	if err != nil || luid == 0 || actual == nil || *actual != *id {
		adapter.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("unexpected Wintun interface GUID")
	}
	version, err = wintun.RunningVersion()
	if err := check(version, err, true); err != nil {
		adapter.Close()
		return nil, err
	}
	return &SharedAdapter{native: NativeTun{adapter: adapter, options: options}, ID: *id, Driver: version, luid: luid}, nil
}

// A remote packet reader must never inherit the owner's process-wide permit.
func (a *SharedAdapter) Configure(permit func(uintptr, windows.GUID) error) error {
	strict := a.native.options.StrictRoute
	if a.configured || strict != (permit != nil) {
		return errors.New("invalid shared adapter activation")
	}
	a.configured = true
	if err := a.native.configure(nil); err != nil {
		return err
	}
	called := false
	if err := a.native.start(func(engine uintptr, layer windows.GUID) error {
		if !strict {
			return errors.New("unexpected strict routing")
		}
		called = true
		return permit(engine, layer)
	}); err != nil {
		return err
	}
	if strict && !called {
		return errors.New("strict routing unavailable")
	}
	return nil
}

func disconnectedSharedAdapter(row *winipcfg.MibIfRow2, owner winipcfg.LUID) bool {
	if row.InterfaceLUID == 0 || (owner != 0 && row.InterfaceLUID != owner) ||
		row.Type != winipcfg.IfTypePropVirtual || row.MediaConnectState != winipcfg.MediaConnectStateUnknown {
		return false
	}
	// A process crash and a power cut leave different IP Helper rows.
	switch row.OperStatus {
	case winipcfg.IfOperStatusDown:
		return row.AdminStatus == winipcfg.NetIfAdminStatusUp
	case winipcfg.IfOperStatusNotPresent:
		return row.AdminStatus == winipcfg.NetIfAdminStatusDown
	}
	return false
}

// A disabled adapter can lack a live interface and still have a PnP device.
func sharedDevicePresent(instance string) (bool, error) {
	class, err := windows.GUIDFromString("{4D36E972-E325-11CE-BFC1-08002BE10318}")
	if err != nil {
		return true, err
	}
	devices, err := windows.SetupDiGetClassDevsEx(&class, "SWD", 0, windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return true, err
	}
	defer devices.Close()
	for i := 0; ; i++ {
		device, err := devices.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			return false, nil
		}
		if err != nil {
			return true, err
		}
		id, err := devices.DeviceInstanceID(device)
		if err != nil || strings.EqualFold(id, instance) {
			return true, err
		}
	}
}

func sharedIPInUse(luid winipcfg.LUID, addresses []winipcfg.MibUnicastIPAddressRow, routes []winipcfg.MibIPforwardRow2) bool {
	for _, a := range addresses {
		if a.InterfaceLUID == luid {
			return true
		}
	}
	for _, r := range routes {
		if r.InterfaceLUID == luid {
			return true
		}
	}
	return false
}

func sharedInterfacePresent(id windows.GUID, name string, owner winipcfg.LUID) (bool, error) {
	rows, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.InterfaceGUID != id {
			continue
		}
		// Windows can retain a disconnected IP Helper row after Wintun
		// disappears. Never remove the row or open a replacement by name.
		if name == "" || row.Alias() != name || !disconnectedSharedAdapter(&row, owner) {
			return true, nil
		}
		class, err := windows.GUIDFromString("{CAC88484-7515-4C03-82E6-71A87ABAC361}")
		if err != nil {
			return true, err
		}
		instance := `SWD\Wintun\` + id.String()
		if present, err := sharedDevicePresent(instance); err != nil || present {
			return true, err
		}
		_, err = windows.CM_Get_Device_Interface_List(instance, &class, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
		if !errors.Is(err, windows.ERROR_NO_SUCH_DEVICE_INTERFACE) {
			return true, err
		}
		addresses, err := winipcfg.GetUnicastIPAddressTable(windows.AF_UNSPEC)
		if err != nil {
			return true, err
		}
		routes, err := winipcfg.GetIPForwardTable2(windows.AF_UNSPEC)
		if err != nil {
			return true, err
		}
		if sharedIPInUse(row.InterfaceLUID, addresses, routes) {
			return true, nil
		}
	}
	return false, nil
}

func (a *SharedAdapter) Present() (bool, error) {
	return sharedInterfacePresent(a.ID, a.native.options.Name, a.luid)
}

func (a *SharedAdapter) Close() error {
	return a.native.Close()
}
