//go:build windows && amd64 && poros_tun_service

package network

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"PorosCore/internal/tunpkg"
	"PorosCore/internal/wintunring"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	PipeName      = `\\.\pipe\PorosNetwork.v2`
	InterfaceName = "poros-net"
)

func systemService(access uint32) (*mgr.Service, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, err
	}
	defer windows.CloseServiceHandle(scm)
	name, _ := windows.UTF16PtrFromString(tunpkg.ServiceName)
	h, err := windows.OpenService(scm, name, access)
	if err != nil {
		return nil, err
	}
	return &mgr.Service{Handle: h}, nil
}

func dialService(ctx context.Context) (net.Conn, error) {
	exe, err := os.Executable()
	dir, dirErr := tunpkg.Directory()
	if err != nil || dirErr != nil || exe != filepath.Join(dir, tunpkg.CoreFile) || windows.GetCurrentProcessToken().IsElevated() {
		return nil, ErrUnsupported
	}
	service, err := systemService(windows.SERVICE_QUERY_CONFIG | windows.SERVICE_QUERY_STATUS | windows.SERVICE_START)
	if err != nil {
		return nil, err
	}
	defer service.Close()
	config, err := service.Config()
	if err != nil || !tunpkg.ServiceMatches(config, dir) {
		return nil, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	started := false
	for {
		st, err := service.Query()
		if err != nil {
			return nil, err
		}
		switch st.State {
		case svc.Running:
			if st.ProcessId == 0 {
				return nil, ErrService
			}
			c, err := winio.DialPipeAccess(ctx, PipeName, windows.GENERIC_READ|windows.FILE_WRITE_DATA)
			if err != nil {
				return nil, err
			}
			after, err := service.Query()
			h, ok := c.(interface{ Fd() uintptr })
			var pid uint32
			if !ok || err != nil || after.State != svc.Running || after.ProcessId != st.ProcessId ||
				windows.GetNamedPipeServerProcessId(windows.Handle(h.Fd()), &pid) != nil || pid != st.ProcessId {
				c.Close()
				return nil, ErrService
			}
			return c, nil
		case svc.Stopped:
			if started {
				return nil, ErrService
			}
			if err := service.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
				return nil, err
			}
			started = true
		case svc.StartPending:
			started = true
		default:
			return nil, ErrService
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

type Session struct {
	control *channel
	Device  *wintunring.Device
	adapter adapterIdentity
	lost    chan struct{}
	once    sync.Once
	err     error
}

func Open(ctx context.Context, r TunnelRequest) (*Session, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pipe, err := dialService(ctx)
	if err != nil {
		return nil, err
	}
	c, grant, err := claim(ctx, pipe, r)
	if err != nil {
		return nil, err
	}
	d, err := wintunring.Accept(grant)
	if err != nil {
		return nil, errors.Join(err, c.close())
	}
	s := &Session{control: c, Device: d, lost: make(chan struct{})}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

// Activate is called once, after the stack claims the registered rings.
func (s *Session) Activate(ctx context.Context) error {
	if err := s.control.start(ctx); err != nil {
		return err
	}
	// Failure to record the identity only prevents recovery after a lost
	// acknowledgement. Normal release is verified by the service itself.
	s.adapter = activeAdapter()
	go func() {
		defer close(s.lost)
		select {
		case <-s.control.done:
		case <-s.Device.Done():
		}
	}()
	return nil
}

func (s *Session) Lost() <-chan struct{} { return s.lost }

// Revoke disconnects a stalled worker without closing handles that may
// still be registered with the packet reader's completion port.
func (s *Session) Revoke() error {
	_ = s.control.conn.Close()
	return ErrCleanup
}

// The stack must stop reading before the view and event handles can close.
func (s *Session) Close() error {
	s.once.Do(func() {
		controlErr, deviceErr := s.control.close(), s.Device.Close()
		s.err = errors.Join(controlErr, deviceErr)
		if s.control.lostAck && deviceErr == nil && s.adapter.valid() {
			s.err = &lostRelease{cause: controlErr, adapter: s.adapter}
		}
	})
	return s.err
}
