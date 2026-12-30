//go:build windows && amd64

// Package wintunring connects an unprivileged packet processor to a service-owned Wintun session.
package wintunring

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync/atomic"
)

// The driver wraps the next record's offset, but a record crossing the end
// is contiguous in the trailing space. Leave one alignment unit unused.
const (
	Capacity     = 8 << 20
	maxPacket    = 65535
	alignment    = 4
	padding      = 65536
	disconnected = ^uint32(0)
)

type ring struct {
	head, tail, alertable uint32
	data                  [Capacity + padding]byte
}

type pair struct {
	fromDriver, toDriver ring
}

var errRing = errors.New("invalid Wintun ring record")

func offsets(head, tail uint32) (uint32, error) {
	if head == disconnected || tail == disconnected {
		return 0, io.EOF
	}
	if head >= Capacity || tail >= Capacity || (head|tail)%alignment != 0 {
		return 0, errRing
	}
	return (tail - head) & (Capacity - 1), nil
}

func recordSize(n uint32) uint32 {
	return (4 + n + alignment - 1) &^ (alignment - 1)
}

// The single consumer returns space only after the payload is copied.
func (r *ring) read(dst []byte) (int, error) {
	head := atomic.LoadUint32(&r.head)
	used, err := offsets(head, atomic.LoadUint32(&r.tail))
	if err != nil || used == 0 {
		return 0, err
	}
	n := binary.LittleEndian.Uint32(r.data[head:])
	if n == 0 || n > maxPacket || recordSize(n) > used {
		return 0, errRing
	}
	if int(n) > len(dst) {
		return 0, io.ErrShortBuffer
	}
	copy(dst, r.data[head+4:head+4+n])
	atomic.StoreUint32(&r.head, (head+recordSize(n))&(Capacity-1))
	return int(n), nil
}

// The single writer publishes a record only after copying the last segment.
func (r *ring) write(segments net.Buffers) (bool, error) {
	tail := atomic.LoadUint32(&r.tail)
	used, err := offsets(atomic.LoadUint32(&r.head), tail)
	if err != nil {
		return false, err
	}
	var size uint32
	for _, part := range segments {
		if len(part) > maxPacket-int(size) {
			return false, errRing
		}
		size += uint32(len(part))
	}
	if size == 0 {
		return false, errRing
	}
	span := recordSize(size)
	if span > Capacity-alignment-used {
		return false, nil
	}
	binary.LittleEndian.PutUint32(r.data[tail:], size)
	dst := r.data[tail+4 : tail+4+size]
	for _, part := range segments {
		dst = dst[copy(dst, part):]
	}
	atomic.StoreUint32(&r.tail, (tail+span)&(Capacity-1))
	return true, nil
}

func (p *pair) revoked() bool {
	return atomic.LoadUint32(&p.fromDriver.tail) == disconnected && atomic.LoadUint32(&p.toDriver.head) == disconnected
}
