// Package netcheck asks outside services who sees the user: the address with and without the VPN, and the DNS
// servers that resolve the user's names, to tell a DNS leak. The services are listed here and nowhere else, so
// one can be replaced without touching the rest. Every request reveals the user's address to the service; the
// engine sends none while the user has the check turned off.
package netcheck

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"PorosCore/internal/httperr"
)

// Info is what a service knows about an address.
type Info struct {
	IP string
	// CountryCode is ISO 3166, upper case.
	CountryCode string
	City        string
	// ISP is the provider's name; ASN its autonomous system, 0 when unknown.
	ISP string
	ASN int
}

// Service is one source of Info for the address a request comes from.
type Service struct {
	URL   string
	Parse func(body []byte) (Info, error)
}

// Services are asked in turn until one answers: all over HTTPS, without keys.
var Services = []Service{
	{URL: "https://ipleak.net/json/", Parse: parseIPLeak},
	{URL: "https://ipinfo.io/json", Parse: parseIPInfo},
	{URL: "https://ipwho.is/", Parse: parseIPWho},
}

// LeakService is bash.ws: it hands out a test ID, sees which DNS servers ask for names under it, and lists them.
var LeakService = "https://bash.ws"

// ProbePattern identifies only the synthetic names used by the two DNS checks.
// FakeIP must leave these to the same resolver rules as a real lookup.
const ProbePattern = `(?i)^(?:(?:[1-9]|10)\.[a-z0-9]{1,63}\.bash\.ws|[0-9a-f]{40}-[1-4]\.ipleak\.net)\.?$`

const (
	requestTimeout = 8 * time.Second
	maxBody        = 64 << 10
	// probes are the names resolved in a leak test; each may go to another server of the user's resolvers.
	probes       = 10
	probeTimeout = 3 * time.Second
)

// Lookup tries the next service if a proxy or translator reports a different address family.
func Lookup(ctx context.Context, client *http.Client, services []Service, family int) (Info, error) {
	var errs []error
	for _, service := range services {
		if ctx.Err() != nil {
			return Info{}, ctx.Err()
		}
		body, err := get(ctx, client, service.URL)
		if err == nil {
			var info Info
			if info, err = service.Parse(body); err == nil {
				addr := address(info.IP)
				if addr.IsValid() && (addr.Is4() == (family == 4)) {
					info.IP = addr.String()
					return info, nil
				}
				err = fmt.Errorf("the service did not return an IPv%d address", family)
			}
		}
		errs = append(errs, fmt.Errorf("%s: %w", hostOf(service.URL), err))
	}
	if len(errs) == 0 {
		return Info{}, errNoAddress
	}
	return Info{}, errors.Join(errs...)
}

func address(text string) netip.Addr {
	addr, err := netip.ParseAddr(strings.TrimSpace(text))
	if err != nil || addr.Zone() != "" || !addr.IsGlobalUnicast() {
		return netip.Addr{}
	}
	return addr.Unmap()
}

// Resolver resolves a name the way the user's programs do. Even a negative
// answer can reach the test service, so only its observations prove a leak.
type Resolver func(ctx context.Context, host string) error

var testID = regexp.MustCompile(`^[0-9a-zA-Z]{1,63}$`)

// Leak runs a leak test: resolve names under a fresh test ID, then ask which DNS servers asked for them.
func Leak(ctx context.Context, client *http.Client, base string, resolve Resolver) ([]Info, error) {
	base = strings.TrimRight(base, "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("invalid leak test service address")
	}
	body, err := get(ctx, client, base+"/id")
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(string(body))
	if !testID.MatchString(id) {
		return nil, errors.New("the leak test service gave no test ID")
	}
	host := u.Hostname()
	var results [probes]error
	var wg sync.WaitGroup
	for i := 1; i <= probes; i++ {
		wg.Go(func() {
			probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
			defer cancel()
			results[i-1] = resolve(probeCtx, fmt.Sprintf("%d.%s.%s", i, id, host))
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var servers []Info
	if body, err = get(ctx, client, base+"/dnsleak/test/"+id+"?json=2"); err == nil {
		servers, err = parseLeak(body)
	}
	if err == nil {
		return servers, nil
	}
	// Resolver errors can contain the test ID and the user's DNS addresses.
	var failed, timedOut int
	for _, result := range results {
		if result != nil {
			failed++
			if errors.Is(result, context.DeadlineExceeded) {
				timedOut++
			}
		}
	}
	return nil, fmt.Errorf("DNS probes: %d/%d failed (%d timed out): %w", failed, probes, timedOut, err)
}

// LeakFallback uses a fresh IPLeak session. Only the system resolver should
// see the random names. Fetch the accumulated result through the VPN with
// the session's HTTP Host, so the proxy never resolves a probe itself.
func LeakFallback(ctx context.Context, client *http.Client, resolve Resolver) ([]Info, error) {
	var key [20]byte
	rand.Read(key[:])
	session := hex.EncodeToString(key[:])
	var wg sync.WaitGroup
	var last string
	for i := 1; i <= 4; i++ {
		host := fmt.Sprintf("%s-%d.ipleak.net", session, i)
		last = host
		wg.Go(func() {
			probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
			defer cancel()
			_ = resolve(probeCtx, host)
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipleak.net/dnsdetection/", nil)
	if err != nil {
		return nil, httperr.Request(err)
	}
	request.Host = last
	body, err := fetch(client, request)
	if err != nil {
		return nil, err
	}
	var result struct {
		IP map[string]json.RawMessage `json:"ip"`
	}
	if json.Unmarshal(body, &result) != nil || len(result.IP) == 0 || len(result.IP) > 64 {
		return nil, errors.New("ipleak.net did not report a valid DNS server list")
	}
	var ips []string
	for name := range result.IP {
		ip := address(name)
		if !ip.IsValid() || ip.IsPrivate() {
			return nil, errNoAddress
		}
		ips = append(ips, ip.String())
	}
	slices.Sort(ips)
	ips = slices.Compact(ips)
	servers := make([]Info, len(ips))
	for i, ip := range ips {
		servers[i].IP = ip
		// Metadata is optional. Bound the number of secondary requests even
		// when many resolvers were observed.
		if i < 8 {
			wg.Go(func() {
				body, err := get(ctx, client, "https://ipleak.net/json/"+ip)
				if err != nil {
					return
				}
				if info, err := parseIPLeak(body); err == nil && address(info.IP).String() == ip {
					info.IP = ip
					servers[i] = info
				}
			})
		}
	}
	wg.Wait()
	return servers, nil
}

func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, httperr.Request(err)
	}
	return fetch(client, request)
}

func fetch(client *http.Client, request *http.Request) ([]byte, error) {
	ctx, cancel := context.WithTimeout(request.Context(), requestTimeout)
	defer cancel()
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request.WithContext(ctx))
	if err != nil {
		return nil, httperr.Request(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if len(body) > maxBody {
		return nil, errors.New("the service response is too large")
	}
	if err != nil {
		return nil, httperr.Request(err)
	}
	return body, nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "IP service"
	}
	return u.Hostname()
}

var (
	errNoAddress     = errors.New("the answer has no address")
	errInvalidAnswer = errors.New("invalid service response")
)

func parseIPLeak(body []byte) (Info, error) {
	var answer struct {
		IP          string `json:"ip"`
		CountryCode string `json:"country_code"`
		City        string `json:"city_name"`
		ISP         string `json:"isp_name"`
		ASN         int    `json:"as_number"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return Info{}, errInvalidAnswer
	}
	if answer.IP == "" {
		return Info{}, errNoAddress
	}
	return Info{IP: answer.IP, CountryCode: strings.ToUpper(answer.CountryCode), City: answer.City, ISP: answer.ISP, ASN: answer.ASN}, nil
}

func parseIPInfo(body []byte) (Info, error) {
	var answer struct {
		IP      string `json:"ip"`
		Country string `json:"country"`
		City    string `json:"city"`
		Org     string `json:"org"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return Info{}, errInvalidAnswer
	}
	if answer.IP == "" {
		return Info{}, errNoAddress
	}
	asn, isp := splitAS(answer.Org)
	return Info{IP: answer.IP, CountryCode: strings.ToUpper(answer.Country), City: answer.City, ISP: isp, ASN: asn}, nil
}

func parseIPWho(body []byte) (Info, error) {
	var answer struct {
		IP          string `json:"ip"`
		Success     bool   `json:"success"`
		Message     string `json:"message"` // Validate its type without publishing the service's text.
		CountryCode string `json:"country_code"`
		City        string `json:"city"`
		Connection  struct {
			ASN int    `json:"asn"`
			ISP string `json:"isp"`
		} `json:"connection"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return Info{}, errInvalidAnswer
	}
	if !answer.Success {
		return Info{}, errors.New("the service refused the request")
	}
	if answer.IP == "" {
		return Info{}, errNoAddress
	}
	return Info{IP: answer.IP, CountryCode: strings.ToUpper(answer.CountryCode), City: answer.City, ISP: answer.Connection.ISP, ASN: answer.Connection.ASN}, nil
}

// splitAS reads "AS64500 Example Networks" into the number and the name.
func splitAS(text string) (int, string) {
	text = strings.TrimSpace(text)
	head, rest, _ := strings.Cut(text, " ")
	if len(head) > 2 && strings.EqualFold(head[:2], "AS") {
		if asn, err := strconv.ParseUint(head[2:], 10, 32); err == nil {
			return int(asn), strings.TrimSpace(rest)
		}
	}
	return 0, text
}

func parseLeak(body []byte) ([]Info, error) {
	var records []struct {
		Type    string `json:"type"`
		IP      string `json:"ip"`
		Country string `json:"country"`
		City    string `json:"city_name"`
		ASN     string `json:"asn"`
	}
	if json.Unmarshal(body, &records) != nil {
		return nil, errInvalidAnswer
	}
	servers := []Info{}
	for _, record := range records {
		switch record.Type {
		case "error":
			return nil, errors.New("the leak test service could not identify DNS servers")
		case "dns":
			addr := address(record.IP)
			if !addr.IsValid() {
				return nil, errNoAddress
			}
			asn, isp := splitAS(record.ASN)
			servers = append(servers, Info{IP: addr.String(), CountryCode: strings.ToUpper(record.Country), City: record.City, ISP: isp, ASN: asn})
		}
	}
	if len(servers) == 0 {
		return nil, errors.New("the leak test service reported no DNS servers")
	}
	return servers, nil
}
