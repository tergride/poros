//go:build (linux && !android) || (darwin && !ios)

package boxmain

import (
	"bytes"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func testHandedOffTraffic(t *testing.T) {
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
			testHandedOffStream(t, "tcp"+peer.family, peer.ip)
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

func testHandedOffStream(t *testing.T, network, ip string) {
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
	var conn *net.TCPConn
	data := make([]byte, 8195)
	for i := range 8 {
		request := handoffPayload(len(data), byte(i))
		if _, err := client.Write(request); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			// A direct outbound may wait for the first bytes before dialing.
			peer, err := server.AcceptTCP()
			if err != nil {
				t.Fatal(err)
			}
			defer peer.Close()
			_ = peer.SetDeadline(deadline)
			conn = peer
		}
		if _, err := io.ReadFull(conn, data); err != nil || !bytes.Equal(data, request) {
			t.Fatalf("stream block %d did not reach loopback intact: %v", i, err)
		}
		reply := handoffPayload(len(data), ^byte(i))
		if _, err := conn.Write(reply); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(client, data); err != nil || !bytes.Equal(data, reply) {
			t.Fatalf("stream block %d did not reach the tunnel client intact: %v", i, err)
		}
	}
}

// Only the isolated test network owns 192.0.2.0/29. A datagram addressed to
// its remote end reaches loopback only through the inbound's override rule.
func testHandedOffDatagram(t *testing.T) {
	testHandedOffUDP(t, "udp4", net.IPv4(192, 0, 2, 5))
}

func testHandedOffUDP(t *testing.T, network string, ip net.IP) {
	t.Helper()
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	target := &net.UDPAddr{IP: ip, Port: server.LocalAddr().(*net.UDPAddr).Port}
	client, err := net.DialUDP(network, nil, target)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	deadline := time.Now().Add(4 * time.Second)
	_ = server.SetDeadline(deadline)
	_ = client.SetDeadline(deadline)
	var b [1500]byte
	for i, size := range []int{7, 1200, 31} {
		request := handoffPayload(size, byte(i))
		if _, err := client.Write(request); err != nil {
			t.Fatal(err)
		}
		n, peer, err := server.ReadFromUDP(b[:])
		if err != nil || !bytes.Equal(b[:n], request) {
			t.Fatalf("%d-byte datagram did not reach loopback intact: %v", size, err)
		}
		reply := handoffPayload(size, ^byte(i))
		if _, err := server.WriteToUDP(reply, peer); err != nil {
			t.Fatal(err)
		}
		n, err = client.Read(b[:])
		if err != nil || !bytes.Equal(b[:n], reply) {
			t.Fatalf("%d-byte datagram did not reach the tunnel client intact: %v", size, err)
		}
	}
}

func handoffPayload(size int, seed byte) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*17+i/251) ^ seed
	}
	return data
}
