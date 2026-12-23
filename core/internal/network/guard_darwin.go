//go:build darwin && !ios

package network

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	window     int
	uid        uint32
	core       atomic.Int32
	link       sync.Mutex
	stop, done chan struct{}
	once       sync.Once
	filter     *macFilter
}

func (g *macGuardServer) shutdown() { g.once.Do(func() { close(g.stop) }) }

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
	lock, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	path := guardPath(window)
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSocket != 0 {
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
	g := &macGuardServer{window: window, uid: uid, stop: make(chan struct{}), done: make(chan struct{})}
	defer close(g.done)
	// No firewall changes until the authorizing core contacts us.
	listener.SetDeadline(time.Now().Add(10 * time.Second))
	c, err := listener.AcceptUnix()
	if err != nil {
		return err
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	pid := g.clientPID(c)
	if pid == 0 || expect(c, 'A') != nil {
		c.Close()
		return errors.New("missing activation request")
	}
	g.filter, err = armPF(uid)
	if err != nil {
		c.Close()
		return err
	}
	defer g.filter.close()
	listener.SetDeadline(time.Time{})
	g.core.Store(pid)
	go g.hold(c)
	go func() {
		for {
			c, err := listener.AcceptUnix()
			if err != nil {
				g.shutdown()
				return
			}
			c.SetDeadline(time.Now().Add(4 * time.Second))
			pid := g.clientPID(c)
			var op [1]byte
			if pid == 0 {
				c.Close()
				continue
			}
			if _, err = io.ReadFull(c, op[:]); err != nil {
				c.Close()
				continue
			}
			switch {
			case op[0] == 'J' && g.core.CompareAndSwap(0, pid):
				go g.hold(c)
			case op[0] == 'T' && g.core.Load() == pid && g.link.TryLock():
				go g.session(c)
			default:
				c.Close()
			}
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-g.stop:
			return nil
		case <-g.filter.exited:
			return errors.New("PF recovery process stopped")
		case <-tick.C:
			current, err := macProcess(window, uid, "Poros")
			if err != nil || owner.Proc.P_starttime != current.Proc.P_starttime {
				return nil
			}
			if !g.filter.healthy() {
				return errors.New("PF protection changed")
			}
		}
	}
}

func (g *macGuardServer) hold(c *net.UnixConn) {
	defer c.Close()
	defer g.core.Store(0)
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte{'Y'}); err != nil {
		g.shutdown()
		return
	}
	c.SetDeadline(time.Time{})
	if expect(c, 'D') == nil {
		g.shutdown()
		<-g.done
	}
}

func (g *macGuardServer) session(c *net.UnixConn) {
	defer g.link.Unlock()
	defer c.Close()
	var endpoint netip.AddrPort
	if json.NewDecoder(io.LimitReader(c, 128)).Decode(&endpoint) != nil || !validEndpoint(endpoint) {
		return
	}
	// The separate acknowledgment prevents a decoder from consuming the TUN request.
	if _, err := c.Write([]byte{'Y'}); err != nil {
		return
	}
	err := serveSession(c, func(name string, u *rollback) error {
		u.add(func() error {
			err := g.filter.apply("", netip.AddrPort{})
			if err != nil {
				g.shutdown()
			}
			return err
		})
		return g.filter.apply(name, endpoint)
	})
	if err == nil {
		c.Write([]byte{4})
	}
}
