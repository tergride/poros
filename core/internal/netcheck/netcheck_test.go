package netcheck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
)

// The answers are shaped like the real ones of 2026-11-05, with documentation addresses and AS numbers.
const (
	ipLeakAnswer = `{"as_number":64500,"isp_name":"Example Networks","as_network":"203.0.113.0/24","country_code":"DE",` +
		`"country_name":"Germany","region_name":"Hesse","city_name":"Frankfurt am Main","latitude":50.1,"longitude":8.6,` +
		`"ip":"203.0.113.10","reverse":"","query_text":"203.0.113.10","query_type":"myip"}`
	ipInfoAnswer = `{"ip":"203.0.113.11","city":"Amsterdam","region":"North Holland","country":"NL","loc":"52.37,4.89",` +
		`"org":"AS64501 Example Hosting B.V.","postal":"1012","timezone":"Europe/Amsterdam"}`
	ipWhoAnswer = `{"ip":"203.0.113.12","success":true,"type":"IPv4","country":"Finland","country_code":"FI","city":"Helsinki",` +
		`"connection":{"asn":64502,"org":"Example Oy","isp":"Example Telecom","domain":"example.fi"}}`
	leakAnswer = `[{"ip":"198.51.100.20","country":"de","country_name":"Germany","asn":"AS64500 Example Networks","org":"Example Networks",` +
		`"region_name":"Hesse","city_name":"Frankfurt am Main","type":"ip"},` +
		`{"ip":"192.0.2.53","country":"us","country_name":"United States","asn":"AS64510 Example DNS","type":"dns"},` +
		`{"ip":"192.0.2.54","country":"us","country_name":"United States","asn":"AS64510 Example DNS","type":"dns"},` +
		`{"ip":"","type":"conclusion"}]`
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLeakFallback(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]bool{}
	probe := regexp.MustCompile(ProbePattern)
	resolve := func(_ context.Context, host string) error {
		mu.Lock()
		defer mu.Unlock()
		if !probe.MatchString(host) || seen[host] {
			t.Errorf("unexpected probe %q", host)
		}
		seen[host] = true
		return errors.New("negative answer")
	}
	detection := `{"ip":{"203.0.113.10":4,"2001:db8::53":1}}`
	client := &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "ipleak.net" || r.URL.Scheme != "https" {
			t.Errorf("unexpected destination %v", r.URL)
		}
		body := ipLeakAnswer
		if r.URL.Path == "/dnsdetection/" {
			if len(seen) != 4 || !seen[r.Host] {
				t.Error("session did not match system queries")
			}
			body = detection
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	got, err := LeakFallback(t.Context(), client, resolve)
	if err != nil || len(got) != 2 || got[0].IP != "2001:db8::53" || got[0].ISP != "" || got[1].ASN != 64500 {
		t.Fatalf("fallback: %+v, %v", got, err)
	}
	for _, invalid := range []string{`{"ip":[]}`, `{"ip":{"127.0.0.1":1}}`, `{"ip":{"bad":1}}`} {
		clear(seen)
		detection = invalid
		if _, err := LeakFallback(t.Context(), client, resolve); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}

func TestParsers(t *testing.T) {
	cases := []struct {
		name  string
		parse func([]byte) (Info, error)
		body  string
		want  Info
	}{
		{"ipleak", parseIPLeak, ipLeakAnswer, Info{"203.0.113.10", "DE", "Frankfurt am Main", "Example Networks", 64500}},
		{"ipinfo", parseIPInfo, ipInfoAnswer, Info{"203.0.113.11", "NL", "Amsterdam", "Example Hosting B.V.", 64501}},
		{"ipwho", parseIPWho, ipWhoAnswer, Info{"203.0.113.12", "FI", "Helsinki", "Example Telecom", 64502}},
	}
	for _, c := range cases {
		got, err := c.parse([]byte(c.body))
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v", c.name, got, err)
		}
	}
	if _, err := parseIPWho([]byte(`{"success":false,"message":"limit reached"}`)); err == nil {
		t.Error("ipwho.is refusing must be an error, so the next service is asked")
	}
}

func serve(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestLookupFallsBackToTheNextService(t *testing.T) {
	server := serve(t, map[string]string{"/b": ipInfoAnswer})
	services := []Service{
		{URL: server.URL + "/a", Parse: parseIPLeak},
		{URL: server.URL + "/b", Parse: parseIPInfo},
	}
	info, err := Lookup(context.Background(), server.Client(), services, 4)
	if err != nil || info.IP != "203.0.113.11" {
		t.Fatalf("Lookup: %+v, %v", info, err)
	}
	if _, err = Lookup(context.Background(), server.Client(), services[:1], 4); err == nil {
		t.Fatal("with every service down Lookup must fail")
	}
}

func TestLookupKeepsRejectedRedirectPrivate(t *testing.T) {
	denied := errors.New("private-policy")
	client := &http.Client{
		Transport: testTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusFound, Body: http.NoBody,
				Header: http.Header{"Location": {"/private-target?key=private-token"}},
			}, nil
		}),
		CheckRedirect: func(r *http.Request, _ []*http.Request) error {
			return fmt.Errorf("%s: %w", r.URL, denied)
		},
	}
	service := Service{URL: "http://private-user:private-password@127.0.0.1:8080/private-path", Parse: parseIPInfo}
	_, err := Lookup(t.Context(), client, []Service{service}, 4)
	if !errors.Is(err, denied) || !strings.HasPrefix(err.Error(), "127.0.0.1: ") || strings.Contains(err.Error(), "private-") {
		t.Fatal("expected a safe host and a recognizable redirect denial")
	}
	service.URL += "%zz"
	if _, err := Lookup(t.Context(), client, []Service{service}, 4); err == nil || strings.Contains(err.Error(), "private-") {
		t.Fatal("an invalid request URL exposed private details")
	}
}

func TestLookupKeepsResponseDetailsPrivate(t *testing.T) {
	for _, tc := range []struct {
		code int
		body io.Reader
		want string
	}{
		{503, strings.NewReader("private-body"), "status 503"},
		{200, strings.NewReader(`{"success":false,"message":"private-refusal"}`), "the service refused the request"},
		{200, strings.NewReader(`{"connection":{"asn":1234567890123456789012345}}`), "invalid service response"},
		{200, iotest.ErrReader(errors.New("private-read")), "HTTP request failed"},
	} {
		client := &http.Client{Transport: testTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: tc.code, Status: fmt.Sprintf("%d private-status", tc.code), Body: io.NopCloser(tc.body),
			}, nil
		})}
		_, err := Lookup(t.Context(), client, []Service{{URL: "http://127.0.0.1/", Parse: parseIPWho}}, 4)
		if err == nil || err.Error() != "127.0.0.1: "+tc.want {
			t.Errorf("expected only the service name and %q", tc.want)
		}
	}
}

func TestLookupRequiresACompleteAnswerOfTheRequestedFamily(t *testing.T) {
	server := serve(t, map[string]string{
		"/large": ipInfoAnswer + strings.Repeat(" ", maxBody),
		"/bad":   `{"ip":"not an address"}`,
		"/v6":    `{"ip":"2001:db8::4"}`,
		"/v4":    `{"ip":" ::ffff:203.0.113.42 "}`,
	})
	var services []Service
	for _, path := range []string{"/large", "/bad", "/v6", "/v4"} {
		services = append(services, Service{URL: server.URL + path, Parse: parseIPInfo})
	}
	for family, want := range map[int]string{4: "203.0.113.42", 6: "2001:db8::4"} {
		got, err := Lookup(t.Context(), server.Client(), services, family)
		if err != nil || got.IP != want {
			t.Errorf("IPv%d: got %+v, %v", family, got, err)
		}
	}
	if _, err := Lookup(t.Context(), server.Client(), services[:3], 4); err == nil {
		t.Fatal("accepted an unusable IPv4 answer")
	}
}

func TestLeakNeedsEvidenceOfResolvers(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `[{"type":"conclusion"}]`, `[{"type":"dns","ip":"bad"}]`} {
		if _, err := parseLeak([]byte(raw)); err == nil {
			t.Errorf("accepted %s as a DNS measurement", raw)
		}
	}
}

func TestLeakProbesUnderTheTestID(t *testing.T) {
	server := serve(t, map[string]string{"/id": "00d1e2f3a4b5c6d7\n", "/dnsleak/test/00d1e2f3a4b5c6d7": leakAnswer})
	var mu sync.Mutex
	var asked []string
	resolve := func(_ context.Context, host string) error {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, host)
		return nil
	}
	servers, err := Leak(context.Background(), server.Client(), server.URL, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != probes || !strings.HasSuffix(asked[0], ".00d1e2f3a4b5c6d7.127.0.0.1") {
		t.Errorf("probes: %v", asked)
	}
	if len(servers) != 2 || servers[0] != (Info{"192.0.2.53", "US", "", "Example DNS", 64510}) {
		t.Errorf("servers: %+v", servers)
	}

	failing := serve(t, map[string]string{"/id": "abc", "/dnsleak/test/abc": `[{"type":"error","text":"No DNS servers found."}]`})
	if _, err = Leak(context.Background(), failing.Client(), failing.URL, resolve); err == nil {
		t.Error("an error record must fail the test")
	}
	unanswered := func(context.Context, string) error { return context.DeadlineExceeded }
	if _, err = Leak(t.Context(), failing.Client(), failing.URL, unanswered); err == nil || !strings.Contains(err.Error(), "10/10 failed (10 timed out)") {
		t.Errorf("missing probe diagnostics: %v", err)
	}
	negative := func(context.Context, string) error { return errors.New("no such host") }
	if servers, err = Leak(t.Context(), server.Client(), server.URL, negative); err != nil || len(servers) != 2 {
		t.Errorf("the service saw the queries despite negative answers: %v, %v", servers, err)
	}
}
