// Package patches checks behavior Poros depends on in upstream modules and in local patches.
package patches

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// pipeDialer answers each dial with one end of a pipe, or waits for the end of the dial with block, and hands over the
// context of every dial.
type pipeDialer struct {
	contexts chan context.Context
	block    bool
	connect  func(context.Context, M.Socksaddr) (net.Conn, error)
}

func (d *pipeDialer) DialContext(ctx context.Context, _ string, destination M.Socksaddr) (net.Conn, error) {
	d.contexts <- ctx
	if d.connect != nil {
		return d.connect(ctx, destination)
	}
	if d.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	client, server := net.Pipe()
	server.Close()
	return client, nil
}

func (d *pipeDialer) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, errors.New("no packets here")
}

// Two addresses, as a name with A and AAAA has: DialParallel races them.
var twoAddresses = []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")}

// The context of the attempt that won is let go once the dial is over. As a child of the dial's context it stayed in
// memory as long as that one, and the context of the TUN inbound lives as long as the connection of Poros: a little
// memory for every connection through the TUN.
func TestDialParallelLetsGoOfTheWinner(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &pipeDialer{contexts: make(chan context.Context, 2)}
	conn, err := N.DialParallel(parent, d, N.NetworkTCP, M.ParseSocksaddrHostPort("example.com", 443), twoAddresses, false, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	winner := <-d.contexts
	// Either the attempt already ended or it detached. It must not be a live
	// child which first gets cancelled when the long-lived parent ends.
	before := winner.Err()
	cancel()
	if winner.Err() != before {
		t.Fatal("the context of the winning attempt is still a child of the dial's context")
	}
}

func TestDialParallelTransfersAfterCancellation(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "pong") }))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	destination := M.ParseSocksaddrHostPort("example.com", 443)
	for _, addresses := range [][]netip.Addr{nil, twoAddresses[:1], {twoAddresses[0], netip.MustParseAddr("192.0.2.2")}, twoAddresses} {
		ctx, cancel := context.WithCancel(t.Context())
		d := &pipeDialer{contexts: make(chan context.Context, 2)}
		d.connect = func(ctx context.Context, _ M.Socksaddr) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "tcp", server.Listener.Addr().String())
		}
		conn, err := N.DialParallel(ctx, d, N.NetworkTCP, destination, addresses, false, time.Hour)
		cancel()
		if len(addresses) == 0 {
			if err == nil || conn != nil || len(d.contexts) != 0 {
				t.Fatal("expected failure without dialing")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		// Start TLS after the race is over, then reuse the HTTP/2 session.
		transport := server.Client().Transport.(*http.Transport).Clone()
		transport.ForceAttemptHTTP2 = true
		transport.DialContext = func(context.Context, string, string) (net.Conn, error) { return conn, nil }
		client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
		for range 2 {
			response, err := client.Get(server.URL)
			if err != nil {
				conn.Close()
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil || string(body) != "pong" || response.ProtoMajor != 2 {
				t.Fatal("HTTP/2 exchange failed")
			}
		}
		transport.CloseIdleConnections()
		conn.Close()
	}
}

func TestDialParallelClosesLateSuccess(t *testing.T) {
	d := &pipeDialer{contexts: make(chan context.Context, 2)}
	late, peer := net.Pipe()
	defer peer.Close()
	defer late.Close()
	first := make(chan struct{})
	d.connect = func(ctx context.Context, destination M.Socksaddr) (net.Conn, error) {
		if destination.Addr.Is4() {
			close(first)
			<-ctx.Done()
			return late, nil
		}
		<-first
		conn, other := net.Pipe()
		other.Close()
		return conn, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := N.DialParallel(ctx, d, N.NetworkTCP, M.ParseSocksaddrHostPort("example.com", 443), twoAddresses, false, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	peer.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err = peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("losing connection not closed: %v", err)
	}
}

func BenchmarkDialParallelRetention(b *testing.B) {
	parent, cancel := context.WithCancel(b.Context())
	defer cancel()
	d := &pipeDialer{contexts: make(chan context.Context, 2)}
	measure := func() (int64, int) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc), runtime.NumGoroutine()
	}
	before, g := measure()
	for b.Loop() {
		conn, err := N.DialParallel(parent, d, N.NetworkTCP, M.ParseSocksaddrHostPort("example.com", 443), twoAddresses, false, time.Hour)
		if err != nil {
			b.Fatal(err)
		}
		conn.Close()
		<-d.contexts
	}
	after, n := measure()
	b.ReportMetric(float64(after-before)/float64(b.N), "retained-B/op")
	b.ReportMetric(float64(n-g), "extra-goroutines")
}

// A dial still under way stops with its context, as before the change.
func TestDialParallelStopsWithItsContext(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	d := &pipeDialer{contexts: make(chan context.Context, 2), block: true}
	done := make(chan error, 1)
	go func() {
		_, err := N.DialParallel(parent, d, N.NetworkTCP, M.ParseSocksaddrHostPort("example.com", 443), twoAddresses, false, time.Hour)
		done <- err
	}()
	<-d.contexts
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the dial succeeded after its context ended")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the dial did not stop with its context")
	}
}
