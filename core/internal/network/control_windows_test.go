//go:build windows && amd64 && poros_tun_service

package network

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"reflect"
	"syscall"
	"testing"
	"time"

	"PorosCore/internal/wintunring"
)

func request() TunnelRequest {
	return TunnelRequest{
		Request: Request{
			MTU: 1500, V4: netip.MustParsePrefix("172.19.1.1/24"), V6: netip.MustParsePrefix("fdfe:dcba:9877::1/96"),
			Bypass: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("ff00::/8")},
		},
		Strict:    true,
		Resolvers: []Resolver{{netip.MustParseAddr("192.168.0.1"), ResolverTCP}, {netip.MustParseAddr("2001:db8::1"), ResolverUDP}},
	}
}

func TestTunnelRequest(t *testing.T) {
	for _, guard := range []bool{false, true} {
		r := request()
		r.Guarded = guard
		b, err := r.encode()
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodeRequest(b)
		if err != nil || !reflect.DeepEqual(got, r) {
			t.Fatalf("round trip: %+v %v", got, err)
		}
		for _, n := range []int{0, networkHeader - 1, len(b) - 1} {
			if _, err := decodeRequest(b[:n]); err == nil {
				t.Fatal("truncated policy accepted")
			}
		}
		for _, i := range []int{2, 3, 20, len(b) - 1} {
			bad := bytes.Clone(b)
			bad[i] = 255
			if _, err := decodeRequest(bad); err == nil {
				t.Fatalf("invalid byte at %d", i)
			}
		}
		b[2] &^= 1
		if _, err := decodeRequest(b); err == nil {
			t.Fatal("resolver exceptions without strict routing")
		}
	}
}

func TestTunnelPolicyBoundaries(t *testing.T) {
	for _, s := range []string{"0.0.0.0", "127.0.0.1", "169.254.1.2", "::1", "ff02::1", "::ffff:192.0.2.1", "172.19.1.2", "fdfe:dcba:9877::2", "fd00::1%12", "255.255.255.255"} {
		r := request()
		r.Resolvers[0].Address = netip.MustParseAddr(s)
		if _, err := r.encode(); err == nil {
			t.Fatalf("unsafe resolver %s", s)
		}
	}
	for i, change := range []func(*TunnelRequest){
		func(r *TunnelRequest) { r.V4 = netip.MustParsePrefix("192.0.2.1/24") },
		func(r *TunnelRequest) { r.V4 = netip.MustParsePrefix("10.0.0.254/24") },
		func(r *TunnelRequest) { r.V6 = netip.MustParsePrefix("fd00::1/127") },
		func(r *TunnelRequest) { r.MTU = 1<<16 + 1500 },
		func(r *TunnelRequest) { r.Bypass[0] = netip.MustParsePrefix("0.0.0.0/0") },
		func(r *TunnelRequest) { r.Bypass[0] = netip.MustParsePrefix("192.0.2.1/24") },
		func(r *TunnelRequest) { r.Bypass = make([]netip.Prefix, 257) },
		func(r *TunnelRequest) { r.Resolvers = make([]Resolver, maxResolvers+1) },
		func(r *TunnelRequest) { r.Resolvers = append(r.Resolvers, r.Resolvers[0]) },
		func(r *TunnelRequest) { r.Resolvers[0].Protocol = 0 },
	} {
		r := request()
		change(&r)
		if _, err := r.encode(); err == nil {
			t.Fatalf("invalid policy %d", i)
		}
	}
}

func TestServicePhaseErrors(t *testing.T) {
	for code := failedUplink; code <= failedVerify; code++ {
		op, wrong := prepare, activate
		if code >= failedConfigure {
			op, wrong = wrong, op
		}
		phase := code.err()
		wrapped := errors.Join(phase, errors.New("private adapter details"))
		if !errors.Is(phase, ErrService) || resultCode(wrapped) != code || resultCode(errors.Join(ErrCleanup, wrapped)) != incomplete {
			t.Fatalf("incorrect failure for %d", code)
		}
		m := message{op: op, id: ticket{1}, code: resultCode(wrapped)}
		var b bytes.Buffer
		if err := m.write(&b, true); err != nil || b.Len() != controlHeader {
			t.Fatal("expected a status-only response")
		}
		response, err := readMessage(&b, true)
		if err != nil || response.code.err() != phase {
			t.Fatal("missing service phase")
		}
		m.data = failureData(m.code, errors.Join(wrapped, syscall.Errno(183)))
		if err := m.write(&b, true); err != nil || b.Len() != controlHeader+4 {
			t.Fatal("expected a bounded system code")
		}
		response, err = readMessage(&b, true)
		if err != nil {
			t.Fatal(err)
		}
		data, cause := response.result()
		if data != nil || !errors.Is(cause, phase) || cause.Error() != phase.Error()+" (Windows 0x000000b7)" {
			t.Fatal("driver error was not redacted")
		}
		if m.validSize(3, true) || m.validSize(5, true) {
			t.Fatal("invalid diagnostic length")
		}
		m.op = wrong
		if m.validSize(0, true) {
			t.Fatal("accepted a failure from the wrong phase")
		}
	}
}

func TestControlFrame(t *testing.T) {
	var b bytes.Buffer
	if err := (message{op: hello}).write(&b, false); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 4, 6, 7, 8, 24} {
		v := bytes.Clone(b.Bytes())
		v[i]++
		if _, err := readMessage(bytes.NewReader(v), false); !errors.Is(err, ErrProtocol) {
			t.Fatalf("byte %d: %v", i, err)
		}
	}
	v := bytes.Clone(b.Bytes())
	v[6] = byte(prepare)
	v[8] = 1
	binary.LittleEndian.PutUint16(v[24:], 0xffff)
	if _, err := readMessage(bytes.NewReader(v), false); err != ErrProtocol {
		t.Fatal("oversized frame")
	}
	binary.LittleEndian.PutUint16(v[24:], uint16(grantSize))
	if _, err := readMessage(bytes.NewReader(v), true); err != io.ErrUnexpectedEOF {
		t.Fatal("missing payload treated as a lost reply")
	}
	v[6] = byte(release)
	binary.LittleEndian.PutUint16(v[24:], 0)
	if _, err := readMessage(bytes.NewReader(v[:len(v)-1]), false); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	for _, g := range []wintunring.Grant{{0, 1, 2}, {1, 2, 1}, {1, 2, ^uint64(0)}} {
		if _, err := decodeGrant(encodeGrant(g)); err == nil {
			t.Fatal("malformed handles")
		}
	}
}

type fakeLease struct {
	activations, closes int
	fail, dirty         bool
	lost                chan struct{}
	onClose             func()
	pending             AdapterPresent
}

func (l *fakeLease) Activate() error {
	l.activations++
	if l.fail {
		return errors.New("private adapter details")
	}
	return nil
}
func (l *fakeLease) Lost() <-chan struct{} { return l.lost }
func (l *fakeLease) Release() (AdapterPresent, error) {
	l.closes++
	if l.onClose != nil {
		l.onClose()
	}
	if l.dirty {
		return l.pending, errors.New("private cleanup details")
	}
	return l.pending, nil
}

func connect(t *testing.T, s *Server, l *fakeLease) (net.Conn, func() error) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	done := make(chan error, 1)
	go func() {
		done <- s.Serve(b, func(r TunnelRequest) (Lease, wintunring.Grant, error) {
			if l == nil {
				return nil, wintunring.Grant{}, ErrUnsupported
			}
			return l, wintunring.Grant{8, 12, 16}, nil
		}, nil)
	}()
	return a, func() error {
		t.Helper()
		select {
		case err := <-done:
			return err
		case <-time.After(2 * time.Second):
			t.Fatal("cleanup timed out")
			return nil
		}
	}
}

func openChannel(t *testing.T, s *Server, l *fakeLease) (*channel, func() error) {
	t.Helper()
	conn, wait := connect(t, s, l)
	c, g, err := claim(t.Context(), conn, request())
	if err != nil || g != (wintunring.Grant{8, 12, 16}) {
		t.Fatalf("claim: %v %v", g, err)
	}
	return c, wait
}

func TestExclusiveLease(t *testing.T) {
	var s Server
	l := new(fakeLease)
	c, wait := openChannel(t, &s, l)
	if err := c.start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.ReserveMaintenance() {
		t.Fatal("maintenance interrupted an active tunnel")
	}
	conn, waitOther := connect(t, &s, nil)
	if _, _, err := claim(t.Context(), conn, request()); err != ErrBusy {
		t.Fatalf("busy: %v", err)
	}
	waitOther()
	if err := c.close(); err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil || l.activations != 1 || l.closes != 1 {
		t.Fatalf("%v %+v", err, l)
	}
	next, end := openChannel(t, &s, new(fakeLease))
	if next.id == c.id || c.close() != nil || s.status(false) != ErrBusy {
		t.Fatal("old stop affected a new lease")
	}
	if err := next.close(); err != nil {
		t.Fatal(err)
	}
	if err := end(); err != nil || s.status(false) != nil {
		t.Fatal("abort before activation failed")
	}
	if !s.ReserveMaintenance() || s.status(true) != ErrBusy {
		t.Fatal("a client raced past service maintenance")
	}
}

func TestControlAbort(t *testing.T) {
	for _, op := range []operation{prepare, activate, release} {
		var s Server
		l := new(fakeLease)
		c, wait := openChannel(t, &s, l)
		m := message{op: op, id: c.id}
		if op == prepare {
			m.data, _ = request().encode()
		} else {
			m.id[0] ^= 1
		}
		if err := m.write(c.conn, false); err != nil {
			t.Fatal(err)
		}
		if err := wait(); !errors.Is(err, ErrProtocol) || l.activations != 0 || l.closes != 1 || s.status(false) != nil {
			t.Fatalf("stale or replayed operation %d: %v", op, err)
		}
	}
}

func TestControlFailures(t *testing.T) {
	var s Server
	a, wait := connect(t, &s, nil)
	if _, _, err := claim(t.Context(), a, request()); err != ErrUnsupported {
		t.Fatal(err)
	}
	wait()
	l := &fakeLease{fail: true}
	c, end := openChannel(t, &s, l)
	if err := c.start(t.Context()); err != ErrService {
		t.Fatal(err)
	}
	end()
	if l.closes != 1 || s.status(false) != nil {
		t.Fatal("failed activation held the adapter")
	}
	l = &fakeLease{dirty: true}
	c, end = openChannel(t, &s, l)
	if err := c.close(); !errors.Is(err, ErrCleanup) {
		t.Fatal(err)
	}
	if !errors.Is(end(), ErrCleanup) || s.status(false) != ErrCleanup {
		t.Fatal("dirty machine granted another lease")
	}
}

func TestLateAdapterRemoval(t *testing.T) {
	for _, lost := range []bool{false, true} {
		var s Server
		attempts := 0
		l := &fakeLease{pending: func() (bool, error) {
			attempts++
			switch attempts {
			case 1:
				return false, errors.New("interface table unavailable")
			case 2:
				return true, nil
			case 3:
				return false, nil
			default:
				t.Fatal("rechecked a retired lease")
				return true, nil
			}
		}}
		c, end := openChannel(t, &s, l)
		if err := c.start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if lost {
			c.conn.Close()
		}
		if !errors.Is(c.close(), ErrCleanup) || !errors.Is(end(), ErrCleanup) {
			t.Fatal("unconfirmed release reported success")
		}
		if s.status(false) != ErrCleanup || s.ReserveMaintenance() {
			t.Fatal("released while the interface was present or unknown")
		}
		if err := s.status(false); err != nil {
			t.Fatalf("confirmed late removal did not release TUN: %v", err)
		}
		next, done := openChannel(t, &s, new(fakeLease))
		if s.ReserveMaintenance() || !errors.Is(c.close(), ErrCleanup) || s.status(false) != ErrBusy {
			t.Fatal("old lease interfered with a new one")
		}
		if next.close() != nil || done() != nil || !s.ReserveMaintenance() || l.closes != 1 || attempts != 3 {
			t.Fatal("unexpected cleanup or maintenance state")
		}
	}
}

func TestRemovalCannotClearOtherFailures(t *testing.T) {
	var s Server
	l := &fakeLease{dirty: true, pending: func() (bool, error) {
		t.Fatal("retried a failed resource release")
		return false, nil
	}}
	c, end := openChannel(t, &s, l)
	if !errors.Is(c.close(), ErrCleanup) || !errors.Is(end(), ErrCleanup) || s.status(false) != ErrCleanup || s.ReserveMaintenance() {
		t.Fatal("cleared an unrelated cleanup failure")
	}
}

func TestActivePipeLoss(t *testing.T) {
	for _, serverLoss := range []bool{false, true} {
		var s Server
		l := &fakeLease{lost: make(chan struct{})}
		c, end := openChannel(t, &s, l)
		if err := c.start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if serverLoss {
			close(l.lost)
		} else {
			c.conn.Close()
		}
		select {
		case <-c.done:
		case <-time.After(2 * time.Second):
			t.Fatal("lost pipe not reported")
		}
		end()
		if !errors.Is(c.close(), ErrCleanup) || l.closes != 1 || s.status(false) != nil {
			t.Fatal("lost pipe acknowledged as clean")
		}
		if c.lostAck != serverLoss {
			t.Fatalf("server loss: %t, missing reply: %t", serverLoss, c.lostAck)
		}
	}
}

func TestReleaseRefusalIsNotALostAck(t *testing.T) {
	s := new(Server)
	c, end := openChannel(t, s, &fakeLease{dirty: true})
	if err := c.start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(c.close(), ErrCleanup) || c.lostAck || !errors.Is(end(), ErrCleanup) {
		t.Fatal("service refused release but the client allowed recovery")
	}
}

func TestCancelClaim(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { readMessage(b, false); cancel() }()
	if _, _, err := claim(ctx, a, request()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Both connections can pass Hello while idle. Only Prepare reserves the machine.
func TestConcurrentPrepare(t *testing.T) {
	var s Server
	var sessions [2]*channel
	var waits [2]func() error
	var leases [2]fakeLease
	for i := range sessions {
		c, end := connect(t, &s, &leases[i])
		sessions[i] = &channel{conn: c}
		waits[i] = end
		if _, err := sessions[i].call(t.Context(), hello, nil); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := request().encode()
	type reply struct {
		index int
		err   error
	}
	results := make(chan reply, 2)
	for i, c := range sessions {
		go func() { _, err := c.call(t.Context(), prepare, data); results <- reply{i, err} }()
	}
	a, b := <-results, <-results
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || b.err != ErrBusy {
		t.Fatalf("concurrent grants: %v %v", a.err, b.err)
	}
	if err := sessions[a.index].close(); err != nil {
		t.Fatal(err)
	}
	for _, wait := range waits {
		if err := wait(); err != nil {
			t.Fatal(err)
		}
	}
	if leases[a.index].closes != 1 || leases[b.index].closes != 0 {
		t.Fatal("mismatched cleanup")
	}
}
