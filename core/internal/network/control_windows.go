//go:build windows && amd64 && poros_tun_service

package network

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"syscall"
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
	findGuard
	armGuard
)

func (op operation) begins() bool {
	return op == hello || op == findGuard || op == armGuard
}

type outcome byte

const (
	success outcome = iota
	busy
	rejected
	unsupported
	failed
	incomplete
	absent
	failedUplink
	failedAdapter
	failedRings
	failedGrant
	failedConfigure
	failedVerify
)

var (
	errNoGuard        = errors.New("window has no system block")
	ErrProtocol       = errors.New("incompatible tunnel service protocol")
	ErrInvalidRequest = errors.New("invalid tunnel request")
	ErrUnsupported    = errors.New("unsupported tunnel configuration or driver")
	ErrService        = errors.New("tunnel service failed")
	ErrCleanup        = errors.New("tunnel cleanup is unconfirmed")
	ErrUplink         = fmt.Errorf("%w: uplink not ready", ErrService)
	ErrAdapter        = fmt.Errorf("%w: create adapter", ErrService)
	ErrRings          = fmt.Errorf("%w: register rings", ErrService)
	ErrGrant          = fmt.Errorf("%w: assign rings", ErrService)
	ErrConfigure      = fmt.Errorf("%w: configure adapter", ErrService)
	ErrVerify         = fmt.Errorf("%w: verify adapter", ErrService)
)

// Only fixed phase identifiers and numeric system codes cross the privilege boundary. Native
// errors can contain network settings, user names or local paths.
var phaseErrors = [...]error{
	failedUplink:    ErrUplink,
	failedAdapter:   ErrAdapter,
	failedRings:     ErrRings,
	failedGrant:     ErrGrant,
	failedConfigure: ErrConfigure,
	failedVerify:    ErrVerify,
}

func resultCode(err error) outcome {
	switch {
	case err == nil:
		return success
	case errors.Is(err, ErrCleanup):
		return incomplete
	case errors.Is(err, ErrBusy):
		return busy
	case errors.Is(err, errNoGuard):
		return absent
	case errors.Is(err, ErrInvalidRequest):
		return rejected
	case errors.Is(err, ErrUnsupported):
		return unsupported
	default:
		for code := failedUplink; code <= failedVerify; code++ {
			if errors.Is(err, phaseErrors[code]) {
				return code
			}
		}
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
	case absent:
		return errNoGuard
	default:
		if code >= failedUplink && code <= failedVerify {
			return phaseErrors[code]
		}
		return ErrProtocol
	}
}

func failureData(code outcome, err error) []byte {
	var native syscall.Errno
	if code >= failedUplink && code <= failedVerify && errors.As(err, &native) && native != 0 {
		return binary.LittleEndian.AppendUint32(nil, uint32(native))
	}
	return nil
}

func (m message) result() ([]byte, error) {
	if m.code == success {
		return m.data, nil
	}
	err := m.code.err()
	if len(m.data) == 4 {
		return nil, fmt.Errorf("%w (Windows 0x%08x)", err, binary.LittleEndian.Uint32(m.data))
	}
	return nil, err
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
	if m.op < hello || m.op > armGuard || m.code > failedVerify || size > maxRequest {
		return false
	}
	if reply {
		if m.code == absent && m.op != findGuard {
			return false
		}
		if (m.code >= failedUplink && m.code <= failedGrant && m.op != prepare) ||
			(m.code >= failedConfigure && m.op != activate) {
			return false
		}
		if m.id == (ticket{}) {
			return false
		}
		if m.code == success && m.op == prepare {
			return size == grantSize
		}
		return size == 0 || (m.code >= failedUplink && size == 4)
	}
	if m.code != success || m.op.begins() != (m.id == ticket{}) {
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
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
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
