package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"PorosCore/internal/httperr"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	mDNS "github.com/miekg/dns"
)

// An endpoint needs an address before anything enters the tunnel, and a probe box would look the name up from this
// device; these are asked through the endpoint instead, like the profile's remote DNS in a running config. Plain DNS
// and DoH are asked at once: a network that keeps port 53 for its own resolvers mostly lets HTTPS out.
var (
	tunnelResolvers = []M.Socksaddr{
		M.ParseSocksaddr("1.1.1.1:53"),
		M.ParseSocksaddr("8.8.8.8:53"),
	}
	tunnelDoHServers = []string{"https://8.8.8.8/dns-query", "https://1.1.1.1/dns-query"}
	// tunnelDoHTLS verifies the DoH servers: nil takes the roots of the system; a test sets its own.
	tunnelDoHTLS *tls.Config
)

const (
	tunnelLookupAttempt = 2 * time.Second
	tunnelLookupLimit   = 10 * time.Second
	dohMessage          = "application/dns-message"
)

// exchanger asks one DNS server.
type exchanger func(ctx context.Context, query *mDNS.Msg) (*mDNS.Msg, error)

// tunnelNames resolves the names a probe dials through an endpoint, once per client: the request after resolve, or a
// warm request that redials, reuses the answer.
type tunnelNames struct {
	dialCtx  context.Context
	outbound N.Dialer
	lookup   func(ctx context.Context, host string) ([]netip.Addr, error)
	access   sync.Mutex
	resolved map[string][]netip.Addr
}

func newTunnelNames(dialCtx context.Context, outbound N.Dialer, lookup func(ctx context.Context, host string) ([]netip.Addr, error)) *tunnelNames {
	return &tunnelNames{dialCtx: dialCtx, outbound: outbound, lookup: lookup, resolved: make(map[string][]netip.Addr)}
}

func (n *tunnelNames) addresses(ctx context.Context, host string) ([]netip.Addr, error) {
	n.access.Lock()
	addresses, cached := n.resolved[host]
	n.access.Unlock()
	if cached {
		return addresses, nil
	}
	// The lookup ends with the request or with the dials of the probe; a request without a deadline, as some of a
	// speed test, gets a bound of its own.
	lookupCtx, cancel := context.WithTimeout(ctx, tunnelLookupLimit)
	defer cancel()
	defer context.AfterFunc(n.dialCtx, cancel)()
	addresses, err := n.lookup(lookupCtx, host)
	if err != nil {
		return nil, err
	}
	n.access.Lock()
	n.resolved[host] = addresses
	n.access.Unlock()
	return addresses, nil
}

func (n *tunnelNames) dial(ctx context.Context, _ string, addr string) (net.Conn, error) {
	destination := M.ParseSocksaddr(addr)
	if !destination.IsFqdn() {
		return n.outbound.DialContext(n.dialCtx, N.NetworkTCP, destination)
	}
	addresses, err := n.addresses(ctx, destination.Fqdn)
	if err != nil {
		return nil, err
	}
	return N.DialSerial(n.dialCtx, n.outbound, N.NetworkTCP, destination, addresses)
}

// resolve finds the name of page before a request to it, so that the request does not wait for the lookup.
func (n *tunnelNames) resolve(ctx context.Context, page string) error {
	parsed, err := url.Parse(page)
	if err != nil {
		return httperr.Request(err)
	}
	host := parsed.Hostname()
	if _, err := netip.ParseAddr(host); err == nil || host == "" {
		return nil
	}
	_, err = n.addresses(ctx, host)
	return httperr.Request(err)
}

func lookupThroughTunnel(ctx context.Context, dialer N.Dialer, host string) ([]netip.Addr, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	scope := adapter.NewScope(ctx, logger.NOP())
	defer scope.Close()
	plain := make([]exchanger, 0, len(tunnelResolvers))
	for _, server := range tunnelResolvers {
		udp := transport.NewUDPRaw(logger.NOP(), dns.NewTransportAdapter(C.DNSTypeUDP, "", nil), dialer, server)
		if err := udp.Start(adapter.StartStateStart, scope); err != nil {
			return nil, err
		}
		plain = append(plain, udp.Exchange)
	}
	doh, closeDoH := tunnelDoH(dialer)
	defer closeDoH()
	type found struct {
		addresses []netip.Addr
		err       error
	}
	answers := make(chan found, 2)
	for _, servers := range [][]exchanger{plain, doh} {
		go func() {
			addresses, err := askInTurn(ctx, servers, host)
			answers <- found{addresses, err}
		}()
	}
	var errs []error
	for range 2 {
		answer := <-answers
		if answer.err == nil {
			return answer.addresses, nil
		}
		errs = append(errs, answer.err)
	}
	return nil, E.Cause(errors.Join(errs...), "resolve ", host, " through the tunnel")
}

// askInTurn asks the servers one after another until one knows the name or ctx ends: a query or its answer lost in
// a tunnel still coming up is not the name's fault. An answer that the name has no address ends the asking.
func askInTurn(ctx context.Context, servers []exchanger, host string) ([]netip.Addr, error) {
	var lastErr error
	for attempt := 0; ctx.Err() == nil; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, tunnelLookupAttempt)
		addresses, err := exchangeAddresses(attemptCtx, servers[attempt%len(servers)], host)
		cancel()
		if err == nil {
			return addresses, nil
		}
		lastErr = err
		var rcode dns.RcodeError
		if errors.As(err, &rcode) {
			break
		}
	}
	if lastErr == nil {
		lastErr = ctx.Err()
	}
	return nil, lastErr
}

// tunnelDoH asks the DoH servers through the tunnel by RFC 8484, over one HTTPS client whose connections the closer
// ends.
func tunnelDoH(dialer N.Dialer) ([]exchanger, func()) {
	httpTransport := &http.Transport{
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			return dialer.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(address))
		},
		TLSClientConfig: tunnelDoHTLS.Clone(),
	}
	client := &http.Client{Transport: httpTransport}
	servers := make([]exchanger, 0, len(tunnelDoHServers))
	for _, server := range tunnelDoHServers {
		servers = append(servers, func(ctx context.Context, query *mDNS.Msg) (*mDNS.Msg, error) {
			return askDoH(ctx, client, server, query)
		})
	}
	return servers, httpTransport.CloseIdleConnections
}

func askDoH(ctx context.Context, client *http.Client, server string, query *mDNS.Msg) (*mDNS.Msg, error) {
	wire, err := query.Pack()
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server, bytes.NewReader(wire))
	if err != nil {
		return nil, httperr.Request(err)
	}
	request.Header.Set("Content-Type", dohMessage)
	request.Header.Set("Accept", dohMessage)
	response, err := client.Do(request)
	if err != nil {
		return nil, httperr.Request(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, E.New("DoH returned HTTP ", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, mDNS.MaxMsgSize))
	if err != nil {
		return nil, httperr.Request(err)
	}
	answer := new(mDNS.Msg)
	if err := answer.Unpack(body); err != nil {
		return nil, err
	}
	return answer, nil
}

func exchangeAddresses(ctx context.Context, exchange exchanger, host string) ([]netip.Addr, error) {
	for _, queryType := range []uint16{mDNS.TypeA, mDNS.TypeAAAA} {
		query := new(mDNS.Msg)
		query.SetQuestion(mDNS.Fqdn(host), queryType)
		response, err := exchange(ctx, query)
		if err != nil {
			return nil, err
		}
		if response.Rcode != mDNS.RcodeSuccess {
			return nil, dns.RcodeError(response.Rcode)
		}
		var addresses []netip.Addr
		for _, answer := range response.Answer {
			switch record := answer.(type) {
			case *mDNS.A:
				addresses = append(addresses, M.AddrFromIP(record.A))
			case *mDNS.AAAA:
				addresses = append(addresses, M.AddrFromIP(record.AAAA))
			}
		}
		if len(addresses) > 0 {
			return addresses, nil
		}
	}
	return nil, E.New("no address for ", host)
}
