//go:build (linux && !android) || (darwin && !ios)

package network

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Set by the desktop build after signing the bundled executable.
var Digest string

const installed = directory + "/PorosNetwork"

func protected(path string, dir bool) bool {
	if !filepath.IsAbs(path) || path != filepath.Clean(path) {
		return false
	}
	for {
		var st unix.Stat_t
		if unix.Lstat(path, &st) != nil || st.Uid != 0 || st.Mode&0022 != 0 {
			return false
		}
		if dir {
			if st.Mode&unix.S_IFMT != unix.S_IFDIR {
				return false
			}
		} else if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&06000 != 0 || st.Mode&0001 == 0 {
			return false
		}
		if path == "/" {
			return true
		}
		dir = true
		path = filepath.Dir(path)
	}
}
func matches(path string) bool {
	if len(Digest) != 64 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, io.LimitReader(f, 32<<20))
	st, statErr := f.Stat()
	return err == nil && statErr == nil && st.Size() < 32<<20 && hex.EncodeToString(h.Sum(nil)) == Digest
}
func Status() string {
	if os.Geteuid() == 0 || len(Digest) != 64 {
		return ""
	}
	if protected(installed, false) {
		if matches(installed) {
			return "ready"
		}
		return "outdated"
	}
	return "missing"
}
func Manage(ctx context.Context, action string) error {
	if Status() == "" || (action != "install" && action != "remove") {
		return errors.New("invalid network helper request")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd, err := authorize(ctx, action, "")
	if err != nil {
		return err
	}
	if cmd.Run() != nil || (action == "install" && Status() != "ready") || (action == "remove" && Status() != "missing") {
		return errors.New("network helper action canceled or failed")
	}
	return nil
}

type Session struct {
	conn      *net.UnixConn
	direct    *net.UnixConn
	sockets   sync.Mutex
	done      chan error
	lost      chan struct{}
	shared    bool
	closeOnce sync.Once
	closeErr  error
	FD        int
}

func Open(ctx context.Context, r Request) (*Session, error) {
	if err := r.validate(); err != nil {
		return nil, err
	}
	if Status() != "ready" {
		return nil, errors.New("network helper missing or outdated")
	}
	if c, err := guardedSocket(ctx, r.Guarded); err != nil {
		return nil, err
	} else if c != nil {
		return openSession(c, nil, r)
	} else if r.Guarded {
		return nil, errors.New("system guard lost")
	}
	token := rand.Text()
	path := socketPath(token)
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	defer os.Remove(dir)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(2 * time.Minute))
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	cmd, err := authorize(context.Background(), "session", token)
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); listener.Close() }()
	conn, err := listener.AcceptUnix()
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, errors.New("network authorization canceled or timed out")
	}
	return openSession(conn, done, r)
}

func openSession(conn *net.UnixConn, done chan error, r Request) (*Session, error) {
	s := &Session{conn: conn, done: done, FD: -1, lost: make(chan struct{})}
	if err := peer(conn, 0); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	err := json.NewEncoder(conn).Encode(r)
	if err == nil && r.Guarded && runtime.GOOS == "darwin" {
		s.direct, err = receiveChannel(conn)
	}
	if err == nil {
		s.FD, err = receive(conn)
	}
	if err != nil {
		_ = s.Close()
		return nil, errors.New("network helper could not create the interface")
	}
	return s, nil
}

func receiveChannel(conn *net.UnixConn) (*net.UnixConn, error) {
	fd, err := receive(conn)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "direct")
	defer file.Close()
	channel, err := net.FileConn(file)
	if err != nil {
		return nil, err
	}
	unixConn, ok := channel.(*net.UnixConn)
	if !ok {
		channel.Close()
		return nil, errors.New("invalid socket channel")
	}
	return unixConn, nil
}

func receive(conn *net.UnixConn) (int, error) {
	var data [1]byte
	control := make([]byte, unix.CmsgSpace(4))
	n, used, flags, _, err := conn.ReadMsgUnix(data[:], control)
	if err != nil {
		return -1, err
	}
	messages, err := unix.ParseSocketControlMessage(control[:used])
	if err != nil || len(messages) != 1 {
		return -1, errors.New("invalid descriptor message")
	}
	fds, err := unix.ParseUnixRights(&messages[0])
	if err != nil || len(fds) != 1 || fds[0] < 3 || n != 1 || data[0] != 1 || flags&(unix.MSG_TRUNC|unix.MSG_CTRUNC) != 0 {
		for _, fd := range fds {
			unix.Close(fd)
		}
		return -1, errors.New("invalid network descriptor")
	}
	unix.CloseOnExec(fds[0])
	return fds[0], nil
}

func (s *Session) Activate() error {
	s.conn.SetDeadline(time.Now().Add(35 * time.Second))
	if err := writeControl(s.conn, 2); err != nil {
		return err
	}
	if err := expect(s.conn, 3); err != nil {
		return errors.New("network helper could not apply routes or DNS")
	}
	s.conn.SetDeadline(time.Time{})
	if s.done == nil {
		s.done = make(chan error, 1)
		s.shared = true
	}
	go func() {
		err := expectFinalStatus(s.conn, 4)
		if s.shared {
			s.done <- err
		}
		close(s.lost)
	}()
	return nil
}

func (s *Session) Lost() <-chan struct{} { return s.lost }

func (s *Session) Close() error {
	// Both a process exit and a shared helper's final reply are delivered only once.
	s.closeOnce.Do(func() { s.closeErr = s.close() })
	return s.closeErr
}

func (s *Session) close() error {
	if s.direct != nil {
		s.direct.Close()
	}
	if s.FD >= 0 {
		unix.Close(s.FD)
		s.FD = -1
	}
	if s.done == nil {
		return s.conn.Close()
	}
	if s.shared {
		defer s.conn.Close()
		s.conn.CloseWrite()
	} else {
		s.conn.Close()
	}
	select {
	case err := <-s.done:
		return err
	case <-time.After(12 * time.Second):
		return errors.New("network cleanup timed out")
	}
}
