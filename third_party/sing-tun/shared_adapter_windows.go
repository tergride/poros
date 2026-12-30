//go:build amd64 && (with_wintun_shared || poros_tun_service)

package tun

import (
	"errors"

	"github.com/sagernet/sing-tun/internal/winipcfg"
	"github.com/sagernet/sing-tun/internal/wintun"
	"golang.org/x/sys/windows"
)

// SharedAdapter owns the interface, but leaves the single ring registration
// to the caller. Configuration must wait until the packet reader is ready.
type SharedAdapter struct {
	native     NativeTun
	ID         windows.GUID
	Driver     uint32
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
	if present, err := sharedInterfacePresent(*id); err != nil || present {
		return nil, errors.Join(err, errors.New("shared adapter identity unavailable"))
	}
	adapter, err := wintun.CreateAdapter(options.Name, TunnelType, id)
	if err != nil {
		return nil, err
	}
	actual, err := winipcfg.LUID(adapter.LUID()).GUID()
	if err != nil || actual == nil || *actual != *id {
		adapter.Close()
		return nil, errors.Join(err, errors.New("unexpected Wintun interface GUID"))
	}
	version, err = wintun.RunningVersion()
	if err := check(version, err, true); err != nil {
		adapter.Close()
		return nil, err
	}
	return &SharedAdapter{native: NativeTun{adapter: adapter, options: options}, ID: *id, Driver: version}, nil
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

func sharedInterfacePresent(id windows.GUID) (bool, error) {
	rows, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.InterfaceGUID == id {
			return true, nil
		}
	}
	return false, nil
}

func (a *SharedAdapter) Present() (bool, error) { return sharedInterfacePresent(a.ID) }

func (a *SharedAdapter) Close() error {
	return a.native.Close()
}
