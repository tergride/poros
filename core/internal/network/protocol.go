//go:build (linux && !android) || (darwin && !ios)

package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// Only numeric network parameters cross the privilege boundary. In particular
// the caller cannot select a device, a resolver, a command or a route gateway.
type Request struct {
	Guarded bool `json:"-"`
	MTU     uint32
	V4, V6  netip.Prefix
	Bypass  []netip.Prefix
}

func (r Request) validate() error {
	if r.MTU < 1280 || r.MTU > 9000 || len(r.Bypass) > 256 {
		return errors.New("invalid tunnel size or bypass count")
	}
	for i, p := range []netip.Prefix{r.V4, r.V6} {
		a := p.Addr()
		if !p.IsValid() || a.Is4() != (i == 0) || a.Is4In6() || !a.IsPrivate() ||
			p.Bits() < 1 || p.Bits() > a.BitLen()-2 || !p.Masked().Addr().IsPrivate() ||
			p.Masked().Addr() == a || !p.Contains(a.Next()) || !a.Next().IsPrivate() ||
			(a.Is4() && !p.Contains(a.Next().Next())) {
			return errors.New("TUN requires private IPv4 and IPv6 addresses with an available peer")
		}
	}
	for _, p := range r.Bypass {
		if !p.IsValid() || p.Bits() < 1 || p.Addr().Is4In6() || p != p.Masked() {
			return errors.New("invalid bypass prefix")
		}
	}
	return nil
}

func run(path string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	cmd.Dir = "/"
	return cmd.Run()
}

func peer(c *net.UnixConn, uid uint32) error {
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var ok bool
	if err = raw.Control(func(fd uintptr) { ok = checkPeer(int(fd), uid) }); err != nil {
		return err
	}
	if !ok {
		return errors.New("unexpected network peer")
	}
	return nil
}

var tokenPattern = regexp.MustCompile("^[A-Z2-7]{26}$")

func socketPath(token string) string { return "/tmp/poros-" + token + "/session" }

func Serve(token string) error {
	if os.Geteuid() != 0 || !tokenPattern.MatchString(token) {
		return errors.New("invalid session")
	}
	uid, err := caller()
	if err != nil || uid == 0 {
		return errors.New("invalid caller")
	}
	conn, err := net.DialTimeout("unix", socketPath(token), 4*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	c := conn.(*net.UnixConn)
	if err = peer(c, uid); err != nil {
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
	return serveSession(c, nil, nil)
}

func serveSession(c *net.UnixConn, prepare, allow func(string, *rollback) error) (result error) {
	c.SetDeadline(time.Now().Add(40 * time.Second))
	var r Request
	dec := json.NewDecoder(io.LimitReader(c, 16384))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return err
	}
	if err := r.validate(); err != nil {
		return err
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	for _, a := range addrs {
		prefix, err := netip.ParsePrefix(a.String())
		if err == nil && (prefix.Overlaps(r.V4) || prefix.Overlaps(r.V6)) {
			return errors.New("overlapping tunnel subnet")
		}
	}
	fd, name, err := device(r)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var access, cleanup rollback
	defer func() { result = errors.Join(result, access.undo(), cleanup.undo()) }()
	// Some clients start their handshake as soon as the reader gets its FD.
	// Keep routing and DNS unchanged until that reader confirms readiness.
	if prepare != nil {
		if err = prepare(name, &access); err != nil {
			return err
		}
	}
	if _, _, err = c.WriteMsgUnix([]byte{1}, unix.UnixRights(fd), nil); err != nil {
		return err
	}
	// Do not redirect traffic until the unprivileged packet reader is ready.
	if err = expect(c, 2); err != nil {
		return err
	}
	if err = activate(name, r, &cleanup); err != nil {
		return err
	}
	if allow != nil {
		if err = allow(name, &access); err != nil {
			return err
		}
	}
	if _, err = c.Write([]byte{3}); err != nil {
		return err
	}
	c.SetDeadline(time.Time{})
	// EOF also covers crashes. No more requests are accepted on this connection.
	var b [1]byte
	_, err = c.Read(b[:])
	if !errors.Is(err, io.EOF) {
		return errors.New("unexpected session data")
	}
	return nil
}

type rollback []func() error

func (u *rollback) add(f func() error) { *u = append(*u, f) }
func (u rollback) undo() error {
	var err error
	for i := len(u) - 1; i >= 0; i-- {
		err = errors.Join(err, u[i]())
	}
	return err
}
func expect(c io.Reader, b byte) error {
	var status [1]byte
	if _, err := io.ReadFull(c, status[:]); err != nil {
		return err
	}
	if status[0] != b {
		return fmt.Errorf("unexpected network status %d", status[0])
	}
	return nil
}
func mtu(r Request) string { return strconv.Itoa(int(r.MTU)) }
