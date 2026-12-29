package guard

import (
	"bufio"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

type reportingConn struct {
	net.Conn
	started chan<- struct{}
}

func (c reportingConn) Write(data []byte) (int, error) {
	c.started <- struct{}{}
	return c.Conn.Write(data)
}

func TestGuardReportsToCoresTogether(t *testing.T) {
	s := &server{clients: make(map[net.Conn]struct{})}
	defer s.closeAll()
	started := make(chan struct{}, 3)
	var peers []net.Conn
	for range cap(started) {
		conn, peer := net.Pipe()
		defer peer.Close()
		s.clients[reportingConn{conn, started}] = struct{}{}
		peers = append(peers, peer)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.setCompatible(true)
	}()
	// Withhold every read until all writers have started. No peer can unblock another.
	deadline := time.After(500 * time.Millisecond)
	for range peers {
		select {
		case <-started:
		case <-deadline:
			t.Fatal("one stalled core is delaying the others")
		}
	}
	for _, peer := range peers {
		_ = peer.SetReadDeadline(time.Now().Add(time.Second))
		if line, err := bufio.NewReader(peer).ReadString('\n'); line != lineCompatible+"\n" || err != nil {
			t.Fatalf("mode report %q: %v", line, err)
		}
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the report did not finish")
	}
}

func TestGuardRequiresACompleteDisarmCommand(t *testing.T) {
	for _, command := range []string{"disarm", " disarm\n", "disarm \n", "disarm\r\n"} {
		t.Run(command, func(t *testing.T) {
			conn, peer := net.Pipe()
			defer peer.Close()
			s := &server{clients: map[net.Conn]struct{}{conn: {}}, disarm: make(chan struct{}, 1)}
			done := make(chan struct{})
			go func() {
				s.read(conn)
				close(done)
			}()
			_ = peer.SetWriteDeadline(time.Now().Add(time.Second))
			if _, err := io.WriteString(peer, command); err != nil {
				t.Fatal(err)
			}
			peer.Close()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("the reader did not stop after disconnect")
			}
			if len(s.disarm) != 0 {
				t.Fatalf("malformed command %q stopped the guard", command)
			}
		})
	}
}

type shortReport struct{ net.Conn }

func (shortReport) Write(data []byte) (int, error) { return len(data) - 1, nil }

func TestGuardDropsAnIncompleteReport(t *testing.T) {
	conn, peer := net.Pipe()
	defer peer.Close()
	defer conn.Close()
	s := &server{clients: map[net.Conn]struct{}{shortReport{conn}: {}}}
	s.broadcast(lineWarn + " test")
	_ = peer.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, err := peer.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Fatalf("partial report kept the connection open: n=%d err=%v", n, err)
	}
}

type greetingListener struct {
	net.Listener
	first net.Conn
}

func (l *greetingListener) Accept() (net.Conn, error) {
	if l.first == nil {
		return nil, net.ErrClosed
	}
	conn := l.first
	l.first = nil
	return conn, nil
}

func TestGuardRejectsCommandsAfterAnIncompleteGreeting(t *testing.T) {
	conn, peer := net.Pipe()
	defer peer.Close()
	defer conn.Close()
	s := &server{clients: make(map[net.Conn]struct{}), disarm: make(chan struct{}, 1)}
	s.accept(&greetingListener{first: shortReport{conn}})
	_ = peer.SetWriteDeadline(time.Now().Add(time.Second))
	if n, err := io.WriteString(peer, lineDisarm+"\n"); n != 0 || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("unfinished greeting accepted a command: n=%d err=%v", n, err)
	}
}
