//go:build windows && amd64 && poros_tun_service

package network

import (
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"PorosCore/internal/wintunring"
)

// One Server belongs to the service, not to an individual connection.
type Server struct {
	mu    sync.Mutex
	state error
}

func (s *Server) status(reserve bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != nil {
		return s.state
	}
	if reserve {
		s.state = ErrBusy
	}
	return nil
}

// ReserveMaintenance wins the same race as Prepare. After success this
// service instance must stop before accepting any more leases.
func (s *Server) ReserveMaintenance() bool { return s.status(true) == nil }

// Lease owns only resources created for this client. Lost closes when a
// required resource is no longer operational, independently of client I/O.
type Lease interface {
	Activate() error
	Lost() <-chan struct{}
	Close() error
}

type Prepare func(TunnelRequest) (Lease, wintunring.Grant, error)

// Serve takes an authenticated local connection and a peer-bound factory.
// Dropping the tunnel channel cancels its own attempt. A failed cleanup
// blocks new attempts until the service can reconcile the machine state.
func (s *Server) Serve(c net.Conn, open Prepare, join GuardRequest) (result error) {
	defer c.Close()
	if err := c.SetDeadline(time.Now().Add(controlTimeout)); err != nil {
		return err
	}
	first, err := readMessage(c, false)
	if err != nil {
		return err
	}
	if !first.op.begins() {
		return ErrProtocol
	}
	var id ticket
	rand.Read(id[:])
	respond := func(op operation, err error, data []byte) error {
		if e := c.SetWriteDeadline(time.Now().Add(controlTimeout)); e != nil {
			return e
		}
		code := resultCode(err)
		if err != nil {
			data = failureData(code, err)
		}
		return (message{op: op, id: id, code: code, data: data}).write(c, true)
	}
	if first.op != hello {
		return serveGuard(c, first.op, id, join, respond)
	}
	state := s.status(false)
	if err := respond(hello, state, nil); err != nil || state != nil {
		return err
	}
	var reserved, active bool
	var lease Lease
	var watch sync.WaitGroup
	stop := make(chan struct{})
	finish := func() error {
		if !reserved {
			return nil
		}
		reserved = false
		close(stop)
		watch.Wait()
		var err error
		if lease != nil {
			if e := lease.Close(); e != nil {
				err = errors.Join(ErrCleanup, e)
			}
		}
		s.mu.Lock()
		if errors.Is(result, ErrCleanup) || err != nil {
			s.state = ErrCleanup
		} else {
			s.state = nil
		}
		s.mu.Unlock()
		return err
	}
	defer func() { result = errors.Join(result, finish()) }()
	for {
		var deadline time.Time
		if !active {
			deadline = time.Now().Add(claimTimeout)
		}
		if err := c.SetReadDeadline(deadline); err != nil {
			return err
		}
		m, err := readMessage(c, false)
		if err == io.EOF && !reserved {
			return nil
		}
		if err != nil {
			return err
		}
		if m.id != id {
			return ErrProtocol
		}
		switch {
		case m.op == prepare && !reserved:
			r, err := decodeRequest(m.data)
			if err == nil {
				err = s.status(true)
			}
			if err != nil {
				return respond(prepare, err, nil)
			}
			reserved = true
			var grant wintunring.Grant
			lease, grant, err = open(r)
			if err == nil && lease == nil {
				err = ErrService
			}
			if err == nil {
				_, err = decodeGrant(encodeGrant(grant))
			}
			if err != nil {
				result = err
				err = errors.Join(err, finish())
				return errors.Join(err, respond(prepare, err, nil))
			}
			if lost := lease.Lost(); lost != nil {
				watch.Go(func() {
					select {
					case <-lost:
						c.Close()
					case <-stop:
					}
				})
			}
			if err := respond(prepare, nil, encodeGrant(grant)); err != nil {
				return err
			}
		case m.op == activate && reserved && !active:
			if err := lease.Activate(); err != nil {
				result = err
				err = errors.Join(err, finish())
				return errors.Join(err, respond(activate, err, nil))
			}
			active = true
			if err := respond(activate, nil, nil); err != nil {
				return err
			}
		case m.op == release && reserved:
			err := finish()
			return errors.Join(err, respond(release, err, nil))
		default:
			return ErrProtocol
		}
	}
}
