//go:build windows && amd64 && poros_tun_service

package network

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"PorosCore/internal/wintunring"
)

type channel struct {
	conn     net.Conn
	id       ticket
	mu       sync.Mutex
	closed   bool
	done     chan struct{}
	released error
	lostAck  bool
}

func (s *channel) read(op operation) ([]byte, error) {
	m, err := readMessage(s.conn, true)
	if err == nil && (m.op != op || !op.begins() && m.id != s.id) {
		err = ErrProtocol
	}
	if err != nil {
		if op == prepare {
			return nil, errors.Join(ErrCleanup, err)
		}
		return nil, err
	}
	if op.begins() {
		s.id = m.id
	}
	return m.result()
}

func (s *channel) call(ctx context.Context, op operation, data []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.conn.SetDeadline(time.Now().Add(claimTimeout)); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { s.conn.Close() })
	err := (message{op: op, id: s.id, data: data}).write(s.conn, false)
	var payload []byte
	if err == nil {
		payload, err = s.read(op)
	}
	// Once the whole grant has arrived, the worker owns those handles
	// even if cancellation has already closed the control pipe.
	if !stop() {
		if op != prepare {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, errors.Join(ctx.Err(), err)
		}
	}
	return payload, err
}

func claim(ctx context.Context, c net.Conn, r TunnelRequest) (*channel, wintunring.Grant, error) {
	s := &channel{conn: c}
	data, err := r.encode()
	if err == nil {
		_, err = s.call(ctx, hello, nil)
	}
	var grant wintunring.Grant
	if err == nil {
		data, err = s.call(ctx, prepare, data)
		if err == nil {
			grant, err = decodeGrant(data)
			if err != nil {
				err = errors.Join(ErrCleanup, err)
			}
		}
	}
	if err != nil {
		c.Close()
		return nil, wintunring.Grant{}, err
	}
	return s, grant, nil
}

func (s *channel) start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.done != nil {
		return ErrProtocol
	}
	_, err := s.call(ctx, activate, nil)
	if err == nil {
		err = s.conn.SetDeadline(time.Time{})
	}
	if err != nil {
		s.closed = true
		s.conn.Close()
		if !errors.Is(err, ErrService) && !errors.Is(err, ErrUnsupported) {
			s.released = errors.Join(ErrCleanup, err)
		}
		return err
	}
	s.watchRelease()
	return nil
}

func (s *channel) watchRelease() {
	s.done = make(chan struct{})
	// A single reader detects a broken pipe and consumes the final
	// acknowledgement. The service never sends an unsolicited heartbeat.
	go func() {
		_, err := s.read(release)
		if err != nil {
			s.released = errors.Join(ErrCleanup, err)
		}
		close(s.done)
	}()
}

func (s *channel) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.released
	}
	s.closed = true
	defer s.conn.Close()
	if s.done == nil {
		if _, err := s.call(context.Background(), release, nil); err != nil {
			s.released = errors.Join(ErrCleanup, err)
		}
		return s.released
	}
	err := s.conn.SetDeadline(time.Now().Add(controlTimeout))
	if err == nil {
		err = (message{op: release, id: s.id}).write(s.conn, false)
	}
	if err != nil {
		s.conn.Close()
	}
	<-s.done
	// Only an empty response on the active pipe is eligible for a new
	// status check. A negative reply or a partial frame stays a failure.
	s.lostAck = errors.Is(s.released, io.EOF)
	if err != nil {
		s.released = errors.Join(ErrCleanup, err, s.released)
	}
	return s.released
}
