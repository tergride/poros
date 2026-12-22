//go:build windows

// Package guard is the kill switch: a process with administrator rights that blocks every packet not sent by
// Poros's core or routed into its TUN. An elevated core starts it with --guard for its Poros window, and it lives as
// long as that window, not the core: the block outlasts a core that fails or is replaced, and any core of the
// window, with rights or without, finds the guard by the window's process and turns the block off through its pipe.
// An update hands the block on: it holds while the updater runs, and the window the updater starts adopts it.
package guard

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/logger"

	corehost "PorosCore/internal/host"
	"PorosCore/internal/marker"
)

const (
	CodePrivilege   = "privilege"
	CodeUnsupported = "unsupported"
	CodeConfig      = "config"
	CodeTampered    = "tampered"
	CodeInternal    = "internal"
	// CodeTaken is the block of another Poros on the computer: two would shut out each other's Poros.
	CodeTaken = "taken"
	// CodeCompatible and CodeStrict report how the block works from then on: CodeCompatible lets out the packets
	// WinDivert sends on, CodeStrict none.
	CodeCompatible = "compatible"
	CodeStrict     = "strict"
)

// Config is the block a guard holds.
type Config struct {
	// AllowLAN lets traffic to the local network pass, except DNS.
	AllowLAN bool
	// TunName is the alias of the TUN adapter whose traffic passes; empty passes none.
	TunName string
}

type config struct {
	AllowLAN bool
	TunName  string
}

// Event is a runtime report from a backend; a Fatal one makes the guard disarm and exit.
type Event struct {
	Fatal   bool
	Code    string
	Message string
}

type backend interface {
	// Arm installs the whole ruleset atomically and returns only once it is enforced; on error nothing stays installed.
	Arm(cfg *config, events chan<- Event) error
	// Disarm removes everything Arm installed; it must be safe to call more than once and after a failed Arm.
	Disarm()
}

type Error struct {
	Code string
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

func newError(code string, format string, args ...any) error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...)}
}

// ErrorCode is the code of a guard error, CodeInternal for any other.
func ErrorCode(err error) string {
	var guardErr *Error
	if errors.As(err, &guardErr) {
		return guardErr.Code
	}
	return CodeInternal
}

var (
	lanPrefixes4 = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("224.0.0.0/4"),
		netip.MustParsePrefix("255.255.255.255/32"),
	}
	lanPrefixes6 = []netip.Prefix{
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("ff00::/8"),
	}
	// Blocked towards LAN even when LAN is allowed: a LAN resolver forwards upstream, outside the tunnel.
	lanDNSPorts = []uint16{53, 853}
)

var interfaceNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]*$`)

func newConfig(c Config) (*config, error) {
	if len(c.TunName) > 15 || !interfaceNamePattern.MatchString(c.TunName) {
		return nil, newError(CodeConfig, "invalid tun name %q", c.TunName)
	}
	return &config{AllowLAN: c.AllowLAN, TunName: c.TunName}, nil
}

// options are the guard's arguments: the window it serves and the window's account, "" for the guard's own, the log
// it writes, and whether it takes the place of the guard the window kept from the release before an update.
type options struct {
	hostPID  int
	hostUser string
	logPath  string
	config   Config
	replace  bool
	standby  bool
}

func parseOptions(args []string) (options, error) {
	var opts options
	flags := flag.NewFlagSet("guard", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.IntVar(&opts.hostPID, "host-pid", 0, "")
	flags.StringVar(&opts.hostUser, "host-user", "", "")
	flags.StringVar(&opts.logPath, "log", "", "")
	flags.BoolVar(&opts.config.AllowLAN, "allow-lan", false, "")
	flags.StringVar(&opts.config.TunName, "tun-name", "", "")
	flags.BoolVar(&opts.replace, "replace", false, "")
	flags.BoolVar(&opts.standby, "standby", false, "")
	if err := flags.Parse(args); err != nil {
		return opts, newError(CodeConfig, "arguments: %v", err)
	}
	if opts.hostPID <= 0 {
		return opts, newError(CodeConfig, "--host-pid is required")
	}
	if opts.replace && opts.standby {
		return opts, newError(CodeConfig, "a replacement guard cannot wait on standby")
	}
	return opts, nil
}

func (o options) args() []string {
	args := []string{"--guard", "--host-pid", fmt.Sprint(o.hostPID)}
	if o.hostUser != "" {
		args = append(args, "--host-user", o.hostUser)
	}
	if o.logPath != "" {
		args = append(args, "--log", o.logPath)
	}
	if o.config.AllowLAN {
		args = append(args, "--allow-lan")
	}
	if o.config.TunName != "" {
		args = append(args, "--tun-name", o.config.TunName)
	}
	if o.replace {
		args = append(args, "--replace")
	}
	if o.standby {
		args = append(args, "--standby")
	}
	return args
}

// Lines of the guard's stdout before the block is on, and of its pipe after: ON greets a core that joins, a core
// may ask to disarm, and WARN and FAIL report. COMPATIBLE and STRICT tell how the block works from then on: a core
// that joins hears COMPATIBLE after ON while that holds. The guard closes the pipe once the block is off.
//
// Across an update the block goes on for the next window: "update <PID>" keeps it while the updater with that PID
// runs, and "adopt <PID>" gives it to the window the updater started; the guard answers each with OK or ERROR. The
// core of the next release talks to this guard then, so the lines stay as they are and new ones only come in addition.
const (
	armSignal      = 'A'
	lineReady      = "READY"
	lineError      = "ERROR"
	lineOK         = "OK"
	lineOn         = "ON"
	lineWarn       = "WARN"
	lineFail       = "FAIL"
	lineCompatible = "COMPATIBLE"
	lineStrict     = "STRICT"
	lineDisarm     = "disarm"
	lineUpdate     = "update"
	lineAdopt      = "adopt"
)

const (
	// adoptWait is how long the block waits for the next window once the updater is done; the core of that window
	// takes it as it starts.
	adoptWait = 60 * time.Second
	// takeOverWait is how long a guard that replaces another waits for it to let go of the marker and the pipe.
	takeOverWait = 5 * time.Second
)

func clean(text string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(text)
}

// openLog appends to the guards' log, so that a guard keeps what the ones before it wrote.
func openLog(path string) *os.File {
	if path == "" {
		return nil
	}
	f, err := corehost.OpenLog(path)
	if err != nil {
		return nil
	}
	return f
}

// Only the core that launched a standby guard can arm it. Until then, losing that core or its
// window ends the guard without taking the global marker or advertising a block on the pipe.
func waitForArm(input io.Reader, window <-chan struct{}) bool {
	armed := make(chan bool, 1)
	go func() {
		var signal [1]byte
		_, err := io.ReadFull(input, signal[:])
		armed <- err == nil && signal[0] == armSignal
	}()
	select {
	case <-window:
		return false
	case ok := <-armed:
		return ok
	}
}

// Run never returns. Until the block is on, stdout carries one line: READY, or ERROR <code> <message>. From then on
// the guard speaks only through its pipe, since the core that started it may be gone.
func Run(args []string) {
	stdout := os.Stdout
	fail := func(err error) {
		log.Printf("guard: %v", err)
		fmt.Fprintln(stdout, lineError, ErrorCode(err), clean(err.Error()))
		os.Exit(1)
	}
	opts, err := parseOptions(args)
	if err != nil {
		fail(err)
	}
	if logFile := openLog(opts.logPath); logFile != nil {
		log.SetOutput(logFile)
		redirectStderr(logFile)
		_ = debug.SetCrashOutput(logFile, debug.CrashOptions{})
	}
	cfg, err := newConfig(opts.config)
	if err != nil {
		fail(err)
	}
	self, err := os.Executable()
	if err != nil {
		fail(newError(CodeInternal, "locate PorosCore: %v", err))
	}
	window, err := openHost(opts.hostPID, opts.hostUser, nil)
	if err != nil {
		fail(err)
	}
	// The window's cores without rights check the guard's program before they trust its pipe.
	if err = corehost.OpenTo(window.userSID); err != nil {
		log.Printf("guard: open the guard to the account of its window: %v", err)
	}
	var active backend
	defer func() {
		if r := recover(); r != nil {
			if active != nil {
				active.Disarm()
			}
			log.Printf("guard panicked: %v\n%s", r, debug.Stack())
			os.Exit(2)
		}
	}()
	events := make(chan Event, 16)
	active, err = newBackend()
	if err != nil {
		fail(err)
	}
	if opts.standby && !waitForArm(os.Stdin, window.gone) {
		active.Disarm()
		os.Exit(0)
	}
	// Only an active guard owns the marker. A replacement takes it once the old guard is gone.
	if !opts.replace {
		if err = holdMarker(0); err != nil {
			active.Disarm()
			fail(err)
		}
	}
	err = active.Arm(cfg, events)
	wait := time.Duration(0)
	if err == nil && opts.replace {
		// This block is on next to the one of the release before, so nothing gets out while that one goes.
		wait = takeOverWait
		if err = retire(opts.hostPID); err == nil {
			err = holdMarker(wait)
		}
	}
	if err != nil {
		active.Disarm()
		fail(err)
	}
	listener, err := listenWithin(PipeName(opts.hostPID), pipeSecurity(window.userSID), wait)
	if err != nil {
		active.Disarm()
		fail(newError(CodeInternal, "open the guard's pipe: %v", err))
	}
	if opts.replace {
		log.Printf("guard: on for the Poros window %d in place of the block of the release before", opts.hostPID)
	} else {
		log.Printf("guard: on for the Poros window %d", opts.hostPID)
	}
	fmt.Fprintln(stdout, lineReady)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	stop := make(chan string, 1)
	go func() {
		received := <-signals
		stop <- received.String()
	}()
	folder := filepath.Dir(self)
	place := hosts{
		window: window.gone,
		// The updater and the next window are programs of this Poros, under the account of the window. When that is
		// another account than the guard's, Windows keeps their tokens closed, and the account is the window's.
		open: func(pid int) (<-chan struct{}, error) {
			next, err := openHost(pid, opts.hostUser, func(h *host) error {
				if h.userSID != window.userSID {
					return newError(CodeConfig, "the process %d runs under another account", pid)
				}
				if !strings.EqualFold(filepath.Dir(h.image), folder) {
					return newError(CodeConfig, "the process %d is no program of this Poros: %s", pid, h.image)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			return next.gone, nil
		},
		listen: func(pid int) (net.Listener, error) { return listen(PipeName(pid), pipeSecurity(window.userSID)) },
		wait:   adoptWait,
	}
	os.Exit(serve(active, listener, events, stop, place))
}

// holdMarker takes the marker of the block, waiting up to wait for a guard on its way out to let go of it.
func holdMarker(wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		_, err := marker.Hold(marker.Block)
		switch {
		case err == nil:
			return nil
		case !errors.Is(err, marker.ErrTaken):
			return newError(CodeInternal, "hold the marker of the block: %v", err)
		case time.Now().After(deadline):
			return newError(CodeTaken, "another Poros on this computer holds a block of Windows")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// listenWithin opens the guard's pipe, waiting up to wait for a guard on its way out to close it.
func listenWithin(name, sddl string, wait time.Duration) (net.Listener, error) {
	deadline := time.Now().Add(wait)
	for {
		listener, err := listen(name, sddl)
		if err == nil || time.Now().After(deadline) {
			return listener, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// retire turns off the block that the release before left for the window, once this one is on in its place.
func retire(hostPID int) error {
	previous, err := Find(hostPID)
	if err != nil {
		return newError(CodeInternal, "join the block it replaces: %v", err)
	}
	if previous == nil {
		return nil
	}
	if err = previous.Disarm(); err != nil {
		return newError(CodeInternal, "turn off the block it replaces: %v", err)
	}
	return nil
}

// hosts are the processes the block lives for: the Poros window, and across an update the updater and then the
// window it starts.
type hosts struct {
	window <-chan struct{}
	// open follows a process that asks to keep the block, once it is checked to be one of this Poros.
	open func(pid int) (<-chan struct{}, error)
	// listen opens the pipe of the window pid.
	listen func(pid int) (net.Listener, error)
	// wait is how long the block waits for the next window once the window and the updater are gone.
	wait time.Duration
}

// server answers the cores on the guard's pipe: each may turn the block off, and each hears when it fails.
type server struct {
	mu         sync.Mutex
	clients    map[net.Conn]struct{}
	closed     bool
	compatible bool
	disarm     chan struct{}
	// requests carries "update" and "adopt" to serve, which answers on done; quit is closed once serve returns.
	requests chan request
	quit     chan struct{}
}

type request struct {
	verb string
	pid  int
	done chan error
}

// accept greets each core under the lock, so that it hears every report that comes after it joined.
func (s *server) accept(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			conn.Close()
			continue
		}
		s.clients[conn] = struct{}{}
		s.send(conn, lineOn)
		if s.compatible {
			s.send(conn, lineCompatible)
		}
		s.mu.Unlock()
		go s.read(conn)
	}
}

func (s *server) read(conn net.Conn) {
	defer func() {
		s.mu.Lock()
		delete(s.clients, conn)
		s.mu.Unlock()
		conn.Close()
	}()
	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		verb, rest, _ := strings.Cut(strings.TrimSpace(scanner.Text()), " ")
		switch {
		case verb == lineDisarm && rest == "":
			select {
			case s.disarm <- struct{}{}:
			default:
			}
		case verb == lineUpdate || verb == lineAdopt:
			s.answer(conn, s.ask(verb, rest))
		default:
			s.answer(conn, newError(CodeConfig, "unknown request"))
		}
	}
}

// ask hands a request to serve and waits for what it did.
func (s *server) ask(verb, rest string) error {
	pid, err := strconv.Atoi(rest)
	if err != nil || pid <= 0 {
		return newError(CodeConfig, "%s needs the PID of a process, not %q", verb, rest)
	}
	req := request{verb: verb, pid: pid, done: make(chan error, 1)}
	select {
	case s.requests <- req:
	case <-s.quit:
		return newError(CodeInternal, "the guard is on its way out")
	}
	return <-req.done
}

func (s *server) answer(conn net.Conn, err error) {
	line := lineOK
	if err != nil {
		line = lineError + " " + ErrorCode(err) + " " + clean(err.Error())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.send(conn, line)
}

func (s *server) send(conn net.Conn, line string) {
	_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = io.WriteString(conn, line+"\n")
}

// closeAll drops every core: the block is off by then, and the pipe goes with the last of them.
func (s *server) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for conn := range s.clients {
		conn.Close()
	}
}

func (s *server) broadcast(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn := range s.clients {
		s.send(conn, line)
	}
}

// setCompatible tells every core how the block works from now on.
func (s *server) setCompatible(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.compatible = on
	line := lineStrict
	if on {
		line = lineCompatible
	}
	for conn := range s.clients {
		s.send(conn, line)
	}
}

// closeListener closes a pipe that no core is to join any more. go-winio's Close can hang when a connect races it;
// then the pipe goes for good with the process.
func closeListener(listener net.Listener) {
	closed := make(chan struct{})
	go func() {
		listener.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
	}
}

// serve holds the block until a core turns it off, stop comes, the backend fails or the processes it lives for are
// gone, and returns the exit code.
func serve(active backend, listener net.Listener, events <-chan Event, stop <-chan string, place hosts) int {
	s := &server{
		clients: map[net.Conn]struct{}{}, disarm: make(chan struct{}, 1),
		requests: make(chan request), quit: make(chan struct{}),
	}
	go s.accept(listener)
	defer func() {
		// No core joins any more, then the cores hear the guard go.
		close(s.quit)
		closeListener(listener)
		s.closeAll()
	}()
	window := place.window
	// updating is an update that installs: the block outlives the window and then the updater, for grace, until
	// the next window adopts it.
	var updater <-chan struct{}
	var grace <-chan time.Time
	updating := false
	for {
		select {
		case reason := <-stop:
			log.Printf("guard: %s, disarming", reason)
			active.Disarm()
			return 0
		case <-window:
			window = nil
			if !updating {
				log.Print("guard: the Poros window is gone, disarming")
				active.Disarm()
				return 0
			}
			log.Print("guard: the Poros window is gone, the block stays for the update")
			if updater == nil {
				grace = time.After(place.wait)
			}
		case <-updater:
			updater = nil
			if window == nil {
				log.Printf("guard: the updater is done, the block waits %v for the next Poros window", place.wait)
				grace = time.After(place.wait)
			}
		case <-grace:
			log.Printf("guard: no Poros window took the block in %v, disarming", place.wait)
			active.Disarm()
			return 0
		case req := <-s.requests:
			switch req.verb {
			case lineUpdate:
				gone, err := place.open(req.pid)
				if err == nil {
					log.Printf("guard: an update installs, the block stays while the updater %d runs", req.pid)
					updating, updater, grace = true, gone, nil
				}
				req.done <- err
			case lineAdopt:
				next, gone, err := adoptWindow(place, updating, req.pid)
				if err == nil {
					go s.accept(next)
					// The cores that joined on the pipe of the window before stay, the one that adopts among them.
					go closeListener(listener)
					listener = next
					log.Printf("guard: on for the Poros window %d after the update", req.pid)
					updating, window, updater, grace = false, gone, nil, nil
				}
				req.done <- err
			}
		case <-s.disarm:
			log.Print("guard: a core turned the block off")
			active.Disarm()
			return 0
		case event := <-events:
			if event.Code == CodeCompatible || event.Code == CodeStrict {
				s.setCompatible(event.Code == CodeCompatible)
				continue
			}
			if !event.Fatal {
				log.Printf("guard: %s", event.Message)
				s.broadcast(lineWarn + " " + clean(event.Message))
				continue
			}
			log.Printf("guard: %s: %s, disarming", event.Code, event.Message)
			s.broadcast(lineFail + " " + event.Code + " " + clean(event.Message))
			active.Disarm()
			return 3
		}
	}
}

// adoptWindow follows the window pid that takes the block after an update and opens the pipe of that window.
func adoptWindow(place hosts, updating bool, pid int) (net.Listener, <-chan struct{}, error) {
	if !updating {
		return nil, nil, newError(CodeConfig, "no update hands this block over")
	}
	gone, err := place.open(pid)
	if err != nil {
		return nil, nil, err
	}
	listener, err := place.listen(pid)
	if err != nil {
		return nil, nil, newError(CodeInternal, "open the pipe of the Poros window %d: %v", pid, err)
	}
	return listener, gone, nil
}

// goSafe runs fn on its own goroutine; a panic there must disarm through serve, not kill the process with rules installed.
func goSafe(events chan<- Event, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("guard: panic: %v\n%s", r, debug.Stack())
				events <- Event{Fatal: true, Code: CodeInternal, Message: fmt.Sprint("internal error: ", r)}
			}
		}()
		fn()
	}()
}

// watchInterfaces calls onChange after every interface or route change, and every interval as a fallback.
func watchInterfaces(stop <-chan struct{}, interval time.Duration, onChange func()) {
	trigger := make(chan struct{}, 1)
	notify := func() {
		select {
		case trigger <- struct{}{}:
		default:
		}
	}
	monitor, err := tun.NewNetworkUpdateMonitor(logger.NOP())
	if err == nil {
		monitor.RegisterCallback(notify)
		if err = monitor.Start(); err != nil {
			log.Printf("guard: network monitor unavailable, polling only: %v", err)
		} else {
			defer monitor.Close()
		}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-trigger:
			onChange()
		case <-ticker.C:
			onChange()
		}
	}
}
