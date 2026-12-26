//go:build darwin && !ios

package boxmain

import (
	"bytes"
	"errors"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/sys/unix"
)

func init() {
	testProbe = probeUtun
	testDualStack = testUtunTraffic
}

func testUtunTraffic(t *testing.T) {
	const v6 = "2001:db8:1::5"
	t.Run("udp6", func(t *testing.T) {
		testHandedOffUDP(t, "udp6", net.ParseIP(v6))
	})
	for _, peer := range []struct {
		family, ip string
		qtype      uint16
		want       string
	}{
		{"4", "192.0.2.5", dns.TypeA, "192.0.2.77"},
		{"6", v6, dns.TypeAAAA, "2001:db8::77"},
	} {
		t.Run("tcp"+peer.family, func(t *testing.T) {
			testUtunStream(t, "tcp"+peer.family, peer.ip)
		})
		for _, proto := range []string{"udp", "tcp"} {
			t.Run("dns-"+proto+peer.family, func(t *testing.T) {
				client := dns.Client{Net: proto + peer.family, Timeout: 2 * time.Second}
				query := new(dns.Msg).SetQuestion("poros.example.", peer.qtype)
				reply, _, err := client.Exchange(query, net.JoinHostPort(peer.ip, "53"))
				if err != nil {
					t.Fatal(err)
				}
				if reply.Rcode != dns.RcodeSuccess || len(reply.Answer) != 1 {
					t.Fatalf("unexpected DNS status %d, answers %d", reply.Rcode, len(reply.Answer))
				}
				var got net.IP
				switch record := reply.Answer[0].(type) {
				case *dns.A:
					got = record.A
				case *dns.AAAA:
					got = record.AAAA
				}
				if reply.Answer[0].Header().Rrtype != peer.qtype || got.String() != peer.want {
					t.Fatal("DNS response does not match the test hosts entry")
				}
			})
		}
	}
}

func testUtunStream(t *testing.T, network, ip string) {
	t.Helper()
	server, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	deadline := time.Now().Add(4 * time.Second)
	_ = server.SetDeadline(deadline)
	port := strconv.Itoa(server.Addr().(*net.TCPAddr).Port)
	client, err := net.DialTimeout(network, net.JoinHostPort(ip, port), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(deadline)
	request := bytes.Repeat([]byte("poros-tcp"), 1024)
	if _, err := client.Write(request); err != nil {
		t.Fatal(err)
	}
	conn, err := server.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	data := make([]byte, len(request))
	if _, err := io.ReadFull(conn, data); err != nil || !bytes.Equal(data, request) {
		t.Fatalf("stream did not reach loopback intact: %v", err)
	}
	reply := bytes.Repeat([]byte("tcp-poros"), 1024)
	if _, err := conn.Write(reply); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(client, data); err != nil || !bytes.Equal(data, reply) {
		t.Fatalf("stream did not reach tunnel client intact: %v", err)
	}
}

// Distinguish an unusable descriptor from a failure in the inbound or its poller.
func probeUtun(fd int) error {
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(192, 0, 2, 5), Port: 43210})
	if err != nil {
		return err
	}
	defer conn.Close()
	probe := []byte("poros-device-test")
	if _, err := conn.Write(probe); err != nil {
		return err
	}
	var packet [2048]byte
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		n, _, err := unix.Recvfrom(fd, packet[:], unix.MSG_DONTWAIT)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("utun returned EOF")
		}
		if bytes.HasSuffix(packet[:n], probe) {
			return nil
		}
	}
	return errors.New("kernel did not deliver the test datagram to utun")
}
