//go:build darwin && !ios

package network

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func guardPath(pid int) string { return fmt.Sprintf("%s/guard-%d.sock", directory, pid) }

func macProcess(pid int, uid uint32, name string) (*unix.KinfoProc, error) {
	p, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || p == nil || p.Eproc.Pcred.P_ruid != uid || !strings.EqualFold(unix.ByteSliceToString(p.Proc.P_comm[:]), name) {
		return nil, errors.New("unexpected guard owner")
	}
	return p, nil
}

type macGuardServer struct {
	window int
	uid    uint32
}

var errRevokeSession = errors.New("could not revoke PF session")

func (g *macGuardServer) clientPID(c *net.UnixConn) int32 {
	if peer(c, g.uid) != nil {
		return 0
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return 0
	}
	var pid int
	if raw.Control(func(fd uintptr) { pid, _ = unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID) }) != nil || pid <= 1 {
		return 0
	}
	proc, err := macProcess(pid, g.uid, "PorosCore")
	if err != nil || int(proc.Eproc.Ppid) != g.window {
		return 0
	}
	return int32(pid)
}

func ServeGuard() error {
	uid, err := caller()
	window, parse := strconv.Atoi(os.Getenv("POROS_GUARD_WINDOW"))
	if err != nil || uid == 0 || parse != nil || window <= 1 || os.Geteuid() != 0 || !protected(installed, false) {
		return errors.New("invalid guard request")
	}
	owner, err := macProcess(window, uid, "Poros")
	if err != nil {
		return err
	}
	binary, err := os.Stat(installed)
	if err != nil {
		return err
	}
	lock, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer lock.Close()
	acquire := func() error { return unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
	release := func() { unix.Flock(int(lock.Fd()), unix.LOCK_UN) }
	if err = acquire(); err != nil {
		return err
	}
	path := guardPath(window)
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSocket != 0 {
		conn, dialErr := net.DialTimeout("unix", path, time.Second)
		if dialErr == nil {
			conn.Close()
			return errors.New("network helper already running")
		}
		if !errors.Is(dialErr, unix.ECONNREFUSED) {
			return dialErr
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if os.Chmod(path, 0600) != nil || os.Chown(path, int(uid), -1) != nil {
		return errors.New("cannot protect guard socket")
	}
	release()
	g := &macGuardServer{window: window, uid: uid}
	alive := func() bool {
		p, err := macProcess(window, uid, "Poros")
		return err == nil && p.Proc.P_starttime == owner.Proc.P_starttime
	}
	accepted := make(chan *net.UnixConn)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(accepted)
		for {
			c, err := listener.AcceptUnix()
			if err != nil {
				return
			}
			select {
			case accepted <- c:
			case <-done:
				c.Close()
				return
			}
		}
	}()

	// The event loop owns the filter and both connections. A lost core
	// relinquishes its session but leaves the block for its replacement.
	var filter *macFilter
	var hold, session *net.UnixConn
	var core int32
	var recovery <-chan struct{}
	var detached chan bool
	var finished chan error
	stopSession := func() error {
		if session != nil {
			session.Close()
			err := <-finished
			session, finished = nil, nil
			if errors.Is(err, errRevokeSession) {
				return err
			}
		}
		return nil
	}
	defer func() {
		stopSession()
		if filter != nil {
			filter.close()
		}
		if hold != nil {
			hold.Close()
		}
	}()
	first := time.After(15 * time.Second)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-first:
			return errors.New("missing activation request")
		case <-recovery:
			return errors.New("PF recovery process stopped")
		case <-tick.C:
			if !alive() {
				return nil
			}
			if filter != nil {
				if !filter.healthy() {
					return errors.New("PF protection changed")
				}
			} else if session == nil {
				st, err := os.Stat(installed)
				if err != nil || !os.SameFile(binary, st) {
					return nil
				}
			}
		case disarm := <-detached:
			if err := stopSession(); err != nil {
				return err
			}
			if disarm {
				err = filter.close()
				filter, recovery = nil, nil
				if err != nil {
					return err
				}
				release()
				hold.SetWriteDeadline(time.Now().Add(time.Second))
				_ = writeControl(hold, 'D')
			}
			hold.Close()
			hold, detached, core = nil, nil, 0
		case err := <-finished:
			if filter == nil {
				release()
			}
			if err == nil {
				session.Write([]byte{4})
			}
			session.Close()
			session, finished = nil, nil
			if errors.Is(err, errRevokeSession) {
				return err
			}
		case c, ok := <-accepted:
			if !ok {
				return errors.New("network listener closed")
			}
			c.SetDeadline(time.Now().Add(4 * time.Second))
			pid := g.clientPID(c)
			var op [1]byte
			if pid == 0 || !alive() {
				c.Close()
				continue
			}
			if _, err := io.ReadFull(c, op[:]); err != nil {
				c.Close()
				continue
			}
			if filter == nil && session == nil {
				st, err := os.Stat(installed)
				if err != nil || !os.SameFile(binary, st) {
					c.Close()
					return errors.New("network helper replaced")
				}
			}
			switch {
			case op[0] == 'J' && filter == nil:
				_ = writeControl(c, 'N')
				c.Close()
			case (op[0] == 'A' || op[0] == 'J') && hold == nil && session == nil:
				arming := filter == nil
				if arming {
					if acquire() != nil {
						c.Close()
						continue
					}
					filter, err = armPF(uid)
					if err != nil {
						release()
						c.Close()
						continue
					}
					recovery = filter.exited
				}
				c.SetDeadline(time.Now().Add(3 * time.Second))
				if err = writeControl(c, 'Y'); err != nil {
					c.Close()
					if arming {
						return err
					}
					continue
				}
				c.SetDeadline(time.Time{})
				first = nil
				hold, core, detached = c, pid, make(chan bool, 1)
				go func(ch chan bool) { ch <- expect(c, 'D') == nil }(detached)
			case op[0] == 'U' && filter == nil && session == nil && acquire() == nil,
				(op[0] == 'T' || op[0] == 'R') && filter != nil && core == pid && session == nil:
				first = nil
				session, finished = c, make(chan error, 1)
				go func(f *macFilter, ch chan error) {
					ch <- g.session(c, f, op[0])
				}(filter, finished)
			default:
				c.Close()
			}
		}
	}
}

func (g *macGuardServer) session(c *net.UnixConn, filter *macFilter, op byte) error {
	var endpoints PFEndpoints
	var err error
	if op == 'T' {
		endpoints, err = readPFEndpoints(c)
		if err != nil {
			return err
		}
	}
	// The acknowledgment separates the endpoint list from the TUN request.
	if _, err = c.Write([]byte{'Y'}); err != nil {
		return err
	}
	if filter == nil {
		return serveSession(c, nil, nil)
	}
	return serveSession(c, func(name string, u *rollback) error {
		group, err := startSockets(c, g.uid, u)
		if err != nil {
			return err
		}
		u.add(func() error {
			if err := filter.apply("", nil); err != nil {
				return errors.Join(errRevokeSession, err)
			}
			return nil
		})
		return filter.applySession(name, endpoints, group)
	}, nil)
}
