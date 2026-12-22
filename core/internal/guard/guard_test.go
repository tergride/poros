//go:build windows

package guard

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestGuardImageAfterUpdate(t *testing.T) {
	const self = `C:\Poros\PorosCore.exe`
	for _, tt := range []struct {
		image    string
		outdated bool
		valid    bool
	}{
		{self, false, true},
		{self + ".previous", true, true},
		{`C:\Poros\update-stage\previous\PorosCore.exe`, true, true},
		{`c:\poros\UPDATE-STAGE\previous\poroscore.exe`, true, true},
		{`C:\Other\update-stage\previous\PorosCore.exe`, false, false},
		{`C:\Poros\update-stage\incoming\PorosCore.exe`, false, false},
		{`C:\Poros\update-stage\previous\other.exe`, false, false},
		{self + ".previous.exe", false, false},
	} {
		outdated, err := verifyImage(self, tt.image)
		if (err == nil) != tt.valid || outdated != tt.outdated {
			t.Errorf("%s: outdated %v, error %v", tt.image, outdated, err)
		}
	}
}

func TestOptions(t *testing.T) {
	want := options{
		hostPID: 42, hostUser: "S-1-5-21-1-2-3-1001", logPath: `C:\Poros Data\logs\guard.log`,
		config: Config{AllowLAN: true, TunName: "poros-net"}, replace: true,
	}
	args := want.args()
	if args[0] != "--guard" {
		t.Fatalf("args: %q", args)
	}
	got, err := parseOptions(args[1:])
	if err != nil || got != want {
		t.Fatalf("parseOptions(%q) = %+v, %v", args, got, err)
	}
	want.replace, want.standby = false, true
	if got, err := parseOptions(want.args()[1:]); err != nil || got != want {
		t.Fatalf("standby options: %+v, %v", got, err)
	}
	for _, bad := range [][]string{{}, {"--host-pid", "0"}, {"--host-pid", "x"}, {"--host-pid", "1", "--other"}, {"--host-pid", "1", "--replace", "--standby"}} {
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
	mu      sync.Mutex
	disarms int
}

func (b *fakeBackend) Arm(*config, chan<- Event) error { return nil }

func (b *fakeBackend) Disarm() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.disarms++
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
		b := &LocalBlock{stop: make(chan struct{}), done: make(chan struct{})}
		go b.watch(active, events)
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

type served struct {
	name    string
	backend *fakeBackend
	events  chan Event
	stop    chan string
	exit    chan int
	// window is closed when the window goes; processes are what the guard may follow, by PID; wait is how long the
	// block waits for the next window.
	window    chan struct{}
	processes map[int]chan struct{}
	wait      time.Duration
}

// startServe runs the guard's pipe with a block that only counts how often it was turned off. The test runs
// without rights, so its pipe gives this account everything the guard's gives administrators. The window and the
// processes are channels the test closes; the pipe of a window is the test's pipe with its PID.
func startServe(t *testing.T) served {
	t.Helper()
	b := make([]byte, 8)
	rand.Read(b)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	s := served{
		name: `\\.\pipe\poros-guard-test-` + hex.EncodeToString(b), backend: &fakeBackend{},
		events: make(chan Event, 1), stop: make(chan string, 1), exit: make(chan int, 1),
		window: make(chan struct{}), processes: map[int]chan struct{}{7: make(chan struct{}), 8: make(chan struct{})},
		wait: 300 * time.Millisecond,
	}
	sddl := "D:P(A;;GA;;;" + user.User.Sid.String() + ")"
	listener, err := listen(s.name, sddl)
	if err != nil {
		t.Fatal(err)
	}
	place := hosts{
		window: s.window,
		open: func(pid int) (<-chan struct{}, error) {
			if gone, ok := s.processes[pid]; ok {
				return gone, nil
			}
			return nil, newError(CodeConfig, "the process %d is no program of this Poros", pid)
		},
		listen: func(pid int) (net.Listener, error) { return listen(s.pipeOf(pid), sddl) },
		wait:   s.wait,
	}
	go func() { s.exit <- serve(s.backend, listener, s.events, s.stop, place) }()
	return s
}

func (s served) pipeOf(window int) string { return fmt.Sprintf("%s-%d", s.name, window) }

// running tells that the guard holds its block a while after.
func (s served) running(t *testing.T, what string) {
	t.Helper()
	select {
	case <-s.exit:
		t.Fatalf("%s: the guard exited", what)
	case <-time.After(100 * time.Millisecond):
	}
	if s.backend.count() != 0 {
		t.Fatalf("%s: the block went off", what)
	}
}

func (s served) join(t *testing.T) *Link {
	t.Helper()
	link, err := dial(s.name)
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
	if link, err := dial(s.name + "-none"); link != nil || err != nil {
		t.Errorf("a window without a guard has none to join: %v, %v", link, err)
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

// Across an update the block outlives the window and then the updater, and the window the updater started takes it:
// it is found by that window from then on, and goes with it.
func TestTheBlockGoesOnAcrossAnUpdate(t *testing.T) {
	s := startServe(t)
	old := s.join(t)
	if err := old.KeepFor(9); ErrorCode(err) != CodeConfig {
		t.Fatalf("a process that is no program of this Poros: %v", err)
	}
	if err := old.KeepFor(7); err != nil {
		t.Fatalf("KeepFor: %v", err)
	}
	old.Close()
	close(s.window)
	s.running(t, "the window went while the update installs")
	close(s.processes[7])
	s.running(t, "the updater is done")

	next, err := adopt(s.name, 8)
	if err != nil || next == nil {
		t.Fatalf("adopt: %v, %v", next, err)
	}
	defer next.Close()
	time.Sleep(2 * s.wait)
	s.running(t, "the next window took the block")
	joined, err := dial(s.pipeOf(8))
	if err != nil || joined == nil {
		t.Fatalf("a core of the next window finds the block: %v, %v", joined, err)
	}
	defer joined.Close()

	close(s.processes[8])
	if code := s.exitCode(t); code != 0 || s.backend.count() != 1 {
		t.Errorf("the block goes with the next window: exit code %d, disarms %d", code, s.backend.count())
	}
	lost(t, next)
}

// A block that no window takes after the updater is done goes in a while.
func TestTheBlockGoesWithoutTheNextWindow(t *testing.T) {
	s := startServe(t)
	link := s.join(t)
	if err := link.KeepFor(7); err != nil {
		t.Fatalf("KeepFor: %v", err)
	}
	close(s.processes[7])
	close(s.window)
	s.running(t, "the updater and the window are gone")
	if code := s.exitCode(t); code != 0 || s.backend.count() != 1 {
		t.Errorf("exit code %d, disarms %d", code, s.backend.count())
	}
}

// Only a block that an update hands over goes to another window.
func TestAdoptNeedsAnUpdate(t *testing.T) {
	s := startServe(t)
	if link, err := adopt(s.name, 8); link != nil || ErrorCode(err) != CodeConfig {
		t.Fatalf("adopt without an update: %v, %v", link, err)
	}
	link := s.join(t)
	defer link.Close()
	if err := link.ask(lineUpdate + " x"); ErrorCode(err) != CodeConfig {
		t.Errorf("a request without a PID: %v", err)
	}
	close(s.window)
	if code := s.exitCode(t); code != 0 || s.backend.count() != 1 {
		t.Errorf("without an update the block goes with the window: exit code %d, disarms %d", code, s.backend.count())
	}
}

// A guard that holds its block across an update runs the program file the updater moved away: a core of the next
// release still joins it, knows it is outdated, and does not keep it for another update.
func TestTheGuardOfTheReleaseBefore(t *testing.T) {
	link := &Link{outdated: true}
	if err := link.KeepFor(7); err == nil {
		t.Fatal("the block of the release before must go with its window")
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
	waitMode(next, true)
	s.events <- Event{Code: CodeStrict}
	waitMode(first, false)
	waitMode(next, false)

	if err := first.Disarm(); err != nil {
		t.Fatalf("Disarm: %v", err)
	}
	s.exitCode(t)
}
