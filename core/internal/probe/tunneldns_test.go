package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	mDNS "github.com/miekg/dns"
)

type dohRefusal struct{}

func (dohRefusal) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusTooManyRequests, Status: "429 private-status", Body: http.NoBody}, nil
}

func TestDoHKeepsOnlyHTTPStatusCode(t *testing.T) {
	query := new(mDNS.Msg)
	query.SetQuestion("example.test.", mDNS.TypeA)
	_, err := askDoH(t.Context(), &http.Client{Transport: dohRefusal{}}, "https://example.test/dns-query?key=private", query)
	if err == nil || !strings.Contains(err.Error(), "429") || strings.Contains(err.Error(), "private") {
		t.Fatal("DoH lost the status code or exposed the URL or status text")
	}
}

// tunnelStub stands for an endpoint: UDP to port 53 goes to a socket that never answers, as in a network that keeps
// the port for its own resolvers, and TCP to port 443 reaches the DoH server of the test.
type tunnelStub struct {
	silent, doh string
	mu          sync.Mutex
	dialed      []M.Socksaddr
}

func (s *tunnelStub) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	s.mu.Lock()
	s.dialed = append(s.dialed, destination)
	s.mu.Unlock()
	var dialer net.Dialer
	switch {
	case N.NetworkName(network) == N.NetworkUDP && destination.Port == 53:
		return dialer.DialContext(ctx, "udp", s.silent)
	case N.NetworkName(network) == N.NetworkTCP && destination.Port == 443:
		return dialer.DialContext(ctx, "tcp", s.doh)
	}
	return nil, net.ErrClosed
}

func (s *tunnelStub) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, net.ErrClosed
}

// dohServer answers every A question with addr by RFC 8484 and makes the DoH client of the probes trust it.
func dohServer(t *testing.T, addr netip.Addr) string {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		query := new(mDNS.Msg)
		if err != nil || r.Header.Get("Content-Type") != dohMessage || query.Unpack(body) != nil {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		answer := new(mDNS.Msg)
		answer.SetReply(query)
		if query.Question[0].Qtype == mDNS.TypeA {
			answer.Answer = append(answer.Answer, &mDNS.A{
				Hdr: mDNS.RR_Header{Name: query.Question[0].Name, Rrtype: mDNS.TypeA, Class: mDNS.ClassINET, Ttl: 60},
				A:   addr.AsSlice(),
			})
		}
		wire, _ := answer.Pack()
		w.Header().Set("Content-Type", dohMessage)
		w.Write(wire)
	}))
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	previous := tunnelDoHTLS
	tunnelDoHTLS = &tls.Config{RootCAs: roots, ServerName: "example.com"}
	t.Cleanup(func() { tunnelDoHTLS = previous })
	return server.Listener.Addr().String()
}

// silentUDP is a socket on loopback that takes questions and answers none.
func silentUDP(t *testing.T) string {
	t.Helper()
	socket, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { socket.Close() })
	go func() {
		buffer := make([]byte, 2048)
		for {
			if _, _, err := socket.ReadFrom(buffer); err != nil {
				return
			}
		}
	}()
	return socket.LocalAddr().String()
}

// A network that lets no plain DNS out of the tunnel still resolves: DoH through the tunnel answers, at once rather
// than after the plain questions time out.
func TestLookupThroughTunnelByDoH(t *testing.T) {
	want := netip.MustParseAddr("192.0.2.7")
	stub := &tunnelStub{silent: silentUDP(t), doh: dohServer(t, want)}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	started := time.Now()
	addresses, err := lookupThroughTunnel(ctx, stub, "cp.cloudflare.com")
	if err != nil || len(addresses) != 1 || addresses[0] != want {
		t.Fatalf("the lookup through the tunnel: %v, %v", addresses, err)
	}
	if took := time.Since(started); took >= tunnelLookupAttempt {
		t.Errorf("DoH answered after %s, as if it waited for plain DNS", took)
	}
}

// A name resolved before the request is not looked up again by its dial, so that a timed request leaves the lookup
// out.
func TestTunnelNamesResolveAhead(t *testing.T) {
	var lookups atomic.Int32
	stub := &tunnelStub{}
	names := newTunnelNames(t.Context(), stub, func(context.Context, string) ([]netip.Addr, error) {
		lookups.Add(1)
		return []netip.Addr{netip.MustParseAddr("192.0.2.7")}, nil
	})
	if err := names.resolve(t.Context(), "http://cp.cloudflare.com/"); err != nil {
		t.Fatal(err)
	}
	_, _ = names.dial(t.Context(), "tcp", "cp.cloudflare.com:80")
	if err := names.resolve(t.Context(), "http://192.0.2.9/"); err != nil {
		t.Fatal(err)
	}
	if n := lookups.Load(); n != 1 {
		t.Errorf("%d lookups, not one", n)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.dialed) != 1 || stub.dialed[0] != M.ParseSocksaddr("192.0.2.7:80") {
		t.Errorf("the dial went to %v", stub.dialed)
	}
}
