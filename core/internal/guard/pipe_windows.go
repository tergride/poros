package guard

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"

	"PorosCore/internal/release"
)

const (
	dialTimeout   = 2 * time.Second
	readyTimeout  = 15 * time.Second
	disarmTimeout = 10 * time.Second
)

// PipeName is the pipe of the guard of one Poros window.
func PipeName(hostPID int) string {
	return `\\.\pipe\poros-guard-` + strconv.Itoa(hostPID)
}

// pipeSecurity opens the guard's pipe to the account of its window: that account may read and write but not create
// an instance of its own (FILE_CREATE_PIPE_INSTANCE is left out), so no program of the user can stand in for the
// guard. Administrators and the system have it all, the guard among them.
func pipeSecurity(userSID string) string {
	return fmt.Sprintf("D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x12019b;;;%s)", userSID)
}

func listen(name, sddl string) (net.Listener, error) {
	return winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: sddl})
}

// clientAccess asks for reading and writing without GENERIC_WRITE, which for a pipe includes the creation of an
// instance that pipeSecurity withholds.
const clientAccess = windows.GENERIC_READ | windows.FILE_WRITE_DATA

// host is a process the guard keeps the block for: the Poros window, or the updater across an update.
type host struct {
	gone    chan struct{}
	userSID string
	image   string
}

// openHost follows the process pid of the account userSID once check, if any, accepts it. Without userSID the account
// is read from the process, which works when its account is the guard's own: Windows keeps the token of another
// account's process closed.
func openHost(pid int, userSID string, check func(*host) error) (*host, error) {
	process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return nil, newError(CodeConfig, "the process %d is not running: %v", pid, err)
	}
	sid := userSID
	if sid == "" {
		if sid, err = processUser(process); err != nil {
			windows.CloseHandle(process)
			return nil, newError(CodeInternal, "the account of the process %d: %v", pid, err)
		}
	}
	h := &host{gone: make(chan struct{}), userSID: sid}
	if check != nil {
		if h.image, err = imageOf(process); err == nil {
			err = check(h)
		}
		if err != nil {
			windows.CloseHandle(process)
			return nil, err
		}
	}
	go func() {
		defer windows.CloseHandle(process)
		windows.WaitForSingleObject(process, windows.INFINITE)
		close(h.gone)
	}()
	return h, nil
}

func processUser(process windows.Handle) (string, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return "", err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

// redirectStderr sends the guard's standard error to its log, where a panic of the runtime then lands too.
func redirectStderr(f *os.File) {
	_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd()))
	os.Stderr = f
}

// Link is a core's line to a guard whose block is on. The block stays when the link closes.
type Link struct {
	conn   net.Conn
	reader *bufio.Reader
	lost   chan struct{}
	// replies are the guard's answers to requests; outdated is a guard of the release before an update.
	replies  chan error
	outdated bool

	mu     sync.Mutex
	reason string
	// compatible is the mode of the block, changed has a value after it changed.
	compatible bool
	changed    chan struct{}
}

// Find joins the guard of the Poros window hostPID; it is nil when that window has none.
func Find(hostPID int) (*Link, error) {
	return dial(PipeName(hostPID))
}

// Adopt takes over the block the window previous left for an update and gives it to window: from then on the
// guard lives as long as that window, and its cores find it by it. It is nil when previous left none.
func Adopt(previous, window int) (*Link, error) {
	return adopt(PipeName(previous), window)
}

func adopt(name string, window int) (*Link, error) {
	link, err := dial(name)
	if link == nil {
		return nil, err
	}
	if err = link.ask(fmt.Sprintf("%s %d", lineAdopt, window)); err != nil {
		link.Close()
		return nil, fmt.Errorf("take over the kill switch of the Poros before the update: %w", err)
	}
	return link, nil
}

func dial(name string) (*Link, error) {
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	conn, err := winio.DialPipeAccess(ctx, name, clientAccess)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("join the kill switch: %w", err)
	}
	outdated, err := verifyServer(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	// The greeting tells that the guard counts this core in; a guard on its way out closes the pipe instead.
	reader := bufio.NewReader(conn)
	_ = conn.SetReadDeadline(time.Now().Add(dialTimeout))
	line, err := reader.ReadString('\n')
	_ = conn.SetReadDeadline(time.Time{})
	if errors.Is(err, io.EOF) {
		conn.Close()
		return nil, nil
	}
	if err != nil || strings.TrimSpace(line) != lineOn {
		conn.Close()
		return nil, fmt.Errorf("the kill switch did not answer: %q, %v", line, err)
	}
	l := &Link{
		conn: conn, reader: reader, lost: make(chan struct{}), replies: make(chan error, 1), outdated: outdated,
		changed: make(chan struct{}, 1),
	}
	go l.read()
	return l, nil
}

// Older updaters kept a running guard beside its replacement.
const previousSuffix = ".previous"

// verifyServer makes sure the pipe is held by this very program, or by the one an update replaced and whose guard
// kept its block: any other would only pretend the block is on. It tells which of the two holds it.
func verifyServer(conn net.Conn) (outdated bool, err error) {
	file, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return false, errors.New("the kill switch pipe has no handle")
	}
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &pid); err != nil {
		return false, fmt.Errorf("the process of the kill switch pipe: %w", err)
	}
	image, err := processImage(pid)
	if err != nil {
		return false, fmt.Errorf("the program of the kill switch pipe: %w", err)
	}
	self, err := os.Executable()
	if err != nil {
		return false, err
	}
	return verifyImage(self, image)
}

func verifyImage(self, image string) (outdated bool, err error) {
	// Windows names the image of a process after where its file is now.
	image, self = filepath.Clean(image), filepath.Clean(self)
	switch {
	case strings.EqualFold(image, self):
		return false, nil
	case strings.EqualFold(image, release.PreviousPath(self)), strings.EqualFold(image, self+previousSuffix):
		return true, nil
	}
	return false, fmt.Errorf("the kill switch pipe is held by %s, not by Poros", image)
}

func processImage(pid uint32) (string, error) {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(process)
	return imageOf(process)
}

func imageOf(process windows.Handle) (string, error) {
	buffer := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buffer))
	if err := windows.QueryFullProcessImageName(process, 0, &buffer[0], &size); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buffer[:size]), nil
}

func (l *Link) read() {
	defer close(l.lost)
	scanner := bufio.NewScanner(l.reader)
	for scanner.Scan() {
		verb, rest, _ := strings.Cut(strings.TrimSpace(scanner.Text()), " ")
		switch verb {
		case lineFail:
			_, message, _ := strings.Cut(rest, " ")
			l.mu.Lock()
			l.reason = message
			l.mu.Unlock()
		case lineCompatible, lineStrict:
			l.mu.Lock()
			l.compatible = verb == lineCompatible
			l.mu.Unlock()
			select {
			case l.changed <- struct{}{}:
			default:
			}
		case lineOK:
			l.reply(nil)
		case lineError:
			code, message, _ := strings.Cut(rest, " ")
			l.reply(newError(code, "%s", message))
		}
	}
}

func (l *Link) reply(err error) {
	select {
	case l.replies <- err:
	default:
	}
}

// ask sends a request to the guard and waits for its answer.
func (l *Link) ask(request string) error {
	_ = l.conn.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(l.conn, request+"\n"); err != nil {
		return fmt.Errorf("ask the kill switch: %w", err)
	}
	select {
	case err := <-l.replies:
		return err
	case <-l.lost:
		return errors.New("the kill switch went away")
	case <-time.After(dialTimeout):
		return fmt.Errorf("the kill switch did not answer in %v", dialTimeout)
	}
}

// Outdated tells whether the guard runs the program of the release before an update: its block went on across the
// update, and a guard of this release can take its place.
func (l *Link) Outdated() bool { return l.outdated }

// KeepFor keeps the block while the updater with the PID updater runs, and up to a minute after it for the window
// the updater starts. The block of a release before goes with its window instead: its program file still runs and
// would be in the way of the update.
func (l *Link) KeepFor(updater int) error {
	if l.outdated {
		return errors.New("the block of the release before goes with its window: its program is in the way of the update")
	}
	return l.ask(fmt.Sprintf("%s %d", lineUpdate, updater))
}

// Lost is closed when the block goes away: turned off, or failed, and then Reason says why.
func (l *Link) Lost() <-chan struct{} { return l.lost }

// Reason is why the block failed, "" when it was turned off or its process just ended.
func (l *Link) Reason() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.reason
}

// Compatible tells whether the block lets out the packets WinDivert sends on.
func (l *Link) Compatible() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.compatible
}

// Changed has a value after Compatible changed.
func (l *Link) Changed() <-chan struct{} { return l.changed }

// Disarm turns the block off and returns once the guard has let go of its pipe, so a new guard can start.
func (l *Link) Disarm() error {
	defer l.conn.Close()
	_ = l.conn.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(l.conn, lineDisarm+"\n"); err != nil {
		select {
		case <-l.lost:
			return nil
		default:
			return fmt.Errorf("turn the kill switch off: %w", err)
		}
	}
	select {
	case <-l.lost:
		return nil
	case <-time.After(disarmTimeout):
		return fmt.Errorf("the kill switch did not turn off in %v", disarmTimeout)
	}
}

// Close lets go of the block; it stays on.
func (l *Link) Close() error {
	return l.conn.Close()
}

// Start starts a guard for the Poros window hostPID of the account hostUser, "" when that is this core's, and joins it
// once its block is on; a guard already there is joined instead. It needs administrator rights, and the guard writes
// its log to logPath.
func Start(hostPID int, hostUser, logPath string, cfg Config) (*Link, error) {
	if link, err := Find(hostPID); link != nil || err != nil {
		return link, err
	}
	return start(options{hostPID: hostPID, hostUser: hostUser, logPath: logPath, config: cfg})
}

// Replace starts a guard of this program in place of the outdated one an update left for the Poros window hostPID of
// the account hostUser: the new block comes on next to the old one before that one goes, and the link is to the new
// guard.
func Replace(hostPID int, hostUser, logPath string, cfg Config) (*Link, error) {
	return start(options{hostPID: hostPID, hostUser: hostUser, logPath: logPath, config: cfg, replace: true})
}

// Pending is a guard before its first READY. The caller must either arm it once or close it.
type Pending struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	output  io.ReadCloser
	hostPID int
	timeout time.Duration
}

// Prepare pays the process startup cost while the connection is idle. No filters are installed yet.
func Prepare(hostPID int, hostUser, logPath string, cfg Config) (*Pending, error) {
	return launch(options{hostPID: hostPID, hostUser: hostUser, logPath: logPath, config: cfg, standby: true})
}

func start(opts options) (*Link, error) {
	pending, err := launch(opts)
	if err != nil {
		return nil, err
	}
	return pending.Arm()
}

func launch(opts options) (*Pending, error) {
	if _, err := newConfig(opts.config); err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, newError(CodeInternal, "locate PorosCore: %v", err)
	}
	ready := readyTimeout
	if opts.replace {
		ready += disarmTimeout + 2*takeOverWait
	}
	cmd := exec.Command(self, opts.args()...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	p := &Pending{cmd: cmd, hostPID: opts.hostPID, timeout: ready}
	if opts.standby {
		p.input, err = cmd.StdinPipe()
		if err != nil {
			return nil, newError(CodeInternal, "prepare the kill switch: %v", err)
		}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		if p.input != nil {
			p.input.Close()
		}
		return nil, newError(CodeInternal, "start the kill switch: %v", err)
	}
	if err = cmd.Start(); err != nil {
		return nil, newError(CodeInternal, "start the kill switch: %v", err)
	}
	p.output = stdout
	return p, nil
}

// Close cancels an unused standby guard. Wait for it to release the program file before an update.
func (p *Pending) Close() {
	p.input.Close()
	p.output.Close()
	timer := time.AfterFunc(disarmTimeout, func() { _ = p.cmd.Process.Kill() })
	defer timer.Stop()
	_ = p.cmd.Wait()
}

// Arm waits for both the Windows block and the authenticated control pipe.
func (p *Pending) Arm() (*Link, error) {
	cmd := p.cmd
	if p.input != nil {
		// If setup already failed, read the guard's specific ERROR even on a broken pipe.
		_, _ = p.input.Write([]byte{armSignal})
		p.input.Close()
	}
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(p.output).ReadString('\n')
		answer <- strings.TrimSpace(line)
	}()
	var line string
	select {
	case line = <-answer:
	case <-time.After(p.timeout):
		cmd.Process.Kill()
		cmd.Wait()
		return nil, newError(CodeInternal, "the kill switch did not answer in %v", p.timeout)
	}
	if line != lineReady {
		waitErr := cmd.Wait()
		verb, rest, _ := strings.Cut(line, " ")
		if verb != lineError {
			return nil, newError(CodeInternal, "the kill switch stopped before it was on: %v", waitErr)
		}
		code, message, _ := strings.Cut(rest, " ")
		return nil, newError(code, "%s", message)
	}
	// From here the guard lives on its own: the core neither waits for it nor reads its output.
	p.output.Close()
	cmd.Process.Release()
	link, err := Find(p.hostPID)
	if err == nil && link == nil {
		err = newError(CodeInternal, "the kill switch is on, but its pipe is missing")
	}
	return link, err
}
