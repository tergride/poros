package guard

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
)

const (
	dialTimeout   = 2 * time.Second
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
	pid     int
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
	h := &host{pid: pid, gone: make(chan struct{}), userSID: sid}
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
	return dial(PipeName(hostPID), 0)
}

// Attach joins a newly started guard. A missing pipe after READY is a failure.
func Attach(hostPID int, guardPID uint32) (*Link, error) {
	if guardPID == 0 {
		return nil, newError(CodeUnconfirmed, "missing kill switch process ID")
	}
	return dial(PipeName(hostPID), guardPID)
}

func dial(name string, expectedPID uint32) (*Link, error) {
	link, err := openLink(name, expectedPID)
	if err != nil {
		return nil, newError(CodeUnconfirmed, "confirm the kill switch: %w", err)
	}
	if link == nil && expectedPID != 0 {
		return nil, newError(CodeUnconfirmed, "the kill switch is on, but its pipe is missing")
	}
	return link, nil
}

func openLink(name string, expectedPID uint32) (*Link, error) {
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	conn, err := winio.DialPipeAccess(ctx, name, clientAccess)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("join the kill switch: %w", err)
	}
	if err = verifyServer(conn, expectedPID); err != nil {
		conn.Close()
		return nil, err
	}
	// Never publish a strict block while waiting for a separate mode report.
	reader := bufio.NewReaderSize(conn, bufio.MaxScanTokenSize)
	if err = conn.SetReadDeadline(time.Now().Add(dialTimeout)); err != nil {
		conn.Close()
		return nil, err
	}
	line, err := reader.ReadSlice('\n')
	if err != nil || (string(line) != lineOnStrict+"\n" && string(line) != lineOnCompat+"\n") {
		conn.Close()
		return nil, errors.New("the kill switch did not confirm its state")
	}
	if err = conn.SetReadDeadline(time.Time{}); err != nil {
		conn.Close()
		return nil, err
	}
	l := &Link{
		conn: conn, reader: reader, lost: make(chan struct{}),
		compatible: string(line) == lineOnCompat+"\n",
		changed:    make(chan struct{}, 1),
	}
	go l.read()
	return l, nil
}

// Trust only the guard running the current core executable.
func verifyServer(conn net.Conn, expectedPID uint32) error {
	file, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return errors.New("the kill switch pipe has no handle")
	}
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &pid); err != nil {
		return fmt.Errorf("the process of the kill switch pipe: %w", err)
	}
	if expectedPID != 0 && pid != expectedPID {
		return errors.New("the kill switch pipe belongs to another process")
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
		case verb == lineFail:
			_, message, _ := strings.Cut(rest, " ")
			l.mu.Lock()
			l.reason = message
			l.mu.Unlock()
			return
		case report == lineOff:
			// A second report or even a partial line contradicts the final acknowledgment.
			if err := l.conn.SetReadDeadline(time.Now().Add(disarmTimeout)); err != nil {
				return
			}
			_, err := l.reader.ReadByte()
			l.released = err == io.EOF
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
