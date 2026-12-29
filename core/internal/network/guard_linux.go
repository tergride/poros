//go:build linux && !android

package network

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const packagedCore = "/usr/lib/poros/PorosCore"

func guardPath(pid int) string { return fmt.Sprintf("/run/poros-guard-%d", pid) }

func coreWindow(pid int, uid uint32) int {
	if pid <= 1 || !protected(packagedCore, false) {
		return 0
	}
	var st unix.Stat_t
	path := fmt.Sprintf("/proc/%d", pid)
	if unix.Stat(path, &st) != nil || st.Uid != uid {
		return 0
	}
	core, err := os.Stat(packagedCore)
	if err != nil {
		return 0
	}
	exe, err := os.Stat(path + "/exe")
	if err != nil || !os.SameFile(core, exe) {
		return 0
	}
	data, err := os.ReadFile(path + "/status")
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "PPid:"); ok {
			parent, _ := strconv.Atoi(strings.TrimSpace(value))
			return parent
		}
	}
	return 0
}

type guardServer struct {
	*firewall
	window int
	pid    atomic.Int32
	tunnel sync.Mutex
	done   chan struct{}
	stop   chan net.Conn
}

func (g *guardServer) shutdown(client net.Conn) {
	select {
	case g.stop <- client:
		<-g.done
	case <-g.done:
	}
}

// The main goroutine must send the confirmation before the helper exits.
func finishGuard(client net.Conn, release func() error) error {
	if err := release(); err != nil || client == nil {
		return err
	}
	if err := client.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
		return err
	}
	return writeControl(client, 'D')
}

func ServeGuard() (result error) {
	uid, err := caller()
	if err != nil || uid == 0 || os.Geteuid() != 0 || !protected(directory, true) {
		return errors.New("invalid guard user")
	}
	window := coreWindow(os.Getppid(), uid)
	if window <= 1 {
		return errors.New("invalid guard parent")
	}
	pidfd, err := unix.PidfdOpen(window, 0)
	if err != nil {
		return err
	}
	defer unix.Close(pidfd)
	lock, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	f, err := blockTraffic(uid)
	if err != nil {
		return err
	}
	g := &guardServer{firewall: f, window: window, done: make(chan struct{}), stop: make(chan net.Conn)}
	var client net.Conn
	defer close(g.done)
	defer func() { result = errors.Join(result, finishGuard(client, f.release)) }()
	for _, suffix := range []string{"", ".fd"} {
		path := guardPath(window) + suffix
		// Only the directory lock holder can replace a socket after a crash.
		if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSocket != 0 {
			_ = os.Remove(path)
		}
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			return err
		}
		defer listener.Close()
		if err = os.Chmod(path, 0600); err != nil {
			return err
		}
		if err = os.Chown(path, int(uid), -1); err != nil {
			return err
		}
		go g.accept(listener, suffix != "")
	}
	// The window, not a replaceable core, owns the protection lifetime.
	deadline := time.Now().Add(10 * time.Second)
	joined := false
	for {
		select {
		case client = <-g.stop:
			return nil
		default:
		}
		if g.pid.Load() != 0 {
			joined = true
		}
		if !joined && time.Now().After(deadline) {
			return errors.New("guard client missing")
		}
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, 100)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n > 0 {
			return err
		}
	}
}

func (g *guardServer) accept(listener *net.UnixListener, mark bool) {
	limit := make(chan struct{}, 64)
	for {
		c, err := listener.AcceptUnix()
		if err != nil {
			g.shutdown(nil)
			return
		}
		select {
		case limit <- struct{}{}:
			go func() { defer func() { <-limit }(); defer c.Close(); g.handle(c, mark) }()
		default:
			c.Close()
		}
	}
}

func (g *guardServer) handle(c *net.UnixConn, mark bool) {
	c.SetDeadline(time.Now().Add(5 * time.Second))
	raw, err := c.SyscallConn()
	if err != nil {
		return
	}
	var cred *unix.Ucred
	if raw.Control(func(fd uintptr) { cred, _ = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) }) != nil || cred == nil || cred.Uid != g.uid {
		return
	}
	if mark {
		if cred.Pid == g.pid.Load() {
			_ = g.protect(c)
		}
		return
	}
	var op [1]byte
	if _, err = c.Read(op[:]); err != nil {
		return
	}
	switch op[0] {
	case 'J':
		if coreWindow(int(cred.Pid), g.uid) != g.window || !g.pid.CompareAndSwap(0, cred.Pid) {
			return
		}
		defer g.pid.Store(0)
		if err = writeControl(c, 'Y'); err != nil {
			return
		}
		c.SetDeadline(time.Time{})
		if expect(c, 'D') == nil {
			g.shutdown(c)
		}
	case 'T':
		if g.pid.Load() != cred.Pid || !g.tunnel.TryLock() {
			return
		}
		defer g.tunnel.Unlock()
		if serveSession(c, nil, g.allowLink) == nil {
			c.Write([]byte{4})
		}
	}
}
