//go:build windows && amd64

package wintunring

import (
	"errors"
	"io"
	"net"
	"sync"

	"golang.org/x/sys/windows"
)

// Device owns only the worker's view, never the handle used to register it.
type Device struct {
	m      mapping
	mu     sync.Mutex
	closed bool
	done   chan struct{}
	result sync.Once
	err    error
}

func Accept(grant Grant) (*Device, error) {
	if windows.GetCurrentProcessToken().IsElevated() {
		return nil, errors.New("expected restricted ring worker")
	}
	d := &Device{done: make(chan struct{})}
	if err := d.m.accept(grant); err != nil {
		return nil, errors.Join(err, d.m.close())
	}
	return d, nil
}

func (d *Device) ReadFrames(dst []byte, lengths []uint32) (int, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, true, io.ErrClosedPipe
	}
	for i := range lengths {
		n, err := d.m.view.fromDriver.read(dst)
		if err == io.ErrShortBuffer && i > 0 {
			return i, false, nil
		}
		if err != nil {
			if err != io.ErrShortBuffer {
				d.stop(err)
			}
			return i, true, err
		}
		if n == 0 {
			return i, true, nil
		}
		lengths[i] = uint32(n)
		dst = dst[n:]
	}
	return len(lengths), false, nil
}

// The native event loop already waits on this event. Do not start a
// second listener, which could consume its auto-reset notifications.
func (d *Device) ReadWaitHandle() windows.Handle {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.m.handles[readable]
}

func (d *Device) ReadInto(dst []byte) (int, error) {
	var sizes [1]uint32
	_, _, err := d.ReadFrames(dst, sizes[:])
	return int(sizes[0]), err
}

func (d *Device) WriteGather(frame [][]byte) error {
	n, err := d.WriteFrames([]net.Buffers{frame})
	if n == 0 && err == nil {
		return windows.ERROR_BUFFER_OVERFLOW
	}
	return err
}

func (d *Device) WriteFrames(frames []net.Buffers) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, io.ErrClosedPipe
	}
	r := &d.m.view.toDriver
	written := 0
	var err error
	for _, segments := range frames {
		var ok bool
		ok, err = r.write(segments)
		if err != nil {
			break
		}
		if !ok {
			break
		}
		written++
	}
	// A lone reply can remain queued if we skip the wakeup based on
	// alertable. Signal every nonempty batch, even after a partial write.
	if written > 0 {
		err = errors.Join(err, windows.SetEvent(d.m.handles[published]))
	}
	if err != nil {
		d.stop(err)
	}
	return written, err
}

func (d *Device) stop(err error) {
	d.result.Do(func() {
		if err != io.EOF {
			d.err = err
		}
		close(d.done)
	})
}

func (d *Device) Revoked() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.closed && d.m.view.revoked()
}

func (d *Device) Done() <-chan struct{} { return d.done }

func (d *Device) Err() error {
	select {
	case <-d.done:
		return d.err
	default:
		return nil
	}
}

func (d *Device) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	d.stop(nil)
	return d.m.close()
}
