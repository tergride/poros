package guard

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

func TestGuardStartupReply(t *testing.T) {
	if err := readStartup(strings.NewReader("READY\n")); err != nil {
		t.Fatal(err)
	}
	err := readStartup(strings.NewReader("ERROR taken another instance\n"))
	if ErrorCode(err) != CodeTaken || err.Error() != "another instance" {
		t.Fatalf("lost startup failure: %v", err)
	}
	for _, reply := range []string{
		"", "READY", "READY\r\n", " READY\n", "READY \n", "READY\x00\n",
		"ERROR taken incomplete", "ERROR taken\n", "ERROR  failed\n",
		"ERROR taken \n", "ERROR taken bad\rmessage\n", "ERROR taken bad\x00message\n",
		"ERROR taken " + strings.Repeat("x", bufio.MaxScanTokenSize) + "\n",
	} {
		if err := readStartup(strings.NewReader(reply)); err == nil || ErrorCode(err) != CodeInternal {
			t.Fatalf("malformed startup reply (length %d): %v", len(reply), err)
		}
	}
}

func TestGuardStartupRequiresChild(t *testing.T) {
	s := startServe(t)
	defer close(s.window)
	pid := uint32(os.Getpid())
	if link, err := Attach(os.Getpid(), 0); link != nil || ErrorCode(err) != CodeUnconfirmed {
		t.Fatalf("missing child PID: %v, %v", link, err)
	}
	if link, err := dial(s.name, pid+1); link != nil || ErrorCode(err) != CodeUnconfirmed {
		t.Fatalf("wrong child PID: %v, %v", link, err)
	}
	if link, err := dial(s.name+"-none", pid); link != nil || ErrorCode(err) != CodeUnconfirmed {
		t.Fatalf("missing control pipe after READY: %v, %v", link, err)
	}
	link, err := dial(s.name, pid)
	if err != nil || link == nil {
		t.Fatalf("join the started guard: %v, %v", link, err)
	}
	if err = link.Disarm(); err != nil {
		t.Fatal(err)
	}
	if code := s.exitCode(t); code != 0 {
		t.Fatalf("exit code %d", code)
	}
}
