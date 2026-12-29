//go:build windows

package guard

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestGuardRequiresCurrentExecutable(t *testing.T) {
	const self = `C:\Poros\PorosCore.exe`
	if err := verifyImage(self, `C:\POROS\PorosCore.exe`); err != nil {
		t.Fatal(err)
	}
	for _, image := range []string{self + ".previous", `C:\Poros\update-stage\previous\PorosCore.exe`, `C:\Other\PorosCore.exe`} {
		if err := verifyImage(self, image); err == nil {
			t.Errorf("trusted another executable: %s", image)
		}
	}
}

func TestOptions(t *testing.T) {
	want := options{
		hostPID: 42, hostUser: "S-1-5-21-1-2-3-1001", logPath: `C:\Poros Data\logs\guard.log`,
		config: Config{AllowLAN: true, TunName: "poros-net"},
	}
	args := want.args()
	if args[0] != "--guard" {
		t.Fatalf("args: %q", args)
	}
	got, err := parseOptions(args[1:])
	if err != nil || got != want {
		t.Fatalf("parseOptions(%q) = %+v, %v", args, got, err)
	}
	want.standby = true
	if got, err := parseOptions(want.args()[1:]); err != nil || got != want {
		t.Fatalf("standby options: %+v, %v", got, err)
	}
	for _, bad := range [][]string{{}, {"--host-pid", "0"}, {"--host-pid", "x"}, {"--host-pid", "1", "--other"}, {"--host-pid", "1", "--replace"}} {
		if _, err := parseOptions(bad); ErrorCode(err) != CodeConfig {
			t.Errorf("parseOptions(%q): %v, want a %s error", bad, err, CodeConfig)
		}
	}
	for _, name := range []string{"has space", "longer-than-fifteen"} {
		if _, err := newConfig(Config{TunName: name}); ErrorCode(err) != CodeConfig {
			t.Errorf("tun name %q: %v", name, err)
		}
	}
}

func TestStandbyNeedsItsCoreAndWindow(t *testing.T) {
	for _, input := range []string{"", "?", "A"} {
		if got := waitForArm(strings.NewReader(input), nil); got != (input == "A") {
			t.Fatalf("standby input %q: armed %t", input, got)
		}
	}
	r, w := io.Pipe()
	defer w.Close()
	defer r.Close()
	window := make(chan struct{})
	done := make(chan bool, 1)
	go func() { done <- waitForArm(r, window) }()
	close(window)
	select {
	case armed := <-done:
		if armed {
			t.Fatal("a closed window armed a standby guard")
		}
	case <-time.After(time.Second):
		t.Fatal("the standby guard outlived its window")
	}
}

type fakeBackend struct {
	mu       sync.Mutex
	onArm    func()
	disarms  int
	closeErr error
}

func (b *fakeBackend) Arm(*config, chan<- Event) (bool, error) {
	if b.onArm != nil {
		b.onArm()
	}
	return false, nil
}

func (b *fakeBackend) Disarm() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.disarms++
	return b.closeErr
}

func (b *fakeBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.disarms
}

func TestLocalBlockStopsOnce(t *testing.T) {
	for _, fail := range []bool{false, true} {
		active := &fakeBackend{}
		events := make(chan Event, 2)
		b := watchLocalBlock(active, events)
		events <- Event{Code: CodeCompatible}
		if fail {
			events <- Event{Fatal: true, Code: CodeTampered}
			select {
			case <-b.Lost():
			case <-time.After(5 * time.Second):
				t.Fatal("the core was not told the rules went away")
			}
		}
		b.Disarm()
		b.Disarm()
		if active.count() != 1 {
			t.Fatalf("local block disarmed %d times", active.count())
		}
	}
}

func TestLocalBlockReleaseRetry(t *testing.T) {
	for _, lost := range []bool{false, true} {
		active := &fakeBackend{closeErr: errors.New("release failed")}
		events := make(chan Event, 1)
		b := watchLocalBlock(active, events)
		if lost {
			events <- Event{Fatal: true, Code: CodeTampered}
			select {
			case <-b.Lost():
			case <-time.After(5 * time.Second):
				t.Fatal("local block did not stop")
			}
		}
		if b.Disarm() == nil || b.Disarm() == nil || active.count() != 2 {
			t.Fatal("an unconfirmed release must stay pending")
		}
		active.mu.Lock()
		active.closeErr = nil
		active.mu.Unlock()
		if b.Disarm() != nil || b.Disarm() != nil || active.count() != 3 {
			t.Fatal("a confirmed release must not be repeated")
		}
	}
}

func TestLocalBlockUnknownProvider(t *testing.T) {
	b := &wfpBackend{stop: make(chan struct{}), releasePending: true}
	if b.Disarm() == nil || b.Disarm() == nil || !b.releasePending {
		t.Fatal("missing ownership information cannot establish release")
	}
}

func TestLocalBlocksHaveIndependentLifetimes(t *testing.T) {
	first, second := &fakeBackend{}, &fakeBackend{}
	failed, live := make(chan Event, 1), make(chan Event)
	a := watchLocalBlock(first, failed)
	b := watchLocalBlock(second, live)
	t.Cleanup(func() { a.Disarm() })
	t.Cleanup(func() { b.Disarm() })

	failed <- Event{Fatal: true, Code: CodeTampered}
	select {
	case <-a.Lost():
	case <-time.After(5 * time.Second):
		t.Fatal("lost filter session still active")
	}
	select {
	case live <- Event{Code: CodeCompatible}:
	case <-b.Lost():
		t.Fatal("independent filter session stopped")
	case <-time.After(5 * time.Second):
		t.Fatal("remaining filter session stopped processing events")
	}
	if first.count() != 1 || second.count() != 0 {
		t.Fatalf("disarms after one failure: %d and %d", first.count(), second.count())
	}
	b.Disarm()
	if second.count() != 1 {
		t.Fatal("remaining filter session did not disarm")
	}
}

type served struct {
	name    string
	backend *fakeBackend
	events  chan Event
	stop    chan string
	exit    chan int
	window  chan struct{}
}

func testListener(t *testing.T) (string, net.Listener) {
	t.Helper()
	b := make([]byte, 8)
	rand.Read(b)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	name := `\\.\pipe\poros-guard-test-` + hex.EncodeToString(b)
	sddl := "D:P(A;;GA;;;" + user.User.Sid.String() + ")"
	listener, err := listen(name, sddl)
	if err != nil {
		t.Fatal(err)
	}
	return name, listener
}

func TestGuardGreetingIncludesMode(t *testing.T) {
	for _, tt := range []struct {
		greeting          string
		valid, compatible bool
	}{
		{"ON STRICT\n", true, false},
		{"ON COMPATIBLE\n", true, true},
		{"ON\n", false, false},
		{"ON\nCOMPATIBLE\n", false, false},
		{"ON STRICT", false, false},
		{"ON COMPATIBLE\r\n", false, false},
		{"ON OTHER\n", false, false},
	} {
		t.Run(tt.greeting, func(t *testing.T) {
			name, listener := testListener(t)
			defer closeListener(listener)
			go func() {
				if conn, err := listener.Accept(); err == nil {
					defer conn.Close()
					_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
					_, _ = io.WriteString(conn, tt.greeting)
				}
			}()
			link, err := dial(name, 0)
			if link != nil {
				defer link.Close()
			}
			if !tt.valid {
				if link != nil || ErrorCode(err) != CodeUnconfirmed {
					t.Fatalf("unexpected greeting accepted: link=%v err=%v", link != nil, err)
				}
				return
			}
			if err != nil || link == nil || link.Compatible() != tt.compatible {
				t.Fatalf("missing initial mode: link=%v err=%v", link != nil, err)
			}
		})
	}
}

func TestGuardDisconnectDuringGreeting(t *testing.T) {
	name, listener := testListener(t)
	defer closeListener(listener)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			conn.Close()
		}
	}()
	if link, err := dial(name, 0); link != nil || ErrorCode(err) != CodeUnconfirmed {
		t.Fatalf("interrupted greeting: link=%v err=%v code=%s", link, err, ErrorCode(err))
	}
}

// The fake backend counts disarms and a channel stands in for the window.
func startServe(t *testing.T) served {
	t.Helper()
	return startServeMode(t, false)
}

func startServeMode(t *testing.T, compatible bool) served {
	t.Helper()
	name, listener := testListener(t)
	s := served{
		name: name, backend: &fakeBackend{},
		events: make(chan Event, 1), stop: make(chan string, 1), exit: make(chan int, 1),
		window: make(chan struct{}),
	}
	go func() { s.exit <- serve(s.backend, compatible, listener, s.events, s.stop, s.window) }()
	return s
}

func (s served) join(t *testing.T) *Link {
	t.Helper()
	link, err := dial(s.name, 0)
	if err != nil || link == nil {
		t.Fatalf("join the guard: %v, %v", link, err)
	}
	return link
}

func (s served) exitCode(t *testing.T) int {
	t.Helper()
	select {
	case code := <-s.exit:
		return code
	case <-time.After(5 * time.Second):
		t.Fatal("the guard did not exit")
		return 0
	}
}

func lost(t *testing.T, link *Link) {
	t.Helper()
	select {
	case <-link.Lost():
	case <-time.After(5 * time.Second):
		t.Fatal("the link did not see the guard go")
	}
}

// A core that goes away leaves the block on; any other core of the window turns it off.
func TestDisarmThroughThePipe(t *testing.T) {
	s := startServe(t)
	failed := s.join(t)
	failed.Close()
	select {
	case <-s.exit:
		t.Fatal("a core that let go took the block with it")
	case <-time.After(200 * time.Millisecond):
	}
	if s.backend.count() != 0 {
		t.Fatal("the block went off without being asked")
	}

	next := s.join(t)
	if err := next.Disarm(); err != nil {
		t.Fatalf("Disarm: %v", err)
	}
	if s.backend.count() != 1 {
		t.Fatal("Disarm returned before the block was off")
	}
	if code := s.exitCode(t); code != 0 {
		t.Errorf("exit code %d", code)
	}
	lost(t, next)
	if link, err := dial(s.name+"-none", 0); link != nil || err != nil {
		t.Errorf("a window without a guard has none to join: %v, %v", link, err)
	}
}

func TestDisarmRequiresConfirmation(t *testing.T) {
	for _, tt := range []struct {
		name, reply string
	}{
		{"disconnected", ""},
		{"partial", "OFF"},
		{"unexpected", "OFF unknown\n"},
		{"failed", "FAIL internal close failed\n"},
		{"duplicate", "OFF\nOFF\n"},
		{"incomplete tail", "OFF\nFA"},
		{"status after release", "OFF\nSTRICT\n"},
		{"unknown before release", "OK\nOFF\n"},
		{"failure without a message", "FAIL internal\nOFF\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, peer := net.Pipe()
			defer peer.Close()
			link := &Link{conn: client, reader: bufio.NewReader(client), lost: make(chan struct{})}
			go link.read()
			go func() {
				defer peer.Close()
				_ = peer.SetDeadline(time.Now().Add(2 * time.Second))
				if line, _ := bufio.NewReader(peer).ReadString('\n'); line == lineDisarm+"\n" {
					_, _ = io.WriteString(peer, tt.reply)
				}
			}()
			if err := link.Disarm(); err == nil {
				t.Fatal("a closed channel was mistaken for a confirmed release")
			}
		})
	}
}

func TestDisarmReportsBackendFailure(t *testing.T) {
	s := startServe(t)
	link := s.join(t)
	s.backend.mu.Lock()
	s.backend.closeErr = errors.New("release not confirmed")
	s.backend.mu.Unlock()
	if err := link.Disarm(); err == nil || !strings.Contains(err.Error(), "release not confirmed") {
		t.Fatalf("unexpected disarm error: %v", err)
	}
	if code := s.exitCode(t); code != 3 || s.backend.count() != 1 {
		t.Errorf("exit code %d, disarms %d", code, s.backend.count())
	}
}

func TestDisarmAfterLostConnection(t *testing.T) {
	client, peer := net.Pipe()
	link := &Link{conn: client, reader: bufio.NewReader(client), lost: make(chan struct{})}
	go link.read()
	peer.Close()
	lost(t, link)
	if err := link.Disarm(); err == nil {
		t.Fatal("a disconnected guard cannot confirm release")
	}
}

func TestGuardFailureDoesNotWaitForCleanup(t *testing.T) {
	client, peer := net.Pipe()
	defer peer.Close()
	defer client.Close()
	link := &Link{conn: client, reader: bufio.NewReader(client), lost: make(chan struct{})}
	go link.read()
	if err := writeLine(peer, "FAIL internal filter check failed", time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// The guard still has to remove the remaining filters before it closes the pipe.
	select {
	case <-link.Lost():
		if link.Reason() != "filter check failed" || link.releaseResult() == nil {
			t.Fatalf("guard failure was not preserved: %q", link.Reason())
		}
	case <-time.After(time.Second):
		t.Fatal("a known guard failure was hidden until the pipe closed")
	}
}

func TestFailureReachesTheCores(t *testing.T) {
	s := startServe(t)
	link := s.join(t)
	s.events <- Event{Fatal: true, Code: CodeTampered, Message: "the rules were removed"}
	lost(t, link)
	if link.Reason() != "the rules were removed" {
		t.Errorf("reason %q", link.Reason())
	}
	if code := s.exitCode(t); code != 3 || s.backend.count() != 1 {
		t.Errorf("exit code %d, disarms %d", code, s.backend.count())
	}
}

func TestGuardWindowLostDuringStartup(t *testing.T) {
	for _, order := range []string{"before arm", "during arm"} {
		t.Run(order, func(t *testing.T) {
			window := &host{gone: make(chan struct{})}
			if order == "before arm" {
				close(window.gone)
			}
			active := &fakeBackend{onArm: func() {
				if order == "before arm" {
					t.Fatal("started filtering for a closed window")
				}
				close(window.gone)
			}}
			listener, _, err := window.activate(active, &config{}, nil)
			if listener != nil {
				closeListener(listener)
				t.Fatal("a closed window received a guard listener")
			}
			if err != nil {
				t.Fatalf("window loss should cancel startup before opening the pipe: %v", err)
			}
		})
	}
}

func TestGuardWindowLostWhileDetached(t *testing.T) {
	s := startServe(t)
	link := s.join(t)
	link.Close()
	lost(t, link)
	if s.backend.count() != 0 {
		t.Fatal("closing the last control pipe released the window's block")
	}
	close(s.window)
	if code := s.exitCode(t); code != 0 || s.backend.count() != 1 {
		t.Fatalf("lost window: exit %d, disarms %d", code, s.backend.count())
	}
}

func TestTheWindowGoing(t *testing.T) {
	s := startServe(t)
	link := s.join(t)
	close(s.window)
	if code := s.exitCode(t); code != 0 || s.backend.count() != 1 {
		t.Errorf("exit code %d, disarms %d", code, s.backend.count())
	}
	lost(t, link)
	if link.Reason() != "" {
		t.Errorf("a block turned off is no failure: %q", link.Reason())
	}
}

// Nothing can open the guard's pipe before it, or next to it.
func TestThePipeIsTheGuards(t *testing.T) {
	s := startServe(t)
	if _, err := listen(s.name, ""); err == nil {
		t.Fatal("a second program opened the guard's pipe")
	}
	s.stop <- "done"
	s.exitCode(t)
}

func TestGuardStartupInCompatibleMode(t *testing.T) {
	s := startServeMode(t, true)
	defer func() {
		s.stop <- "done"
		s.exitCode(t)
	}()
	for range 2 {
		link := s.join(t)
		defer link.Close()
		if !link.Compatible() {
			t.Fatal("joined before the compatible mode was confirmed")
		}
		select {
		case <-link.Changed():
			t.Fatal("initial mode reported as a change")
		default:
		}
	}
}

// Every core of the window hears of the compatible mode, one that joins later too.
func TestTheCompatibleModeReachesTheCores(t *testing.T) {
	s := startServe(t)
	first := s.join(t)
	defer first.Close()
	waitMode := func(link *Link, want bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for link.Compatible() != want {
			select {
			case <-link.Changed():
			case <-deadline:
				t.Fatalf("the core did not hear of the mode: compatible %t", !want)
			}
		}
	}
	waitMode(first, false)
	s.events <- Event{Code: CodeCompatible}
	waitMode(first, true)
	next := s.join(t)
	defer next.Close()
	if !next.Compatible() {
		t.Fatal("the joining core missed the current mode")
	}
	s.events <- Event{Code: CodeStrict}
	waitMode(first, false)
	waitMode(next, false)

	if err := first.Disarm(); err != nil {
		t.Fatalf("Disarm: %v", err)
	}
	s.exitCode(t)
}
