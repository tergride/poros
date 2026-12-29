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

type host struct {
	gone    chan struct{}
	userSID string
}

// A guard under a different account cannot read its window's token.
func openHost(pid int, userSID string) (*host, error) {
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
	// Written only by read, observed after lost closes.
	released bool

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
	if err = verifyServer(conn); err != nil {
		conn.Close()
		return nil, err
	}
	// The greeting tells that the guard counts this core in; a guard on its way out closes the pipe instead.
	reader := bufio.NewReaderSize(conn, bufio.MaxScanTokenSize)
	_ = conn.SetReadDeadline(time.Now().Add(dialTimeout))
	line, err := reader.ReadSlice('\n')
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil || string(line) != lineOn+"\n" {
		conn.Close()
		return nil, errors.New("the kill switch did not confirm its state")
	}
	l := &Link{
		conn: conn, reader: reader, lost: make(chan struct{}),
		changed: make(chan struct{}, 1),
	}
	go l.read()
	return l, nil
}

// Trust only the guard running the current core executable.
func verifyServer(conn net.Conn) error {
	file, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return errors.New("the kill switch pipe has no handle")
	}
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &pid); err != nil {
		return fmt.Errorf("the process of the kill switch pipe: %w", err)
	}
	image, err := processImage(pid)
	if err != nil {
		return fmt.Errorf("the program of the kill switch pipe: %w", err)
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return verifyImage(self, image)
}

func verifyImage(self, image string) error {
	if !strings.EqualFold(filepath.Clean(image), filepath.Clean(self)) {
		return fmt.Errorf("the kill switch pipe is held by %s, not by Poros", image)
	}
	return nil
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
	defer l.conn.Close()
	defer close(l.lost)
	for {
		line, err := l.reader.ReadSlice('\n')
		if err != nil {
			return
		}
		report := strings.TrimSuffix(string(line), "\n")
		verb, rest, _ := strings.Cut(report, " ")
		switch {
		case report == lineOff, verb == lineFail:
			if verb == lineFail {
				_, message, _ := strings.Cut(rest, " ")
				l.mu.Lock()
				l.reason = message
				l.mu.Unlock()
			}
			// A second report or even a partial line contradicts the final acknowledgment.
			_ = l.conn.SetReadDeadline(time.Now().Add(disarmTimeout))
			_, err := l.reader.ReadByte()
			l.released = report == lineOff && err == io.EOF
			return
		case report == lineCompatible, report == lineStrict:
			l.mu.Lock()
			l.compatible = report == lineCompatible
			l.mu.Unlock()
			select {
			case l.changed <- struct{}{}:
			default:
			}
		case verb != lineWarn:
			return
		}
	}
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

// The pipe must be free for a new guard, but a disconnect alone may be a crash.
func (l *Link) releaseResult() error {
	if reason := l.Reason(); reason != "" {
		return fmt.Errorf("turn the kill switch off: %s", reason)
	}
	if !l.released {
		return errors.New("the kill switch did not confirm release")
	}
	return nil
}

func writeLine(conn net.Conn, line string, deadline time.Time) error {
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return err
	}
	packet := line + "\n"
	n, err := io.WriteString(conn, packet)
	if err == nil && n != len(packet) {
		return io.ErrShortWrite
	}
	return err
}

func (l *Link) Disarm() error {
	defer l.conn.Close()
	if err := writeLine(l.conn, lineDisarm, time.Now().Add(time.Second)); err != nil {
		select {
		case <-l.lost:
			return l.releaseResult()
		default:
			return fmt.Errorf("turn the kill switch off: %w", err)
		}
	}
	select {
	case <-l.lost:
		return l.releaseResult()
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

// Pending is a guard before its first READY. The caller must either arm it once or close it.
type Pending struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	output  io.ReadCloser
	hostPID int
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
	cmd := exec.Command(self, opts.args()...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	p := &Pending{cmd: cmd, hostPID: opts.hostPID}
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
	case <-time.After(readyTimeout):
		cmd.Process.Kill()
		cmd.Wait()
		return nil, newError(CodeInternal, "the kill switch did not answer in %v", readyTimeout)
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
