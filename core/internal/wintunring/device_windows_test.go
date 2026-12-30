//go:build windows && amd64

package wintunring

import (
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDriverCompatibility(t *testing.T) {
	for _, trial := range []struct {
		version       uint32
		err           error
		before, after bool
	}{
		{0, windows.ERROR_FILE_NOT_FOUND, true, false},
		{0, windows.ERROR_ACCESS_DENIED, false, false},
		{0, nil, false, false},
		{13, nil, false, false},
		{14, nil, true, true},
		{14, windows.ERROR_FILE_NOT_FOUND, false, false},
		{15, nil, false, false},
		{1<<16 | 14, nil, false, false},
	} {
		for _, created := range []bool{false, true} {
			want := trial.before
			if created {
				want = trial.after
			}
			if err := CheckDriver(trial.version, trial.err, created); (err == nil) != want {
				t.Errorf("version=%d error=%v created=%v allowed=%t: %v", trial.version, trial.err, created, want, err)
			}
		}
	}
}

// Use anonymous process-local memory and events only. No driver or adapter.
func TestBatchAndRevocation(t *testing.T) {
	d := &Device{done: make(chan struct{})}
	defer func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	}()
	var err error
	d.m.handles[memory], err = windows.CreateFileMapping(windows.InvalidHandle, nil, windows.PAGE_READWRITE, 0, uint32(mappingSize), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.m.open(); err != nil {
		t.Fatal(err)
	}
	for _, h := range []*windows.Handle{&d.m.handles[readable], &d.m.handles[published]} {
		*h, err = windows.CreateEvent(nil, 0, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	input, output := &d.m.view.fromDriver, &d.m.view.toDriver
	batch := []net.Buffers{{{1, 2}, {3}}, {{4}}}
	for _, frame := range batch {
		if ok, err := input.write(frame); !ok || err != nil {
			t.Fatal(err)
		}
	}
	if err := windows.SetEvent(d.m.handles[readable]); err != nil {
		t.Fatal(err)
	}
	if i, err := windows.WaitForSingleObject(d.ReadWaitHandle(), 0); err != nil || i != windows.WAIT_OBJECT_0 {
		t.Fatal("missing receive event")
	}
	var sizes [2]uint32
	if count, drained, err := d.ReadFrames(make([]byte, 3), sizes[:]); count != 1 || drained || sizes[0] != 3 || err != nil {
		t.Fatalf("short batch: %d %v %v", count, drained, err)
	}
	if count, drained, err := d.ReadFrames(make([]byte, 3), sizes[:]); count != 1 || !drained || sizes[0] != 1 || err != nil {
		t.Fatalf("drain: %d %v %v", count, drained, err)
	}
	atomic.StoreUint32(&output.alertable, 1)
	atomic.StoreUint32(&output.head, 12)
	if count, err := d.WriteFrames(batch); count != 1 || err != nil {
		t.Fatalf("full ring: %d %v", count, err)
	}
	if i, err := windows.WaitForSingleObject(d.m.handles[published], 0); err != nil || i != windows.WAIT_OBJECT_0 {
		t.Fatalf("no publish event: %d %v", i, err)
	}
	atomic.StoreUint32(&output.head, disconnected)
	if d.Revoked() {
		t.Fatal("partial revocation accepted")
	}
	atomic.StoreUint32(&input.tail, disconnected)
	if _, err := d.ReadInto(make([]byte, 3)); !errors.Is(err, io.EOF) {
		t.Fatalf("revoked read: %v", err)
	}
	if !d.Revoked() || d.Err() != nil {
		t.Fatalf("revocation: %v", d.Err())
	}
	if count, err := d.WriteFrames(batch); count != 0 || err != io.EOF {
		t.Fatalf("revoked write: %d %v", count, err)
	}
}

type failedRecipient struct {
	calls int
}

func (r *failedRecipient) WithHandle(func(uintptr)) error {
	r.calls++
	return io.ErrClosedPipe
}

func TestGrantCannotBeReusedAfterFailure(t *testing.T) {
	owner := &Owner{device: 1}
	peer := new(failedRecipient)
	if handles, err := owner.Grant(peer); !errors.Is(err, io.ErrClosedPipe) || handles != (Grant{}) {
		t.Fatalf("failed grant: %v", err)
	}
	if _, err := owner.Grant(peer); err == nil || peer.calls != 1 {
		t.Fatal("attempted to grant the same mapping twice")
	}
}

func TestRejectMalformedGrant(t *testing.T) {
	for _, grant := range []Grant{{}, {1, 1, 3}, {1, 2, ^uint64(0)}} {
		var m mapping
		if m.accept(grant) == nil || m.handles != [objectCount]windows.Handle{} {
			t.Fatal("accepted invalid mapping handles")
		}
	}
}

func TestNativeRingIO(t *testing.T) {
	d := &Device{done: make(chan struct{})}
	d.m.view = new(pair)
	event, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(event)
	d.m.handles[published] = event
	input, output := &d.m.view.fromDriver, &d.m.view.toDriver
	segments := net.Buffers{{1}, {2, 3}}
	if ok, err := input.write(segments); !ok || err != nil {
		t.Fatal(err)
	}
	dst := make([]byte, 3)
	if n, err := d.ReadInto(dst); n != 3 || err != nil || dst[2] != 3 {
		t.Fatalf("read: %d %v", n, err)
	}
	if n, err := d.ReadInto(dst); n != 0 || err != nil {
		t.Fatalf("empty read: %d %v", n, err)
	}
	output.head = 4
	if err := d.WriteGather(segments); err != windows.ERROR_BUFFER_OVERFLOW {
		t.Fatalf("backpressure: %v", err)
	}
	if i, err := windows.WaitForSingleObject(event, 0); err != nil || i != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("unexpected notification for full ring: %d %v", i, err)
	}
	output.head = 0
	if err := d.WriteGather(segments); err != nil {
		t.Fatal(err)
	}
	if i, err := windows.WaitForSingleObject(event, 0); err != nil || i != windows.WAIT_OBJECT_0 {
		t.Fatalf("missing notification with alertable clear: %d %v", i, err)
	}
	if n, err := output.read(dst); n != 3 || err != nil || dst[0] != 1 || dst[1] != 2 || dst[2] != 3 {
		t.Fatalf("gather write: %d %v %v", n, err, dst)
	}
	input.tail = disconnected
	output.head = disconnected
	if _, err := d.ReadInto(dst); err != io.EOF || d.Err() != nil {
		t.Fatalf("driver shutdown: %v", err)
	}
	select {
	case <-d.Done():
	default:
		t.Fatal("missing shutdown notification")
	}
}
