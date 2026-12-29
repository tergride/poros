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
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	markers       [2][3]int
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
		if p.proto == "udp" && p.port == 42043 && off+8 < len(b) {
			if marker := b[off+8]; marker >= pfBefore && marker <= pfReady {
				l.markers[i][marker-pfBefore]++
			}
		}
		l.mu.Unlock()
		localPort := binary.BigEndian.Uint16(b[off:])
		if p.proto == "tcp" && ((p.port >= 42043 && p.port <= 42045) || (localPort >= 42043 && localPort <= 42045)) {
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
func sendMarker(c net.Conn, marker byte) error {
	raw, err := c.(syscall.Conn).SyscallConn()
	if err != nil {
		return err
	}
	var sendErr error
	if err = raw.Control(func(fd uintptr) {
		_, sendErr = unix.SendmsgN(int(fd), []byte{marker}, nil, nil, unix.MSG_DONTWAIT)
	}); err != nil {
		return err
	}
	if sendErr == unix.EACCES || sendErr == unix.EPERM {
		return nil
	}
	return sendErr
}

func pfSend(t *testing.T, c net.Conn, marker byte) {
	t.Helper()
	if err := sendMarker(c, marker); err != nil {
		t.Errorf("sendmsg: %v", err)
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

// Phase markers distinguish packets that were already queued on utun from
// datagrams sent after the rules changed and after state removal returned.
const (
	pfBefore = 10 + iota
	pfChanging
	pfReady
)

func (l *pfLink) transition(t *testing.T, conns map[pfProbe]net.Conn, install, clear func()) int {
	t.Helper()
	var phase atomic.Uint32
	phase.Store(pfBefore)
	var attempts [3]int
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(500 * time.Microsecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				current := phase.Load()
				for family := range 2 {
					c := conns[pfProbe{family, "udp", 42043}]
					if err := sendMarker(c, byte(current)); err != nil {
						t.Errorf("continuous UDP: %v", err)
						return
					}
				}
				attempts[current-pfBefore]++
			}
		}
	}()
	defer func() {
		if stop != nil {
			close(stop)
			<-done
		}
	}()
	time.Sleep(60 * time.Millisecond)
	install()
	start := time.Now()
	phase.Store(pfChanging)
	clear()
	phase.Store(pfReady)
	elapsed := time.Since(start)
	time.Sleep(120 * time.Millisecond)
	close(stop)
	<-done
	stop = nil
	time.Sleep(50 * time.Millisecond)
	l.mu.Lock()
	defer l.mu.Unlock()
	var delivered int
	for i, counts := range l.markers {
		t.Logf("IPv%d UDP sent=%v delivered=%v (before, switching, ready), removal=%v", 4+2*i, attempts, counts, elapsed)
		if counts[0] == 0 || attempts[2] == 0 || attempts[1] == 0 {
			t.Error("inconclusive continuous control")
		}
		if counts[2] != 0 {
			t.Error("traffic delivered after state removal")
		}
		delivered += counts[1]
	}
	return delivered
}

func pfHasState(states string, remote netip.Addr, proto string, port int) bool {
	for line := range strings.Lines(states) {
		if strings.Contains(line, proto+" ") && strings.Contains(line, remote.String()) && strings.Contains(line, strconv.Itoa(port)) {
			return true
		}
	}
	return false
}

// Never flush a runner's management connections. This experiment is valid
// only on a fresh VM with no PF states outside the two synthetic links.
func pfOnlyTestStates(t *testing.T, links ...*pfLink) {
	t.Helper()
	for line := range strings.Lines(pfCommand(t, "", "-ss")) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		owned := false
		for _, l := range links {
			for i, addr := range l.local {
				if strings.Contains(line, addr.String()) && strings.Contains(line, l.remote[i].String()) &&
					(strings.Contains(line, "42043") || strings.Contains(line, "42045")) {
					owned = true
				}
			}
		}
		if !owned {
			t.Fatal("unrelated PF state found; refusing global experiment")
		}
	}
}

func TestScopedPF(t *testing.T) {
	if os.Getenv("POROS_TEST_PF") != "github-hosted" || os.Geteuid() != 0 || os.Getenv("SUDO_UID") == "" {
		t.Fatal("requires sudo on a disposable hosted runner")
	}
	if !t.Run("peers", testPFPeers) {
		t.Error("guard peer verification failed")
	}
	if !t.Run("policy", testPFPolicy) {
		t.Fatal("guard policy controls failed")
	}
	var fallback bool
	if !t.Run("selective", func(t *testing.T) {
		fallback = exercisePF(t, false)
	}) {
		t.Fatal("inconclusive selective experiment")
	}
	if !fallback {
		t.Log("selective removal preserved neighboring states and blocked transition traffic")
		return
	}
	t.Log("selective removal rejected; checking explicit fallback")
	if os.Getenv("POROS_PF_FALLBACK") != "disposable-vm" {
		t.Fatal("global experiment not enabled")
	}
	t.Run("global", func(t *testing.T) {
		if exercisePF(t, true) {
			t.Log("global reset is not atomic; protection can only be reported after successful removal")
		}
	})
}

func exercisePF(t *testing.T, global bool) bool {
	outside := newPFLink(t, "192.0.2.1/29", "2001:db8:1::1/64")
	tunnel := newPFLink(t, "198.51.100.1/29", "2001:db8:2::1/64")
	anchor := fmt.Sprintf("com.apple/poros-ci-%d", os.Getpid())
	load := pfAnchor(t, anchor)
	var seed, block strings.Builder
	for i, local := range outside.local {
		scope := fmt.Sprintf("out quick on %s inet%s proto { tcp udp } from %s to %s", outside.name, []string{"", "6"}[i], local, outside.remote[i])
		fmt.Fprintf(&seed, "pass %s port { 42043 42045 } keep state\npass %s port 42044 no state\n", scope, scope)
		fmt.Fprintf(&seed, "pass out quick on %s inet%s proto { tcp udp } from %s to %s port 42045 keep state\n", tunnel.name, []string{"", "6"}[i], tunnel.local[i], tunnel.remote[i])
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
	// Keep an allowed service on the exact same address pair and a control
	// on an independent interface. Check both the PF entry and the socket.
	type neighbor struct {
		link   *pfLink
		family int
		tcp    pfStream
		udp    net.Conn
	}
	var neighbors []neighbor
	for _, l := range []*pfLink{outside, tunnel} {
		for i := range 2 {
			s := l.stream(t, t, i, 42045)
			if !s.transfer(t, 1) {
				t.Fatal("allowed stream failed baseline")
			}
			c, err := l.dial(pfProbe{i, "udp", 42045}, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Close() })
			pfSend(t, c, 1)
			neighbors = append(neighbors, neighbor{l, i, s, c})
		}
	}
	time.Sleep(100 * time.Millisecond)
	if t.Failed() {
		t.Fatal("missing initial controls")
	}
	for p := range datagrams {
		if outside.count(p) == 0 {
			t.Fatal("preexisting UDP failed baseline", p)
		}
	}
	states := pfCommand(t, "", "-ss")
	for i := range 2 {
		for _, proto := range []string{"tcp", "udp"} {
			if !pfHasState(states, outside.remote[i], proto, 42043) || pfHasState(states, outside.remote[i], proto, 42044) {
				t.Fatal("tracked and untracked controls were not established")
			}
			for _, l := range []*pfLink{outside, tunnel} {
				if !pfHasState(states, l.remote[i], proto, 42045) {
					t.Fatal("neighbor state missing before removal")
				}
			}
		}
	}
	if global {
		pfOnlyTestStates(t, outside, tunnel)
	}
	leaked := outside.transition(t, datagrams, func() { load(block.String()) }, func() {
		if global {
			pfOnlyTestStates(t, outside, tunnel)
			pfCommand(t, "", "-F", "states")
		} else {
			for i := range 2 {
				pfCommand(t, "", "-k", outside.local[i].String(), "-k", outside.remote[i].String())
			}
		}
	})
	states = pfCommand(t, "", "-ss")
	var lost int
	for i := range 2 {
		for _, proto := range []string{"tcp", "udp"} {
			if pfHasState(states, outside.remote[i], proto, 42043) {
				t.Error("targeted PF state survived removal")
			}
			if !pfHasState(states, outside.remote[i], proto, 42045) {
				lost++
			}
			if pfHasState(states, tunnel.remote[i], proto, 42045) == global {
				t.Error("unexpected state on independent link")
			}
		}
	}
	t.Logf("global=%v neighboring states removed=%d/4 transition deliveries=%d", global, lost, leaked)
	t.Run("permitted", func(t *testing.T) {
		for _, n := range neighbors {
			if !n.tcp.transfer(t, 2) {
				t.Error("allowed TCP delivery failed")
			}
			p := pfProbe{n.family, "udp", 42045}
			before := n.link.count(p)
			pfSend(t, n.udp, 2)
			time.Sleep(60 * time.Millisecond)
			if n.link.count(p) <= before {
				t.Error("allowed UDP delivery failed")
			}
		}
	})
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
		if drops < 8 {
			t.Error("missing block counters for existing flows")
		}
	})
	for i := range 2 {
		pfCommand(t, "", "-k", tunnel.local[i].String(), "-k", tunnel.remote[i].String())
	}
	load("")
	t.Run("restore", func(t *testing.T) { matrix(t, false) })
	if global {
		if lost != 4 {
			t.Error("expected all test states to be removed")
		}
		return leaked > 0
	}
	return leaked > 0 || lost > 0
}

// The full policy is syntax-checked only. All live rules below bind to
// the disposable device so the runner keeps its management connection.
func testPFPolicy(t *testing.T) {
	uid, err := strconv.ParseUint(os.Getenv("SUDO_UID"), 10, 32)
	if err != nil || uid == 0 {
		t.Fatal("missing test user")
	}
	l := newPFLink(t, "192.0.2.1/29", "2001:db8:1::1/64")
	if pfCommand(t, "", "-a", guardAnchor, "-sr") != "" {
		t.Fatal("guard anchor busy")
	}
	original := pfEnabled()
	root := pfCommand(t, "", "-sr")
	for _, endpoints := range []PFEndpoints{nil, testPFEndpoints()} {
		rules, err := macSessionRules(uint32(uid), l.name, endpoints, sessionGroupBase)
		if err != nil {
			t.Fatal(err)
		}
		pfCommand(t, rules, "-a", guardAnchor, "-n", "-f", "-")
	}
	if _, err := macRules(uint32(uid), "utun1\npass all", nil); err == nil {
		t.Fatal("unsafe interface")
	}
	if _, err := macRules(uint32(uid), l.name, PFEndpoints{{netip.MustParseAddrPort("[fe80::1%en0]:443"), "udp"}}); err == nil {
		t.Fatal("unsafe endpoint")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	owner := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPFProbeProcess$")
	owner.Env = append(os.Environ(), "POROS_PF_PROBE=owner", "POROS_PF_IF="+l.name)
	owner.Stderr = os.Stderr
	out, err := owner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = owner.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if owner.ProcessState == nil {
			_ = owner.Process.Kill()
			_ = owner.Wait()
		}
	}()
	if expect(out, 'Y') != nil {
		t.Fatal("guard owner did not start")
	}
	if !pfEnabled() {
		t.Fatal("PF not enabled")
	}
	// A new process with the same UID on a different port is still denied.
	p := pfProbe{0, "udp", 42041}
	l.probe(t, p, false, guardAnchor)
	before := l.count(p)
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range pair {
		unix.CloseOnExec(fd)
	}
	requests := os.NewFile(uintptr(pair[0]), "requests")
	replies := os.NewFile(uintptr(pair[1]), "replies")
	defer requests.Close()
	defer replies.Close()
	supplier := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPFProbeProcess$")
	supplier.Env = append(os.Environ(), "POROS_PF_PROBE=sockets")
	supplier.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: sessionGroupBase}}
	supplier.ExtraFiles = []*os.File{requests}
	supplier.Stderr = os.Stderr
	if err := supplier.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = supplier.Process.Kill()
		_ = supplier.Wait()
	}()
	requests.Close()
	client := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPFProbeProcess$")
	client.ExtraFiles = []*os.File{replies}
	client.Stderr = os.Stderr
	client.Env = append(os.Environ(), "POROS_PF_PROBE=core")
	client.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: 20}}
	ctrl, err := client.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = client.Start(); err != nil {
		t.Fatal(err)
	}
	if expect(ctrl, 'Y') != nil {
		_ = client.Process.Kill()
		_ = client.Wait()
		t.Fatal("core control failed")
	}
	if err = client.Process.Kill(); err != nil {
		t.Error(err)
	}
	_ = client.Wait()
	time.Sleep(80 * time.Millisecond)
	if l.count(p) <= before || l.count(pfProbe{0, "udp", 42042}) != 0 ||
		l.count(pfProbe{1, "udp", 42046}) == 0 || l.count(pfProbe{1, "udp", 42041}) != 0 {
		t.Error("wrong UID, protocol or destination exception")
	}
	for family := range 2 {
		if got := l.count(pfProbe{family, "udp", 42047}); got != 1 {
			t.Errorf("family %d: expected only the direct socket to pass, got %d packets", family, got)
		}
	}
	if l.count(pfProbe{0, "tcp", 42048}) == 0 {
		t.Error("no direct TCP SYN")
	}
	l.probe(t, p, false, guardAnchor)
	t.Log("block survived core termination")
	if err = owner.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = owner.Wait()
	for range 60 {
		if pfCommand(t, "", "-a", guardAnchor, "-sr") == "" && pfEnabled() == original {
			if pfCommand(t, "", "-sr") != root {
				t.Error("root rules changed")
			}
			l.probe(t, p, true, guardAnchor)
			t.Log("PF recovery completed after owner termination")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("PF recovery failed")
}

// Exercise the real credentials and parent checks without authorizing a system reset.
func testPFPeers(t *testing.T) {
	uid, err := strconv.ParseUint(os.Getenv("SUDO_UID"), 10, 32)
	if err != nil || uid == 0 {
		t.Fatal("missing test user")
	}
	dir, err := os.MkdirTemp("/tmp", "pf-peer-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	path := filepath.Join(dir, "guard.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if os.Chmod(path, 0600) != nil || os.Chown(path, int(uid), -1) != nil || os.Chmod(dir, 0711) != nil {
		t.Fatal("cannot protect test socket")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	window := exec.CommandContext(ctx, filepath.Join(filepath.Dir(os.Args[0]), "Poros"), "-test.run=^TestPFProbeProcess$")
	window.Env = append(os.Environ(), "POROS_PF_PROBE=window", "POROS_PF_SOCKET="+path)
	window.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: 20}}
	window.Stdout, window.Stderr = os.Stdout, os.Stderr
	if err := window.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if window.ProcessState == nil {
			cancel()
			_ = window.Wait()
		}
	}()
	listener.SetDeadline(time.Now().Add(6 * time.Second))
	c, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	g := &macGuardServer{uid: uint32(uid), window: window.Process.Pid}
	if _, err := macProcess(g.window, g.uid, "Poros"); err != nil {
		t.Fatal(err)
	}
	if g.clientPID(c) <= 1 || expect(c, 'A') != nil {
		t.Fatal("core not recognized")
	}
	g.window++
	if g.clientPID(c) != 0 {
		t.Fatal("unexpected parent accepted")
	}
	if _, err = c.Write([]byte{'Y'}); err != nil || window.Wait() != nil {
		t.Fatal("guard handshake failed")
	}
}

func TestPFProbeProcess(t *testing.T) {
	if os.Getenv("POROS_TEST_PF") != "github-hosted" {
		t.Skip("requires disposable VM")
	}
	switch os.Getenv("POROS_PF_PROBE") {
	case "window":
		if os.Geteuid() == 0 {
			t.Fatal("window must be unprivileged")
		}
		child := exec.Command(filepath.Join(filepath.Dir(os.Args[0]), "PorosCore"), "-test.run=^TestPFProbeProcess$")
		child.Env = append(os.Environ(), "POROS_PF_PROBE=peer")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
		return
	case "peer":
		c, err := dialGuard(os.Getenv("POROS_PF_SOCKET"), 'A')
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(4 * time.Second))
		if err := expect(c, 'Y'); err != nil {
			t.Fatal(err)
		}
		return
	case "cleanup":
		if recoverPF(os.Stdin, os.Stdout) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	case "owner":
		name := os.Getenv("POROS_PF_IF")
		uid, err := strconv.ParseUint(os.Getenv("SUDO_UID"), 10, 32)
		if err != nil || uid == 0 || !validUtun.MatchString(name) || os.Geteuid() != 0 {
			t.Fatal("unexpected owner")
		}
		token := pfReference.FindStringSubmatch(pfCommand(t, "", "-E"))
		if len(token) != 2 {
			t.Fatal("missing reference")
		}
		f := &macFilter{uid: uint32(uid), token: token[1]}
		defer f.close()
		watcher := exec.Command(os.Args[0], "-test.run=^TestPFProbeProcess$")
		watcher.Env = append(os.Environ(), "POROS_PF_PROBE=cleanup")
		if err = f.supervise(watcher); err != nil {
			t.Fatal(err)
		}
		rules, err := macSessionRules(uint32(uid), name, testPFEndpoints(), sessionGroupBase)
		if err != nil {
			t.Fatal(err)
		}
		var scoped strings.Builder
		for line := range strings.Lines(rules) {
			if strings.Contains(line, " on lo0 ") || strings.Contains(line, " on "+name+" ") {
				continue
			}
			if !strings.Contains(line, " out quick ") {
				t.Fatal("cannot scope rule")
			}
			scoped.WriteString(strings.Replace(line, " out quick ", " out quick on "+name+" ", 1))
		}
		if err := f.load(scoped.String(), "block drop out quick on "+name+" all"); err != nil {
			t.Fatal(err)
		}
		if !f.healthy() {
			t.Fatal("unhealthy policy")
		}
	case "sockets":
		if err := serveSockets(); err != nil {
			os.Exit(1)
		}
		return
	case "core":
		if os.Geteuid() == 0 {
			t.Fatal("expected an unprivileged user")
		}
		file := os.NewFile(3, "direct")
		channel, err := net.FileConn(file)
		file.Close()
		if err != nil || expect(channel, 'Y') != nil {
			t.Fatal("direct socket supplier unavailable")
		}
		s := &Session{direct: channel.(*net.UnixConn)}
		defer channel.Close()
		d := net.Dialer{Control: s.DirectSocket, Timeout: 300 * time.Millisecond}
		for _, target := range []string{"192.0.2.2:42047", "[2001:db8:1::2]:42047"} {
			c, err := d.Dial("udp", target)
			if err != nil {
				t.Fatal(err)
			}
			pfSend(t, c, 1)
			c.Close()
		}
		if c, _ := d.Dial("tcp", "192.0.2.2:42048"); c != nil {
			c.Close()
		}
		for _, target := range []string{"192.0.2.2:42041", "192.0.2.2:42042", "[2001:db8:1::2]:42046", "[2001:db8:1::2]:42041", "192.0.2.2:42047", "[2001:db8:1::2]:42047"} {
			c, err := net.DialTimeout("udp", target, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			pfSend(t, c, 1)
			c.Close()
		}
	default:
		t.Skip("not a probe process")
	}
	_, _ = os.Stdout.Write([]byte{'Y'})
	time.Sleep(20 * time.Second)
}
