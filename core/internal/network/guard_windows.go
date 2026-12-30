//go:build windows && amd64 && poros_tun_service

package network

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"time"
)

// A protection link can outlive any number of tunnel attempts. A broken
// connection only detaches. Only Release, on the issuing pipe, can disarm.
type GuardLease interface {
	Lost() <-chan struct{}
	Disarm() error
}

type GuardRequest func(start bool) (GuardLease, error)

func serveGuard(c net.Conn, op operation, id ticket, join GuardRequest, respond func(operation, error, []byte) error) error {
	if join == nil {
		return respond(op, ErrUnsupported, nil)
	}
	block, err := join(op == armGuard)
	if err == nil && block == nil {
		if op == findGuard {
			err = errNoGuard
		} else {
			err = ErrService
		}
	}
	if err != nil {
		return respond(op, err, nil)
	}
	if err = c.SetReadDeadline(time.Time{}); err != nil {
		return err
	}
	if err = respond(op, nil, nil); err != nil {
		return err
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-block.Lost():
			c.Close()
		case <-stop:
		}
	}()
	m, err := readMessage(c, false)
	close(stop)
	<-done
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}
	if m.op != release || m.id != id {
		return ErrProtocol
	}
	if err = block.Disarm(); err != nil {
		err = errors.Join(ErrCleanup, err)
	}
	return errors.Join(err, respond(release, err, nil))
}

var ErrGuardUnconfirmed = errors.New("network guard state unconfirmed")

type GuardLink struct{ c *channel }

func JoinGuard(window int, start bool) (*GuardLink, error) {
	if WorkerRole() != "installed" {
		if start {
			return nil, ErrUnsupported
		}
		return nil, nil
	}
	if window <= 1 || window != os.Getppid() {
		return nil, ErrGuardUnconfirmed
	}
	ctx, cancel := context.WithTimeout(context.Background(), claimTimeout)
	defer cancel()
	c, err := dialService(ctx)
	if err != nil {
		return nil, errors.Join(ErrGuardUnconfirmed, err)
	}
	link, err := joinGuard(ctx, c, start)
	if start && err == nil && link != nil {
		log.Printf("guard: Windows service protection confirmed at %s", time.Now().UTC().Format(time.RFC3339Nano))
	}
	return link, err
}

func joinGuard(ctx context.Context, c net.Conn, start bool) (*GuardLink, error) {
	op := findGuard
	if start {
		op = armGuard
	}
	s := &channel{conn: c}
	_, err := s.call(ctx, op, nil)
	if err == nil {
		err = c.SetDeadline(time.Time{})
	}
	if err != nil {
		c.Close()
		if errors.Is(err, errNoGuard) && !start {
			return nil, nil
		}
		if errors.Is(err, ErrBusy) || errors.Is(err, ErrUnsupported) {
			return nil, err
		}
		return nil, errors.Join(ErrGuardUnconfirmed, err)
	}
	s.watchRelease()
	return &GuardLink{c: s}, nil
}

func (l *GuardLink) Lost() <-chan struct{}    { return l.c.done }
func (l *GuardLink) Reason() string           { return "the Windows protection channel closed" }
func (l *GuardLink) Compatible() bool         { return false }
func (l *GuardLink) Changed() <-chan struct{} { return nil }
func (l *GuardLink) Disarm() error            { return l.c.close() }
func (l *GuardLink) Close() error             { return l.c.conn.Close() }
