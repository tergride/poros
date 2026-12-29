package guard

import (
	"bufio"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

// server answers the cores on the guard's pipe: each may turn the block off, and each hears when it fails.
type server struct {
	mu         sync.Mutex
	clients    map[net.Conn]struct{}
	closed     bool
	compatible bool
	disarm     chan struct{}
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
		deadline := time.Now().Add(time.Second)
		if !sendReport(conn, lineOn, deadline) || (s.compatible && !sendReport(conn, lineCompatible, deadline)) {
			s.mu.Unlock()
			continue
		}
		s.clients[conn] = struct{}{}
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
		if strings.TrimSpace(scanner.Text()) != lineDisarm {
			return
		}
		select {
		case s.disarm <- struct{}{}:
		default:
		}
	}
}

// A partial line would corrupt the next report. Closing the pipe makes the core
// recheck the guard instead of displaying stale protection.
func sendReport(conn net.Conn, line string, deadline time.Time) bool {
	if conn.SetWriteDeadline(deadline) == nil {
		packet := line + "\n"
		if n, err := io.WriteString(conn, packet); err == nil && n == len(packet) {
			return true
		}
	}
	conn.Close()
	return false
}

// A core joining during teardown must not receive ON after the final report.
func (s *server) finish(active backend, failure string) int {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	if failure != "" {
		s.broadcast(failure)
	}
	if err := active.Disarm(); err != nil {
		if failure == "" {
			s.broadcast(lineFail + " " + CodeInternal + " " + clean(err.Error()))
		}
		return 3
	}
	if failure != "" {
		return 3
	}
	s.broadcast(lineOff)
	return 0
}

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
	s.broadcastLocked(line)
}

// Keep update order under the server lock, with a single deadline for all cores.
func (s *server) broadcastLocked(line string) {
	deadline := time.Now().Add(time.Second)
	var writes sync.WaitGroup
	for conn := range s.clients {
		writes.Go(func() { sendReport(conn, line, deadline) })
	}
	writes.Wait()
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
	s.broadcastLocked(line)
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

// A core may come and go, but the block belongs to this window only.
func serve(active backend, listener net.Listener, events <-chan Event, stop <-chan string, window <-chan struct{}) int {
	s := &server{
		clients: map[net.Conn]struct{}{}, disarm: make(chan struct{}, 1),
	}
	go s.accept(listener)
	defer func() {
		// No core joins any more, then the cores hear the guard go.
		closeListener(listener)
		s.closeAll()
	}()
	for {
		select {
		case reason := <-stop:
			log.Printf("guard: %s, disarming", reason)
			return s.finish(active, "")
		case <-window:
			log.Print("guard: the Poros window is gone, disarming")
			return s.finish(active, "")
		case <-s.disarm:
			log.Print("guard: a core requested release")
			return s.finish(active, "")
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
			return s.finish(active, lineFail+" "+event.Code+" "+clean(event.Message))
		}
	}
}
