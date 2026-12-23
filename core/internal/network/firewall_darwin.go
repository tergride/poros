//go:build darwin && !ios

package network

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const guardAnchor = "com.apple/000.poros"

var validUtun = regexp.MustCompile("^utun[0-9]+$")
var pfReference = regexp.MustCompile(`(?i)token\s*:\s*([0-9]+)`)

func pfctl(input string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/sbin/pfctl", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	cmd.Dir = "/"
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("PF operation failed")
	}
	if args[0] == "-E" {
		return string(out) + stderr.String(), nil
	}
	return string(out), nil
}

func validEndpoint(endpoint netip.AddrPort) bool {
	a := endpoint.Addr()
	return a.IsGlobalUnicast() && !a.Is4In6() && a.Zone() == "" && endpoint.Port() != 0
}

// Exceptions never keep state. Removing an exception must also stop
// previously established connections without a second system-wide reset.
func macRules(uid uint32, tun string, server netip.AddrPort) (string, error) {
	if uid == 0 || (tun != "" && !validUtun.MatchString(tun)) || (server != (netip.AddrPort{}) && !validEndpoint(server)) {
		return "", errors.New("invalid PF policy")
	}
	var r strings.Builder
	r.WriteString("pass out quick on lo0 all no state\n")
	if tun != "" {
		fmt.Fprintf(&r, "pass out quick on %s all no state\n", tun)
	}
	if server.IsValid() {
		fmt.Fprintf(&r, "pass out quick proto { tcp udp } from any to %s port %d user %d no state\n", server.Addr(), server.Port(), uid)
	}
	fmt.Fprintf(&r, "pass out quick inet proto tcp from any to { 1.1.1.1 8.8.8.8 } port 443 user %d no state\n", uid)
	r.WriteString("block drop out quick proto { tcp udp } from any to any port { 53 853 }\n")
	r.WriteString("pass out quick inet from any to { 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16 224.0.0.0/4 255.255.255.255 } no state\n")
	r.WriteString("pass out quick inet6 from any to { fe80::/10 fc00::/7 ff00::/8 } no state\n")
	r.WriteString("block drop out quick all\n")
	return r.String(), nil
}

type macFilter struct {
	mu         sync.Mutex
	uid        uint32
	snapshot   string
	token      string
	pipe       io.WriteCloser
	exited     chan struct{}
	cleanupErr error
	closed     bool
}

func pfEnabled() bool {
	info, err := pfctl("", "-si")
	return err == nil && strings.Contains(info, "Status: Enabled")
}

func pfAttached() bool {
	root, err := pfctl("", "-sr")
	return err == nil && strings.Contains(root, `anchor "com.apple/*"`)
}

func clearPF(token string) error {
	_, err := pfctl("", "-a", guardAnchor, "-f", "-")
	_, release := pfctl("", "-X", token)
	return errors.Join(err, release)
}

// A separate root process sees EOF even after SIGKILL. It accepts no commands,
// interface names, rule text or paths from the unprivileged application.
func recoverPF(in io.Reader, out io.Writer) error {
	reader := bufio.NewReader(io.LimitReader(in, 64))
	line, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	token := strings.TrimSuffix(line, "\n")
	if _, err = strconv.ParseUint(token, 10, 64); err != nil {
		return err
	}
	if _, err = io.WriteString(out, "Y"); err == nil {
		_, _ = reader.ReadByte()
	}
	return clearPF(token)
}

func (f *macFilter) supervise(cmd *exec.Cmd) error {
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return err
	}
	f.pipe = in
	f.exited = make(chan struct{})
	ready := make(chan error, 1)
	go func() {
		ready <- expect(out, 'Y')
		f.cleanupErr = cmd.Wait()
		close(f.exited)
	}()
	if _, err = io.WriteString(in, f.token+"\n"); err != nil {
		return err
	}
	select {
	case err = <-ready:
		return err
	case <-time.After(4 * time.Second):
		return errors.New("PF recovery unavailable")
	}
}

func (f *macFilter) close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.pipe != nil {
		f.pipe.Close()
		select {
		case <-f.exited:
			if f.cleanupErr == nil {
				return nil
			}
		case <-time.After(7 * time.Second):
			return errors.New("PF cleanup timed out")
		}
	}
	return clearPF(f.token)
}

func (f *macFilter) apply(tun string, endpoint netip.AddrPort) error {
	rules, err := macRules(f.uid, tun, endpoint)
	if err != nil {
		return err
	}
	return f.load(rules, "block drop out quick all")
}

func (f *macFilter) load(rules, block string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return errors.New("PF filter closed")
	}
	select {
	case <-f.exited:
		return errors.New("PF recovery stopped")
	default:
	}
	if _, err := pfctl(rules, "-a", guardAnchor, "-f", "-"); err != nil {
		return err
	}
	snapshot, err := pfctl("", "-a", guardAnchor, "-sr")
	if err != nil || !strings.Contains(snapshot, block) {
		return errors.New("PF block missing")
	}
	f.snapshot = snapshot
	return nil
}

func (f *macFilter) healthy() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	select {
	case <-f.exited:
		return false
	default:
	}
	current, err := pfctl("", "-a", guardAnchor, "-sr")
	return err == nil && current != "" && current == f.snapshot && pfEnabled() && pfAttached()
}

func armPF(uid uint32) (*macFilter, error) {
	existing, err := pfctl("", "-a", guardAnchor, "-sr")
	if err != nil || existing != "" || !pfAttached() {
		return nil, errors.New("cannot attach isolated PF rules")
	}
	out, err := pfctl("", "-E")
	if err != nil {
		return nil, err
	}
	match := pfReference.FindStringSubmatch(out)
	if len(match) != 2 {
		return nil, errors.New("missing PF token")
	}
	f := &macFilter{uid: uid, token: match[1]}
	if err = f.supervise(exec.Command(installed, "pf-recovery")); err == nil {
		err = f.apply("", netip.AddrPort{})
	}
	if err == nil && f.healthy() {
		// This is the only reset. Do not acknowledge activation before it returns.
		if _, err = pfctl("", "-F", "states"); err == nil && f.healthy() {
			return f, nil
		}
	}
	return nil, errors.Join(errors.New("could not confirm PF protection"), err, f.close())
}
