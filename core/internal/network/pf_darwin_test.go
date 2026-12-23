//go:build darwin && !ios && poros_pf

package network

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Both ends are documentation addresses on a newly allocated utun. Nothing
// uses the default route, the system resolver, or an external server.
type pfLink struct {
	name          string
	local, remote [2]netip.Addr
	mu            sync.Mutex
	seen          map[pfProbe]int
}

type pfProbe struct {
	family int
	proto  string
	port   int
}

func (l *pfLink) count(p pfProbe) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seen[p]
}

func newPFLink(t *testing.T, v4, v6 string) *pfLink {
	t.Helper()
	r := Request{MTU: 1500, V4: netip.MustParsePrefix(v4), V6: netip.MustParsePrefix(v6)}
	fd, name, err := device(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Close(fd); err != nil {
			t.Error(err)
		}
		for range 40 {
			interfaces, err := net.Interfaces()
			if err != nil {
				t.Error(err)
				return
			}
			found := false
			for _, iface := range interfaces {
				if iface.Name == name {
					found = true
					break
				}
			}
			if !found {
				t.Logf("%s released", name)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Errorf("%s survived teardown", name)
	})
	if !regexp.MustCompile("^utun[0-9]+$").MatchString(name) {
		t.Fatal("unexpected interface name")
	}
	l := &pfLink{name: name, seen: make(map[pfProbe]int)}
	for i, prefix := range []netip.Prefix{r.V4, r.V6} {
		l.local[i] = prefix.Addr()
		l.remote[i] = prefix.Addr().Next()
		if i == 1 {
			if err := addRoute(name, prefix.Masked()); err != nil {
				t.Fatal("test IPv6 route:", err)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		route, err := exec.CommandContext(ctx, "/sbin/route", "-n", "get", []string{"-inet", "-inet6"}[i], l.remote[i].String()).Output()
		cancel()
		if err != nil || !strings.Contains(string(route), "interface: "+name+"\n") {
			t.Fatal("unexpected test route", i, err)
		}
	}
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 100000}); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- l.observe(fd, stop) }()
	t.Cleanup(func() {
		close(stop)
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("packet observer did not stop")
		}
	})
	return l
}

// Observe the actual outgoing packets, including TCP SYNs. For the two
// persistent TCP streams, reflect the segment to a local listener. Swapping
// source and destination leaves the IP and transport checksums unchanged.
func (l *pfLink) observe(fd int, stop <-chan struct{}) error {
	var buf [65536]byte
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		n, err := unix.Read(fd, buf[:])
		if err == unix.EAGAIN || err == unix.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if n < 4+20+8 {
			continue
		}
		b := buf[4:n]
		var i, off, addr, width int
		var proto byte
		switch b[0] >> 4 {
		case 4:
			off, addr, width, proto = int(b[0]&15)*4, 12, 4, b[9]
		case 6:
			if len(b) < 48 {
				continue
			}
			i, off, addr, width, proto = 1, 40, 8, 16, b[6]
		default:
			continue
		}
		if off+8 > len(b) {
			continue
		}
		src, dst := b[addr:addr+width], b[addr+width:addr+2*width]
		if !bytes.Equal(src, l.local[i].AsSlice()) || !bytes.Equal(dst, l.remote[i].AsSlice()) {
			continue
		}
		p := pfProbe{i, "udp", int(binary.BigEndian.Uint16(b[off+2:]))}
		if proto == unix.IPPROTO_TCP {
			p.proto = "tcp"
		} else if proto != unix.IPPROTO_UDP {
			continue
		}
		l.mu.Lock()
		l.seen[p]++
		l.mu.Unlock()
		localPort := binary.BigEndian.Uint16(b[off:])
		if p.proto == "tcp" && (p.port == 42043 || p.port == 42044 || localPort == 42043 || localPort == 42044) {
			copy(src, l.remote[i].AsSlice())
			copy(dst, l.local[i].AsSlice())
			if _, err := unix.Write(fd, buf[:n]); err != nil {
				return err
			}
		}
	}
}

func (l *pfLink) dial(p pfProbe, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout}
	ip := net.IP(l.local[p.family].AsSlice())
	if p.proto == "tcp" {
		d.LocalAddr = &net.TCPAddr{IP: ip}
	} else {
		d.LocalAddr = &net.UDPAddr{IP: ip}
	}
	return d.Dial(p.proto, net.JoinHostPort(l.remote[p.family].String(), strconv.Itoa(p.port)))
}

// Darwin can report a count greater than the buffer length for denied
// writes. Check packet delivery and PF counters independently of sendmsg.
func pfSend(t *testing.T, c net.Conn, marker byte) {
	t.Helper()
	raw, err := c.(syscall.Conn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var sent int
	var sendErr error
	err = raw.Control(func(fd uintptr) {
		sent, sendErr = unix.SendmsgN(int(fd), []byte{marker}, nil, nil, unix.MSG_DONTWAIT)
	})
	if err != nil {
		t.Fatal(err)
	}
	if sendErr != nil && sendErr != unix.EACCES && sendErr != unix.EPERM {
		t.Errorf("sendmsg: %v", sendErr)
	}
	if sendErr == nil && sent != 1 {
		t.Logf("sendmsg reported %d bytes for a one-byte probe", sent)
	}
}

func (l *pfLink) probe(t *testing.T, p pfProbe, want bool, anchor string) {
	t.Helper()
	var drops int
	if !want {
		drops = pfDrops(t, anchor)
	}
	before := l.count(p)
	c, err := l.dial(p, 180*time.Millisecond)
	if err == nil {
		if p.proto == "udp" {
			pfSend(t, c, 1)
		}
		c.Close()
	}
	time.Sleep(60 * time.Millisecond)
	seen := l.count(p) > before
	if !want && pfDrops(t, anchor) <= drops {
		t.Errorf("missing PF hit for IPv%d %s/%d", 4+2*p.family, p.proto, p.port)
	}
	if seen != want {
		t.Errorf("%s IPv%d %s/%d observed=%v want=%v (socket: %v)", l.name, 4+2*p.family, p.proto, p.port, seen, want, err)
	}
}

type pfStream struct{ sender, receiver net.Conn }

func (l *pfLink) stream(t, owner *testing.T, i, port int) pfStream {
	t.Helper()
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: l.local[i].AsSlice(), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(3 * time.Second))
	c, err := l.dial(pfProbe{i, "tcp", port}, 2*time.Second)
	if err != nil {
		t.Fatalf("establish TCP/%d on IPv%d: %v", port, 4+2*i, err)
	}
	owner.Cleanup(func() { c.Close() })
	peer, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	owner.Cleanup(func() { peer.Close() })
	return pfStream{c, peer}
}

func (s pfStream) transfer(t *testing.T, marker byte) bool {
	t.Helper()
	pfSend(t, s.sender, marker)
	s.receiver.SetReadDeadline(time.Now().Add(450 * time.Millisecond))
	var b [1]byte
	n, err := s.receiver.Read(b[:])
	if os.IsTimeout(err) {
		return false
	}
	if err != nil || n != 1 || b[0] != marker {
		t.Fatalf("unexpected stream result: %d %v", n, err)
	}
	return true
}

func pfCommand(t *testing.T, input string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/sbin/pfctl", args...)
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if args[0] == "-E" || args[0] == "-X" {
			t.Fatal("PF reference operation failed:", err)
		}
		t.Fatalf("pfctl %v: %v %s", args, err, stderr.String())
	}
	if args[0] == "-E" {
		return string(out) + stderr.String()
	}
	return string(out)
}

func pfDrops(t *testing.T, anchor string) int {
	t.Helper()
	stats := pfCommand(t, "", "-a", anchor, "-vvsr")
	total := 0
	for _, match := range regexp.MustCompile(`Packets:\s*([0-9]+)`).FindAllStringSubmatch(stats, -1) {
		n, err := strconv.Atoi(match[1])
		if err != nil {
			t.Fatal(err)
		}
		total += n
	}
	return total
}

func pfAnchor(t *testing.T, anchor string) func(string) {
	t.Helper()
	original := pfCommand(t, "", "-sr")
	if !strings.Contains(original, `anchor "com.apple/*"`) {
		t.Fatal("no active wildcard anchor; refusing to replace the system ruleset")
	}
	rules := func() string { return pfCommand(t, "", "-a", anchor, "-sr") }
	if rules() != "" {
		t.Fatal("test anchor already in use")
	}
	enabled := func() bool { return strings.Contains(pfCommand(t, "", "-si"), "Status: Enabled") }
	wasEnabled := enabled()
	token := regexp.MustCompile(`(?i)token\s*:\s*([0-9]+)`).FindStringSubmatch(pfCommand(t, "", "-E"))
	if len(token) != 2 {
		t.Fatal("missing PF reference token")
	}
	t.Cleanup(func() {
		pfCommand(t, "", "-X", token[1])
		if enabled() != wasEnabled || pfCommand(t, "", "-sr") != original {
			t.Error("PF status or root rules changed")
		} else {
			t.Log("PF status and root rules restored")
		}
	})
	load := func(text string) {
		pfCommand(t, text, "-a", anchor, "-f", "-")
		if (rules() == "") != (text == "") {
			t.Fatal("unexpected test anchor contents")
		}
	}
	t.Cleanup(func() {
		load("")
		t.Log("test anchor empty")
	})
	if !enabled() {
		t.Fatal("PF unavailable")
	}
	return load
}

func TestScopedPF(t *testing.T) {
	if os.Getenv("POROS_TEST_PF") != "github-hosted" || os.Geteuid() != 0 || os.Getenv("SUDO_UID") == "" {
		t.Fatal("requires sudo on a disposable hosted runner")
	}
	outside := newPFLink(t, "192.0.2.1/29", "2001:db8:1::1/64")
	tunnel := newPFLink(t, "198.51.100.1/29", "2001:db8:2::1/64")
	anchor := fmt.Sprintf("com.apple/poros-ci-%d", os.Getpid())
	load := pfAnchor(t, anchor)
	var seed, block strings.Builder
	for i, local := range outside.local {
		scope := fmt.Sprintf("out quick on %s inet%s proto { tcp udp } from %s to %s", outside.name, []string{"", "6"}[i], local, outside.remote[i])
		fmt.Fprintf(&seed, "pass %s port 42043 keep state\npass %s port 42044 no state\n", scope, scope)
		fmt.Fprintf(&block, "block drop out quick on %s inet%s proto { tcp udp } from %s to %s port { 53 853 42041 42043 42044 }\n", outside.name, []string{"", "6"}[i], local, outside.remote[i])
	}
	// 42041 models direct traffic, 42042 a permitted LAN service. Check
	// positive controls on the same links before and after each denial.
	matrix := func(t *testing.T, blocked bool) {
		for i := range 2 {
			for _, proto := range []string{"tcp", "udp"} {
				for _, port := range []int{53, 853, 42041, 42042} {
					outside.probe(t, pfProbe{i, proto, port}, !blocked || port == 42042, anchor)
				}
				tunnel.probe(t, pfProbe{i, proto, 42041}, true, anchor)
			}
		}
	}
	load(seed.String())
	if !t.Run("baseline", func(t *testing.T) { matrix(t, false) }) {
		t.Fatal("inconclusive baseline")
	}
	owner := t // Keep both sockets open across the anchor replacement.
	streams := map[pfProbe]pfStream{}
	datagrams := map[pfProbe]net.Conn{}
	for i := range 2 {
		for _, port := range []int{42043, 42044} {
			u := pfProbe{i, "udp", port}
			c, err := outside.dial(u, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Close() })
			pfSend(t, c, 1)
			datagrams[u] = c
			p := pfProbe{i, "tcp", port}
			t.Run(fmt.Sprintf("connect-IPv%d-%d", 4+i*2, port), func(t *testing.T) {
				s := outside.stream(t, owner, i, port)
				if !s.transfer(t, 1) {
					t.Fatal("preexisting stream failed baseline")
				}
				streams[p] = s
			})
		}
	}
	time.Sleep(100 * time.Millisecond)
	for p := range datagrams {
		if outside.count(p) == 0 {
			t.Errorf("preexisting UDP failed baseline: %v", p)
		}
	}
	checkStates := func(want bool) {
		states := pfCommand(t, "", "-ss")
		for p := range datagrams {
			for _, proto := range []string{"tcp", "udp"} {
				found := false
				for line := range strings.Lines(states) {
					if strings.Contains(line, proto+" ") && strings.Contains(line, outside.remote[p.family].String()) && strings.Contains(line, strconv.Itoa(p.port)) {
						found = true
					}
				}
				if found != (want && p.port == 42043) {
					t.Errorf("unexpected IPv%d %s/%d PF state: %v", 4+2*p.family, proto, p.port, found)
				}
			}
		}
	}
	checkStates(true)
	load(block.String())
	t.Run("block", func(t *testing.T) {
		before := pfDrops(t, anchor)
		matrix(t, true)
		drops := pfDrops(t, anchor) - before
		t.Logf("PF blocked %d packets for new flows", drops)
		if drops < 12 {
			t.Error("expected a PF hit for each denied combination of family, protocol and port")
		}
	})
	t.Run("existing", func(t *testing.T) {
		beforeDrops := pfDrops(t, anchor)
		for p, s := range streams {
			received := s.transfer(t, 2)
			t.Logf("established IPv%d TCP tracked=%v delivered=%v", 4+2*p.family, p.port == 42043, received)
			if received {
				t.Errorf("existing IPv%d TCP/%d bypassed the block", 4+2*p.family, p.port)
			}
		}
		for p, c := range datagrams {
			before := outside.count(p)
			pfSend(t, c, 2)
			time.Sleep(100 * time.Millisecond)
			received := outside.count(p) > before
			t.Logf("established IPv%d UDP tracked=%v delivered=%v", 4+2*p.family, p.port == 42043, received)
			if received {
				t.Errorf("existing IPv%d UDP/%d bypassed the block", 4+2*p.family, p.port)
			}
		}
		drops := pfDrops(t, anchor) - beforeDrops
		t.Logf("PF blocked %d packets for preexisting flows", drops)
		if drops < 4 {
			t.Error("missing block counters for untracked flows")
		}
	})
	// A diagnostic comparison only. Never purge the global state table or
	// target any host other than the two ends of our disposable test link.
	for i := range 2 {
		pfCommand(t, "", "-k", outside.local[i].String(), "-k", outside.remote[i].String())
	}
	checkStates(false)
	t.Run("after-pair-removal", func(t *testing.T) {
		beforeDrops := pfDrops(t, anchor)
		for p, s := range streams {
			if p.port == 42043 && s.transfer(t, 3) {
				t.Errorf("tracked IPv%d TCP still delivered", 4+2*p.family)
			}
		}
		for p, c := range datagrams {
			if p.port == 42043 {
				before := outside.count(p)
				pfSend(t, c, 3)
				time.Sleep(100 * time.Millisecond)
				if outside.count(p) > before {
					t.Errorf("tracked IPv%d UDP still delivered", 4+2*p.family)
				}
			}
		}
		drops := pfDrops(t, anchor) - beforeDrops
		t.Logf("PF blocked %d packets after test state removal", drops)
		if drops < 4 {
			t.Error("missing block counters after removing test states")
		}
	})
	load("")
	t.Run("restore", func(t *testing.T) { matrix(t, false) })
}
