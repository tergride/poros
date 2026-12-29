package guard

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const readyTimeout = 15 * time.Second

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

// Close waits for a canceled standby or failed startup to release the program file.
func (p *Pending) Close() {
	if p.input != nil {
		p.input.Close()
	}
	p.output.Close()
	timer := time.AfterFunc(disarmTimeout, func() { _ = p.cmd.Process.Kill() })
	defer timer.Stop()
	_ = p.cmd.Wait()
}

// Arm waits for both the Windows block and the authenticated control pipe.
func (p *Pending) Arm() (*Link, error) {
	if p.input != nil {
		// If setup already failed, read the guard's specific ERROR even on a broken pipe.
		_, _ = p.input.Write([]byte{armSignal})
		p.input.Close()
		p.input = nil
	}
	answer := make(chan error, 1)
	go func() { answer <- readStartup(p.output) }()
	select {
	case err := <-answer:
		if err != nil {
			p.Close()
			return nil, err
		}
	case <-time.After(readyTimeout):
		p.cmd.Process.Kill()
		p.cmd.Wait()
		return nil, newError(CodeInternal, "the kill switch did not answer in %v", readyTimeout)
	}
	// Keep the child handle until the first control connection is verified.
	p.output.Close()
	defer p.cmd.Process.Release()
	return Attach(p.hostPID, uint32(p.cmd.Process.Pid))
}

func readStartup(reader io.Reader) error {
	line, err := bufio.NewReaderSize(reader, bufio.MaxScanTokenSize).ReadSlice('\n')
	if err != nil {
		return newError(CodeInternal, "read the kill switch startup reply: %w", err)
	}
	text := string(line[:len(line)-1])
	if text == lineReady {
		return nil
	}
	verb, rest, _ := strings.Cut(text, " ")
	code, message, ok := strings.Cut(rest, " ")
	if verb != lineError || !ok || code == "" || message == "" || strings.ContainsAny(text, "\r\x00") {
		return newError(CodeInternal, "invalid kill switch startup reply")
	}
	return newError(code, "%s", message)
}
