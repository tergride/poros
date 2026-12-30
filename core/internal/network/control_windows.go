//go:build windows && amd64 && poros_tun_service

package network

import (
	"encoding/binary"
	"errors"
	"io"
	"time"

	"PorosCore/internal/tunpkg"
	"PorosCore/internal/wintunring"
)

const (
	ProtocolVersion = tunpkg.ProtocolVersion
	controlTimeout  = 12 * time.Second
	claimTimeout    = 40 * time.Second
	controlHeader   = 4 + 2 + 1 + 1 + 16 + 2
	grantSize       = len(wintunring.Grant{}) * 8
)

type operation byte

const (
	hello operation = iota + 1
	prepare
	activate
	release
)

type outcome byte

const (
	success outcome = iota
	busy
	rejected
	unsupported
	failed
	incomplete
)

var (
	ErrProtocol       = errors.New("incompatible tunnel service protocol")
	ErrBusy           = errors.New("tunnel is in use")
	ErrInvalidRequest = errors.New("invalid tunnel request")
	ErrUnsupported    = errors.New("unsupported tunnel configuration or driver")
	ErrService        = errors.New("tunnel service failed")
	ErrCleanup        = errors.New("tunnel cleanup is unconfirmed")
)

func resultCode(err error) outcome {
	switch {
	case err == nil:
		return success
	case errors.Is(err, ErrCleanup):
		return incomplete
	case errors.Is(err, ErrBusy):
		return busy
	case errors.Is(err, ErrInvalidRequest):
		return rejected
	case errors.Is(err, ErrUnsupported):
		return unsupported
	default:
		return failed
	}
}

func (code outcome) err() error {
	switch code {
	case success:
		return nil
	case busy:
		return ErrBusy
	case rejected:
		return ErrInvalidRequest
	case unsupported:
		return ErrUnsupported
	case failed:
		return ErrService
	case incomplete:
		return ErrCleanup
	default:
		return ErrProtocol
	}
}

type ticket [16]byte

// The service chooses a fresh ticket after peer authentication. No operation
// can look up, adopt or release another pipe's resources using a ticket.
type message struct {
	op   operation
	code outcome
	id   ticket
	data []byte
}

func (m message) validSize(size int, reply bool) bool {
	if m.op < hello || m.op > release || m.code > incomplete || size > maxRequest {
		return false
	}
	if reply {
		if m.id == (ticket{}) {
			return false
		}
		if m.code == success && m.op == prepare {
			return size == grantSize
		}
		return size == 0
	}
	if m.code != success || (m.op == hello) != (m.id == ticket{}) {
		return false
	}
	if m.op == prepare {
		return size >= networkHeader && (size-networkHeader)%prefixSize == 0
	}
	return size == 0
}

func (m message) write(w io.Writer, reply bool) error {
	if !m.validSize(len(m.data), reply) {
		return ErrProtocol
	}
	b := make([]byte, controlHeader+len(m.data))
	copy(b, "PTUN")
	binary.LittleEndian.PutUint16(b[4:], ProtocolVersion)
	b[6] = byte(m.op)
	b[7] = byte(m.code)
	copy(b[8:24], m.id[:])
	binary.LittleEndian.PutUint16(b[24:], uint16(len(m.data)))
	copy(b[controlHeader:], m.data)
	n, err := w.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	return err
}

func readMessage(r io.Reader, reply bool) (message, error) {
	var m message
	var b [controlHeader]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return m, err
	}
	if string(b[:4]) != "PTUN" || binary.LittleEndian.Uint16(b[4:]) != ProtocolVersion {
		return m, ErrProtocol
	}
	m.op = operation(b[6])
	m.code = outcome(b[7])
	m.id = ticket(b[8:24])
	size := int(binary.LittleEndian.Uint16(b[24:]))
	if !m.validSize(size, reply) {
		return message{}, ErrProtocol
	}
	if size > 0 {
		m.data = make([]byte, size)
		if _, err := io.ReadFull(r, m.data); err != nil {
			return message{}, err
		}
	}
	return m, nil
}

func encodeGrant(g wintunring.Grant) []byte {
	var b []byte
	for _, h := range g {
		b = binary.LittleEndian.AppendUint64(b, h)
	}
	return b
}

func decodeGrant(b []byte) (wintunring.Grant, error) {
	var g wintunring.Grant
	if len(b) != grantSize {
		return g, ErrProtocol
	}
	for i := range g {
		h := binary.LittleEndian.Uint64(b[i*8:])
		if h == 0 || h == ^uint64(0) {
			return wintunring.Grant{}, ErrProtocol
		}
		for _, previous := range g[:i] {
			if h == previous {
				return wintunring.Grant{}, ErrProtocol
			}
		}
		g[i] = h
	}
	return g, nil
}
