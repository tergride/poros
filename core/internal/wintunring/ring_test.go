//go:build windows && amd64

package wintunring

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"unsafe"
)

func TestRecordCrossingEnd(t *testing.T) {
	if unsafe.Offsetof(ring{}.data) != 12 || unsafe.Sizeof(ring{}) != Capacity+65548 {
		t.Fatal("unexpected Wintun ring layout")
	}
	r := new(ring)
	for _, size := range []int{1, 4, 1500, maxPacket} {
		r.head, r.tail = Capacity-4, Capacity-4
		payload := bytes.Repeat([]byte{byte(size)}, size)
		if ok, err := r.write(net.Buffers{payload[:1], nil, payload[1:]}); !ok || err != nil {
			t.Fatalf("write %d: %v", size, err)
		}
		if r.tail != uint32((size+3)&^3) {
			t.Fatalf("unaligned wrap: %d", r.tail)
		}
		if _, err := r.read(payload[:size-1]); err != io.ErrShortBuffer || r.head != Capacity-4 {
			t.Fatal("short read consumed a record")
		}
		buf := make([]byte, size)
		if n, err := r.read(buf); n != size || err != nil || !bytes.Equal(buf, payload) || r.head != r.tail {
			t.Fatalf("read %d: %d %v", size, n, err)
		}
	}
}

func TestRingBackpressure(t *testing.T) {
	r := new(ring)
	r.head = 12
	data := net.Buffers{{7}}
	if ok, err := r.write(data); !ok || err != nil || r.tail != 8 {
		t.Fatalf("last slot: %v", err)
	}
	if ok, err := r.write(data); ok || err != nil || r.tail != 8 {
		t.Fatal("overwrote a full ring")
	}
	r.head += 8
	if ok, err := r.write(data); !ok || err != nil || r.tail != 16 {
		t.Fatal("failed to resume after space became available")
	}
}

func TestRingRejectsInvalidInput(t *testing.T) {
	r := new(ring)
	for _, in := range []net.Buffers{nil, {nil}, {make([]byte, maxPacket), {1}}} {
		if ok, err := r.write(in); ok || err != errRing || r.tail != 0 {
			t.Fatal("invalid packet published")
		}
	}
	for _, v := range []struct {
		head, tail, size uint32
		want             error
	}{
		{0, 8, 0, errRing}, {0, 8, 5, errRing}, {0, 8, maxPacket + 1, errRing},
		{0, 3, 1, errRing}, {1, 12, 1, errRing}, {0, Capacity, 1, errRing}, {Capacity, 0, 1, errRing},
		{disconnected, 0, 1, io.EOF}, {0, disconnected, 1, io.EOF},
	} {
		r.head, r.tail = v.head, v.tail
		binary.LittleEndian.PutUint32(r.data[:], v.size)
		if n, err := r.read(make([]byte, 16)); n != 0 || err != v.want || r.head != v.head {
			t.Fatalf("read accepted %+v: %v", v, err)
		}
	}
}
