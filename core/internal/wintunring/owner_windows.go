//go:build windows && amd64

package wintunring

import (
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Private Wintun 0.14 ring ABI. Only the service opens the device.
// Keep sizes relative to the data field, not the rounded section size.
const registerRings = 51820<<16 | 3<<14 | 0x970<<2
const DriverVersion uint32 = 14

// Only an explicit "not loaded" before adapter creation allows a cold start.
// The DLL can load a driver during creation, so the second probe is mandatory.
func CheckDriver(version uint32, err error, created bool) error {
	if !created && version == 0 && err == windows.ERROR_FILE_NOT_FOUND {
		return nil
	}
	if err != nil {
		return fmt.Errorf("query Wintun driver: %w", err)
	}
	if version != DriverVersion {
		return fmt.Errorf("unsupported Wintun driver %d.%d", version>>16, version&65535)
	}
	return nil
}

type descriptor struct {
	size    uint32
	address uintptr
	event   windows.Handle
}

type Owner struct {
	mu      sync.Mutex
	m       mapping
	device  windows.Handle
	granted bool
}

func Register(id windows.GUID, driver uint32) (*Owner, error) {
	if unsafe.Sizeof(descriptor{}) != 24 || driver != DriverVersion || id == (windows.GUID{}) || !windows.GetCurrentProcessToken().IsElevated() {
		return nil, fmt.Errorf("unsupported ring owner or driver %#x", driver)
	}
	class, err := windows.GUIDFromString("{CAC88484-7515-4C03-82E6-71A87ABAC361}")
	if err != nil {
		return nil, err
	}
	paths, err := windows.CM_Get_Device_Interface_List(`SWD\Wintun\`+id.String(), &class, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if err != nil || len(paths) != 1 {
		return nil, fmt.Errorf("resolve new Wintun adapter (%d paths): %v", len(paths), err)
	}
	path, err := windows.UTF16PtrFromString(paths[0])
	if err != nil {
		return nil, err
	}
	o := new(Owner)
	if err := o.m.create(); err != nil {
		return nil, errors.Join(err, o.m.close())
	}
	o.device, err = windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open Wintun device: %w", err), o.m.close())
	}
	const size = uint32(unsafe.Sizeof(ring{}))
	in := [2]descriptor{
		{size, uintptr(unsafe.Pointer(&o.m.view.fromDriver)), o.m.handles[readable]},
		{size, uintptr(unsafe.Pointer(&o.m.view.toDriver)), o.m.handles[published]},
	}
	var returned uint32
	if err := windows.DeviceIoControl(o.device, registerRings, (*byte)(unsafe.Pointer(&in)), uint32(unsafe.Sizeof(in)), nil, 0, &returned, nil); err != nil {
		return nil, errors.Join(fmt.Errorf("register Wintun rings: %w", err), windows.CloseHandle(o.device), o.m.close())
	}
	return o, nil
}

// The caller binds the recipient to the control pipe and pins the process.
// The same buffers must never be granted again, even on a partial failure.
func (o *Owner) Grant(recipient interface{ WithHandle(func(uintptr)) error }) (Grant, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if recipient == nil || o.granted || o.device == 0 {
		return Grant{}, errors.New("ring grant expired")
	}
	o.granted = true
	var g Grant
	var duplicateErr error
	err := recipient.WithHandle(func(value uintptr) {
		rights := [objectCount]uint32{windows.FILE_MAP_READ | windows.FILE_MAP_WRITE, windows.SYNCHRONIZE, windows.EVENT_MODIFY_STATE}
		for i, access := range rights {
			var dst windows.Handle
			duplicateErr = windows.DuplicateHandle(windows.CurrentProcess(), o.m.handles[i], windows.Handle(value), &dst, access, false, 0)
			if duplicateErr != nil {
				return
			}
			g[i] = uint64(dst)
		}
	})
	if err != nil || duplicateErr != nil {
		return Grant{}, errors.Join(err, duplicateErr)
	}
	if g[memory] == 0 || g[readable] == 0 || g[published] == 0 {
		return Grant{}, errors.New("incomplete Wintun grant")
	}
	return g, nil
}

// Closing the only device handle detaches the buffers even if the worker
// still has a mapped view. Check both driver-owned end markers before unmap.
func (o *Owner) Close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.device == 0 {
		return nil
	}
	err := windows.CloseHandle(o.device)
	o.device = 0
	deadline := time.Now().Add(2 * time.Second)
	for err == nil && !o.m.view.revoked() {
		if time.Now().After(deadline) {
			err = errors.New("Wintun did not mark both rings closed")
			break
		}
		time.Sleep(time.Millisecond)
	}
	return errors.Join(err, o.m.close())
}
