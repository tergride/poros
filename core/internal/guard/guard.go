//go:build windows

// Package guard is the kill switch: a process with administrator rights that blocks every packet not sent by
// Poros's core or routed into its TUN. An elevated core starts it with --guard for its Poros window, and it lives as
// long as that window, not the core: the block outlasts a core that fails or is replaced, and any core of the
// window, with rights or without, finds the guard by the window's process and turns the block off through its pipe.
package guard

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"regexp"
	"runtime/debug"
	"strings"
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
	// The guard may have installed its block even though the control channel failed.
	CodeUnconfirmed = "unconfirmed"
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
	// Arm installs the whole ruleset atomically. Its first mode precedes any changes sent on events.
	Arm(cfg *config, events chan<- Event) (compatible bool, err error)
	// Disarm removes everything Arm installed; it must be safe to call more than once and after a failed Arm.
	Disarm() error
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

type options struct {
	hostPID  int
	hostUser string
	logPath  string
	config   Config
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
	flags.BoolVar(&opts.standby, "standby", false, "")
	if err := flags.Parse(args); err != nil {
		return opts, newError(CodeConfig, "arguments: %v", err)
	}
	if opts.hostPID <= 0 {
		return opts, newError(CodeConfig, "--host-pid is required")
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
	if o.standby {
		args = append(args, "--standby")
	}
	return args
}

// A greeting is one line, ON STRICT or ON COMPATIBLE. Later mode changes use STRICT
// or COMPATIBLE alone. Every command and report ends with LF.
// Only OFF immediately followed by the end of the stream confirms release.
const (
	armSignal      = 'A'
	lineReady      = "READY"
	lineError      = "ERROR"
	lineOnStrict   = "ON " + lineStrict
	lineOnCompat   = "ON " + lineCompatible
	lineOff        = "OFF"
	lineWarn       = "WARN"
	lineFail       = "FAIL"
	lineCompatible = "COMPATIBLE"
	lineStrict     = "STRICT"
	lineDisarm     = "disarm"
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

func windowClosed(window <-chan struct{}) bool {
	select {
	case <-window:
		return true
	default:
		return false
	}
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
		return ok && !windowClosed(window)
	}
}

// The caller disarms the backend unless a live window owns the new listener.
func (h *host) activate(active backend, cfg *config, events chan<- Event) (net.Listener, bool, error) {
	if windowClosed(h.gone) {
		return nil, false, nil
	}
	compatible, err := active.Arm(cfg, events)
	if err != nil {
		return nil, false, err
	}
	if windowClosed(h.gone) {
		return nil, false, nil
	}
	confirmed := time.Now().UTC()
	listener, err := listen(PipeName(h.pid), pipeSecurity(h.userSID))
	if err != nil {
		return nil, false, newError(CodeInternal, "open the guard's pipe: %v", err)
	}
	if windowClosed(h.gone) {
		closeListener(listener)
		return nil, false, nil
	}
	log.Printf("guard: on for the Poros window %d, confirmed at %s, compatible=%t", h.pid, confirmed.Format(time.RFC3339Nano), compatible)
	return listener, compatible, nil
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
	window, err := openHost(opts.hostPID, opts.hostUser)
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
	// The system releases the marker when this process exits.
	if _, err = marker.Hold(marker.Block); err != nil {
		active.Disarm()
		if errors.Is(err, marker.ErrTaken) {
			fail(newError(CodeTaken, "another Poros on this computer holds a block of Windows"))
		}
		fail(newError(CodeInternal, "hold the marker of the block: %v", err))
	}
	listener, compatible, err := window.activate(active, cfg, events)
	if listener == nil {
		active.Disarm()
		if err != nil {
			fail(err)
		}
		os.Exit(0)
	}
	fmt.Fprintln(stdout, lineReady)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	stop := make(chan string, 1)
	go func() {
		received := <-signals
		stop <- received.String()
	}()
	os.Exit(serve(active, compatible, listener, events, stop, window.gone))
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
