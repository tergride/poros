//go:build windows && amd64

package wintunring

import (
	"errors"
	"reflect"
	"unsafe"

	"golang.org/x/sys/windows"
)

const mappingSize = unsafe.Sizeof(pair{})

const (
	memory = iota
	readable
	published
	objectCount
)

// Grant names objects in the target process, never the adapter or device.
// Both rings require writable counters. The events remain directional.
type Grant [objectCount]uint64

type mapping struct {
	handles [objectCount]windows.Handle
	view    *pair
}

func (m *mapping) open() error {
	address, err := windows.MapViewOfFile(m.handles[memory], windows.FILE_MAP_READ|windows.FILE_MAP_WRITE, 0, 0, mappingSize)
	if err != nil {
		return err
	}
	// The OS owns this view until unmap, independently of the Go heap.
	var pairs []pair
	h := (*reflect.SliceHeader)(unsafe.Pointer(&pairs))
	h.Data, h.Len, h.Cap = address, 1, 1
	m.view = &pairs[0]
	return nil
}

func (m *mapping) close() error {
	var err error
	if m.view != nil {
		err = windows.UnmapViewOfFile(uintptr(unsafe.Pointer(m.view)))
		m.view = nil
	}
	for i, h := range m.handles {
		if h != 0 && h != windows.InvalidHandle {
			err = errors.Join(err, windows.CloseHandle(h))
			m.handles[i] = 0
		}
	}
	return err
}

func (m *mapping) create() error {
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;;GA;;;SY)(A;;GA;;;BA)")
	if err != nil {
		return err
	}
	attr := windows.SecurityAttributes{SecurityDescriptor: sd}
	attr.Length = uint32(unsafe.Sizeof(attr))
	m.handles[memory], err = windows.CreateFileMapping(windows.InvalidHandle, &attr, windows.PAGE_READWRITE, 0, uint32(mappingSize), nil)
	if err != nil {
		return err
	}
	for _, i := range []int{readable, published} {
		m.handles[i], err = windows.CreateEvent(&attr, 0, 0, nil)
		if err != nil {
			return err
		}
	}
	return m.open()
}

func (m *mapping) accept(g Grant) error {
	var handles [objectCount]windows.Handle
	for i, value := range g {
		h := windows.Handle(value)
		if h == 0 || h == windows.InvalidHandle || uint64(h) != value {
			return errors.New("invalid ring grant")
		}
		for _, other := range handles[:i] {
			if h == other {
				return errors.New("duplicate ring handle")
			}
		}
		handles[i] = h
	}
	m.handles = handles
	if err := windows.SetEvent(handles[readable]); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return errors.New("readable event is not wait-only")
	}
	if _, err := windows.WaitForSingleObject(handles[published], 0); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return errors.New("publish event is not signal-only")
	}
	return m.open()
}
