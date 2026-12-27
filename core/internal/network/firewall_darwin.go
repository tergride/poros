//go:build darwin && !ios

package network

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const guardAnchor = "com.apple/000.poros"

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

func (f *macFilter) apply(tun string, endpoints PFEndpoints) error {
	return f.applySession(tun, endpoints, 0)
}

func (f *macFilter) applySession(tun string, endpoints PFEndpoints, group uint32) error {
	rules, err := macSessionRules(f.uid, tun, endpoints, group)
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
		err = f.apply("", nil)
	}
	if err == nil && f.healthy() {
		// This is the only reset. Do not acknowledge activation before it returns.
		if _, err = pfctl("", "-F", "states"); err == nil && f.healthy() {
			return f, nil
		}
	}
	return nil, errors.Join(errors.New("could not confirm PF protection"), err, f.close())
}
