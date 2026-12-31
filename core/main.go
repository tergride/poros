package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	runtimeDebug "runtime/debug"
	"runtime/metrics"
	"runtime/pprof"
	"strings"
	"time"

	"github.com/xtls/xray-core/core"

	"PorosCore/engine"
	"PorosCore/internal/boxmain"
	"PorosCore/internal/host"
	"PorosCore/internal/ipc"
	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/logontask"
	"PorosCore/internal/network"
	"PorosCore/internal/sysproxy"

	C "github.com/sagernet/sing-box/constant"
)

const (
	// memoryPanicThreshold stays under memoryLimit: that much live under the soft limit means the GC is thrashing.
	memoryLimit           = 2 * 1024 * 1024 * 1024
	memoryPanicThreshold  = 1536 * 1024 * 1024
	memoryCheckInterval   = 2 * time.Second
	memoryForcedGCBackoff = 30 * time.Second
)

// Not HeapAlloc: it counts unswept garbage and sawtooths up to the GC target, so a bare threshold on it fires on a healthy heap.
func liveHeap() uint64 {
	sample := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

func watchMemory() {
	for {
		time.Sleep(memoryCheckInterval)

		if liveHeap() < memoryPanicThreshold {
			continue
		}

		// The metric is only as fresh as the last cycle, which during a burst can mark short-lived objects live.
		runtimeDebug.FreeOSMemory()
		live := liveHeap()
		if live < memoryPanicThreshold {
			// FreeOSMemory is stop-the-world; do not repeat it every tick while a busy core sits near the threshold.
			time.Sleep(memoryForcedGCBackoff)
			continue
		}

		log.Printf("memory watchdog: %d MiB live after a forced GC, %d goroutines",
			live>>20, runtime.NumGoroutine())
		if path, err := writeHeapProfile(); err != nil {
			log.Printf("memory watchdog: could not write heap profile: %v", err)
		} else {
			log.Printf("memory watchdog: heap profile written to %s", path)
		}
		panic(fmt.Sprintf("Live heap reached %d MiB after a forced GC, this is not normal", live>>20))
	}
}

func writeHeapProfile() (string, error) {
	// Core runs privileged: a guessable clock-derived name lets a planted symlink turn this into a root-owned write anywhere.
	f, err := os.CreateTemp("", "poros-core-heap-*.pprof")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err = pprof.WriteHeapProfile(f); err != nil {
		return "", err
	}
	return f.Name(), f.Sync()
}

// The shell identifies its process and account, the core to replace and the data folder.
// On Unix the socket itself carries the token.
type options struct {
	pipe       string
	token      string
	dataDir    string
	version    string
	hostPID    int
	hostUser   string
	waitPID    int
	updateFeed string
}

// The installed TUN worker shares the window's portable config folder.
// Updates and cleanup still belong to the copy that opened the window.
func (opts options) programDir(workerRole string) string {
	if workerRole != "installed" || !filepath.IsAbs(opts.dataDir) {
		return ""
	}
	dir := filepath.Clean(opts.dataDir)
	if filepath.Base(dir) != "config" {
		return ""
	}
	return filepath.Dir(dir)
}

func parseOptions(args []string) (options, error) {
	var opts options
	flags := flag.NewFlagSet("PorosCore", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.pipe, "pipe", "", "")
	flags.StringVar(&opts.token, "token", "", "")
	flags.StringVar(&opts.dataDir, "data-dir", "", "")
	flags.StringVar(&opts.version, "version", "", "")
	flags.IntVar(&opts.hostPID, "host-pid", 0, "")
	flags.StringVar(&opts.hostUser, "host-user", "", "")
	flags.IntVar(&opts.waitPID, "wait-pid", 0, "")
	flags.StringVar(&opts.updateFeed, "update-feed", "", "")
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	inherited := runtime.GOOS != "windows" && opts.pipe == "@stdin"
	if opts.pipe == "" || opts.dataDir == "" || inherited != (opts.token == "") {
		return opts, errors.New("expected a channel, its matching token source and a data directory")
	}
	return opts, nil
}

const (
	// waitPrevious is how long a core waits for the one it replaces: that one closes its connection first.
	waitPrevious = 20 * time.Second
	// exitDeadline bounds the way out once the shell is gone: a connection that does not close goes with the process.
	exitDeadline = 15 * time.Second
	logFile      = "core.log"
	// exitDataDamaged tells the shell that the data file cannot be read: no restart helps, the user decides.
	exitDataDamaged        = 4
	exitKeyUnavailable     = 5
	exitProfileChoice      = 6
	exitProfileLocked      = 7
	exitProfilePassword    = 8
	exitProfileChanged     = 9
	exitProfileUnavailable = 10
	exitProfileWrite       = 11
	exitWorkerBusy         = 12
)

// openLog appends to the log in the logs folder of the data folder: a core after a crash or a UAC prompt keeps what
// the one before it wrote.
func openLog(dataDir string) (*os.File, error) {
	return host.OpenLog(filepath.Join(dataDir, "logs", logFile))
}

// startLog sends the log, and what sing-box and Xray print, to the log of the data folder.
func startLog(dataDir string) {
	logOutput, err := openLog(dataDir)
	if err != nil {
		return
	}
	if err = host.RedirectOutput(logOutput); err != nil {
		log.Printf("log to %s: %v", logOutput.Name(), err)
	}
	log.SetOutput(logOutput)
	_ = runtimeDebug.SetCrashOutput(logOutput, runtimeDebug.CrashOptions{})
}

func logBanner(opts options) {
	log.Printf("Poros core %s, sing-box %s, Xray %s, %s, administrator %t", cmp.Or(opts.version, "without a version"),
		C.Version, core.Version(), host.SystemVersion(), host.Elevated())
}

// runCore is the core the shell starts.
func runCore() {
	opts, err := parseOptions(os.Args[1:])
	if err != nil {
		log.Fatalf("arguments: %v", err)
	}
	// Before anything else: a core of the other account that replaces this one waits for its process.
	openErr := host.OpenTo(opts.hostUser)
	release, err := network.PinWorker(opts.waitPID != 0)
	if errors.Is(err, network.ErrBusy) {
		os.Exit(exitWorkerBusy)
	}
	if err != nil {
		log.Fatalf("network package: %v", err)
	}
	var conn net.Conn
	if release != nil {
		defer release()
		// A replacement worker connects only after pinning its package and
		// checking the service. The shell can keep the old proxy on failure.
		if opts.waitPID != 0 {
			conn, err = ipc.Dial(opts.pipe)
			if err != nil {
				log.Fatalf("signal worker readiness: %v", err)
			}
		}
	}
	if opts.waitPID != 0 {
		if err = host.WaitExit(opts.waitPID, waitPrevious); err != nil {
			log.Fatalf("%v", err)
		}
	}
	startLog(opts.dataDir)
	logBanner(opts)
	if openErr != nil {
		log.Printf("open the core to the administrators and its window's account: %v", openErr)
	}
	if conn == nil {
		conn, err = ipc.Dial(opts.pipe)
		if err != nil {
			log.Fatalf("connect to the shell: %v", err)
		}
	}
	if opts.token == "" {
		opts.token, err = readLaunchToken(conn)
		if err != nil {
			conn.Close()
			log.Fatalf("read launch token: %v", err)
		}
	}
	serve(opts, conn)
}

func readLaunchToken(conn net.Conn) (string, error) {
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return "", err
	}
	var token [32]byte
	if _, err := io.ReadFull(conn, token[:]); err != nil {
		return "", err
	}
	for _, c := range token {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", errors.New("invalid launch token")
		}
	}
	return string(token[:]), conn.SetReadDeadline(time.Time{})
}

// runLogonTask is the core that the task of rights at sign-in, which earlier versions made, starts with the highest
// rights of its account: it removes the task and exits.
func runLogonTask(args []string) {
	var dataDir string
	flags := flag.NewFlagSet("PorosCore", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&dataDir, "data-dir", "", "")
	if err := flags.Parse(args); err != nil || dataDir == "" {
		log.Fatal("arguments: --data-dir is required")
	}
	startLog(dataDir)
	program, err := os.Executable()
	if err != nil {
		log.Fatalf("sign-in task: %v", err)
	}
	if err = logontask.Remove(program, dataDir); err != nil {
		log.Fatalf("sign-in task: remove the task: %v", err)
	}
	log.Print("sign-in task: removed, Poros gives no rights at sign-in any more")
	os.Exit(0)
}

// runRestoreProxy is the core Windows runs once at sign-in after a run that left the proxy of Windows at Poros: it
// gives the user's settings back, unless a Poros of the folder serves that proxy again by now.
func runRestoreProxy(args []string) {
	var dataDir string
	flags := flag.NewFlagSet("PorosCore", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&dataDir, "data-dir", "", "")
	if err := flags.Parse(args); err != nil || dataDir == "" {
		log.Fatal("arguments: --data-dir is required")
	}
	startLog(dataDir)
	proxy := sysproxy.New(filepath.Join(dataDir, "system-proxy.json"))
	if proxy.Served() {
		// A Poros of the autostart connected before Windows got to this entry, and Windows removed it on the way
		// here: it stays for the next sign-in, as long as that Poros holds the proxy.
		if keep := engine.ProxyRecovery(dataDir); keep != nil {
			keep(true)
		}
		log.Print("system proxy: Poros serves it again, nothing to give back")
		os.Exit(0)
	}
	if err := proxy.Recover(); err != nil {
		log.Fatalf("system proxy: give back the settings an earlier run left: %v", err)
	}
	log.Print("system proxy: gave back the settings an earlier run left")
	os.Exit(0)
}

func profileExit(err error, change bool) int {
	switch {
	case errors.Is(err, engine.ErrDataDamaged):
		return exitDataDamaged
	case errors.Is(err, engine.ErrProfileChoice):
		return exitProfileChoice
	case errors.Is(err, engine.ErrProfileLocked):
		return exitProfileLocked
	case errors.Is(err, engine.ErrProfilePassword):
		return exitProfilePassword
	case errors.Is(err, engine.ErrProfileChanged):
		return exitProfileChanged
	case errors.Is(err, engine.ErrKeyUnavailable):
		if runtime.GOOS == "windows" {
			return exitProfileUnavailable
		}
		return exitKeyUnavailable
	case change:
		return exitProfileWrite
	default:
		return 1
	}
}

// serve serves the shell over its channel and exits when the shell goes away: the channel is the core's lifetime.
func serve(opts options, conn net.Conn) {
	boxmain.DisableColor()
	// UAC elevates a core under the account of the administrator who gave the rights, which may not be the window's.
	foreignUser := false
	if opts.hostUser != "" {
		own, err := host.User()
		foreignUser = err != nil || !strings.EqualFold(own, opts.hostUser)
		if foreignUser {
			log.Printf("the core runs as another account than its window, %s", opts.hostUser)
		}
	}
	peer := jsonrpc.NewConn(conn)
	// Unix packages supply a version for the logs only. Keep the Windows updater
	// and its versioned subscription user agent disabled on other platforms.
	if runtime.GOOS != "windows" {
		opts.version = ""
	}
	cfg := engine.Config{
		DataDir: opts.dataDir, ProgramDir: opts.programDir(network.WorkerRole()),
		Version: opts.version, Notify: peer.Notify, ForeignUser: foreignUser,
		Guard:  engine.NewGuard(opts.hostPID, opts.hostUser, opts.dataDir),
		Window: opts.hostPID, UpdateFeed: opts.updateFeed,
	}
	if opts.hostPID != 0 {
		// A shell that is killed may leave the channel open for a while; its process is the surer sign.
		gone := host.Watch(opts.hostPID)
		go func() {
			<-gone
			log.Print("the shell is gone")
			time.AfterFunc(exitDeadline+5*time.Second, func() { os.Exit(3) })
			conn.Close()
		}()
	}
	var eng *engine.Engine
	var change bool
	err := peer.ServeWithOpen(context.Background(), opts.token, func(raw json.RawMessage) (map[string]jsonrpc.Handler, any, error) {
		var request struct {
			engine.ProfileAccess
			TunnelRestart bool `json:"tunnelRestart,omitempty"`
		}
		if len(raw) > 64<<10 || jsonrpc.DecodeParams(raw, &request) != nil {
			return nil, nil, engine.ErrProfileChanged
		}
		access := request.ProfileAccess
		defer clear(access.Session)
		if request.TunnelRestart && (network.WorkerRole() != "installed" || access.Action != "" || access.Mode != "" || access.Password != "") {
			return nil, nil, engine.ErrProfileChanged
		}
		change = access.Action == "migrate" || access.Action == "change"
		opened, key, err := engine.OpenWithProfile(cfg, access)
		if err != nil {
			return nil, nil, err
		}
		defer clear(key)
		eng = opened
		eng.StartSchedule()
		eng.StartNetworkChecks()
		if request.TunnelRestart {
			eng.ResumeTunnelGuard()
		} else {
			eng.StartKillSwitch()
		}
		reply, err := json.Marshal(struct {
			Session []byte `json:"session,omitempty"`
		}{Session: key})
		return eng.Handlers(), json.RawMessage(reply), err
	})
	if eng == nil {
		exit := profileExit(err, change)
		if exit == 1 {
			log.Printf("open the data folder: %v", err)
		}
		os.Exit(exit)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		log.Printf("shell connection: %v", err)
	}
	time.AfterFunc(exitDeadline, func() {
		log.Print("the connection did not close in time")
		os.Exit(3)
	})
	if err = eng.Close(); err != nil {
		log.Printf("close: %v", err)
	}
	os.Exit(0)
}

func main() {
	defer func() {
		if err := recover(); err != nil {
			// The exit code is all the GUI has to tell a panic from a clean stop.
			fmt.Fprintf(os.Stderr, "Core panicked: %v\n%s\n", err, runtimeDebug.Stack())
			os.Exit(2)
		}
	}()
	runtimeDebug.SetMemoryLimit(memoryLimit)
	go watchMemory()

	if len(os.Args) > 1 && os.Args[1] == "--logon" {
		runLogonTask(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "--restore-proxy" {
		runRestoreProxy(os.Args[2:])
	}
	runCore()
}
