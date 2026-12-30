package engine

import (
	"context"
	"encoding/base64"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const testUUID = "b831381d-6324-4d53-ad4f-8cda48b30811"

// provider is a subscription server on loopback.
type provider struct {
	mu      sync.Mutex
	status  int
	body    string
	headers map[string]string
	agents  []string
	hwids   []string
	url     string
}

func newProvider(t *testing.T) *provider {
	t.Helper()
	p := &provider{status: http.StatusOK, headers: map[string]string{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.agents = append(p.agents, r.UserAgent())
		p.hwids = append(p.hwids, r.Header.Get("X-Hwid"))
		for name, value := range p.headers {
			w.Header().Set(name, value)
		}
		w.WriteHeader(p.status)
		io.WriteString(w, p.body)
	}))
	t.Cleanup(server.Close)
	// The token stands for the secret a real subscription link carries.
	p.url = server.URL + "/u/secret-token"
	return p
}

func (p *provider) serve(status int, lines ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status, p.body = status, strings.Join(lines, "\n")
}

func (p *provider) requests() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.agents)
}

func vless(host, name string) string {
	return vlessPath(host, name, "/ws")
}

func vlessPath(host, name, path string) string {
	return "vless://" + testUUID + "@" + host + ":443?security=tls&type=ws&path=" + url.QueryEscape(path) + "#" + url.PathEscape(name)
}

func checkSubscriptionReveal(t *testing.T, e *Engine, id, want, wantReason string) {
	t.Helper()
	got, err := e.Handlers()[MethodSubscriptionsReveal](t.Context(), []byte(jsonText(t, ByID{ID: id})))
	if wantReason != "" {
		if reason(err) != wantReason {
			t.Fatalf("expected subscription reveal to fail with %s, got %v", wantReason, err)
		}
		return
	}
	if err != nil || jsonText(t, got) != jsonText(t, map[string]string{"url": want}) {
		t.Fatalf("subscription reveal did not return the original link: %v", err)
	}
}

func TestAddSubscriptionRejectsLinks(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	for link, want := range map[string]string{
		"":                    ReasonInvalidURL,
		"sub.example.com/u/1": ReasonInvalidURL,
		"https://":            ReasonInvalidURL,
		"https://:443/a":      ReasonInvalidURL,
		"https://a:0":         ReasonInvalidURL,
		"https://a:65536":     ReasonInvalidURL,
		"https://a:bad":       ReasonInvalidURL,
		"ftp://sub.example":   ReasonInvalidURL,
		// The simple mode adds no server by hand and tells the user why.
		vless("de.example.com", "DE"): ReasonSingleServer,
		"trojan://@broken.example":    ReasonSingleServer,
	} {
		if _, err := e.AddSubscription(t.Context(), AddSubscription{URL: link}); reason(err) != want {
			t.Errorf("%q: expected %s, got %v", link, want, err)
		}
	}
	if len(*events) != 0 {
		t.Fatalf("nothing was added, so nothing is announced: %+v", *events)
	}
}

func TestAddSubscription(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	e.now = func() time.Time { return time.UnixMilli(1_000_000) }
	p := newProvider(t)
	p.headers["Profile-Title"] = "base64:" + base64.StdEncoding.EncodeToString([]byte("Основная подписка"))
	p.headers["Subscription-Userinfo"] = "upload=100; download=200; total=1000; expire=1765497600"
	p.serve(http.StatusOK,
		vless("de.example.com", "🇩🇪 Germany"),
		vless("nl.example.com", "🇳🇱 Netherlands"),
		"juicity://key@198.51.100.7:443#Juicity",
		"juicity://key@198.51.100.8:443#Juicity2",
		"trojan://@t.example.com#Broken",
	)

	update, err := e.AddSubscription(t.Context(), AddSubscription{URL: " " + p.url + " "})
	if err != nil {
		t.Fatalf("AddSubscription: %v", err)
	}
	sub := update.Group
	parsed, _ := url.Parse(p.url)
	if sub.Name != "Основная подписка" || sub.Host != parsed.Hostname() || sub.Servers != 2 || sub.Skipped != 3 || sub.UpdatedAt == 0 ||
		sub.Upload != 100 || sub.Download != 200 || sub.Total != 1000 || sub.Expire != 1765497600000 || sub.Error != "" {
		t.Fatalf("subscription %+v", sub)
	}
	checkSubscriptionReveal(t, e, sub.ID, p.url, "")
	if update.Added != 2 || update.Removed != 0 || update.Changed != 0 ||
		!reflect.DeepEqual(update.AddedNames, []string{"🇩🇪 Germany", "🇳🇱 Netherlands"}) {
		t.Fatalf("changes %+v", update)
	}
	wantSkips := []SkipReason{
		{Reason: "juicity:// links are not supported", Unsupported: true, Count: 2, Names: []string{"Juicity", "Juicity2"}},
		{Reason: "the Trojan password is missing", Count: 1, Names: []string{"Broken"}},
	}
	if !reflect.DeepEqual(update.Skips, wantSkips) {
		t.Fatalf("skips\n got %+v\nwant %+v", update.Skips, wantSkips)
	}
	if !reflect.DeepEqual(p.agents, []string{"Poros/0.1.0"}) {
		t.Fatalf("user agents %q", p.agents)
	}
	if len(*events) != 2 || (*events)[0].method != EventGroupsChanged || (*events)[1].params != (ServersChanged{sub.ID}) {
		t.Fatalf("adding must announce the subscriptions and the servers: %+v", *events)
	}

	servers, _ := e.Servers(ServersQuery{})
	want := []Server{
		{GroupID: sub.ID, Name: "🇩🇪 Germany", Protocol: "vless", Host: "de.example.com", Port: 443, Country: "DE"},
		{GroupID: sub.ID, Name: "🇳🇱 Netherlands", Protocol: "vless", Host: "nl.example.com", Port: 443, Country: "NL"},
	}
	for i := range servers {
		if servers[i].ID == "" {
			t.Fatalf("server %d has no ID", i)
		}
		want[i].ID = servers[i].ID
	}
	if !reflect.DeepEqual(servers, want) {
		t.Fatalf("servers\n got %+v\nwant %+v", servers, want)
	}

	if _, err = e.AddSubscription(t.Context(), AddSubscription{URL: p.url}); reason(err) != ReasonDuplicate || p.requests() != 1 {
		t.Fatalf("the same link twice is refused before downloading: %v, %d requests", err, p.requests())
	}
	other := newProvider(t)
	other.serve(http.StatusOK, vless("fi.example.com", ""))
	named, err := e.AddSubscription(t.Context(), AddSubscription{URL: other.url, Name: " Work "})
	if err != nil || named.Group.Name != "Work" {
		t.Fatalf("the user's name wins over the host: %+v, %v", named.Group, err)
	}
	if named.Group.AddedAt <= sub.AddedAt || named.Group.UpdatedAt != sub.UpdatedAt {
		t.Fatalf("same-millisecond additions must preserve order and actual update times: %d, %d (updated %d, %d)", sub.AddedAt, named.Group.AddedAt, sub.UpdatedAt, named.Group.UpdatedAt)
	}
	if servers, _ = e.Servers(ServersQuery{GroupID: named.Group.ID}); len(servers) != 1 || servers[0].Name != "fi.example.com:443" {
		t.Fatalf("a server without a name is named by its address: %+v", servers)
	}
	list, _ := e.Groups()
	if len(list) != 2 || list[0].ID != sub.ID || list[1].ID != named.Group.ID {
		t.Fatalf("subscriptions keep the order they were added in: %+v", list)
	}
}

func TestSubscriptionViewAndReveal(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	const link = "https://demo:test-pass@provider.invalid:8443/path-secret?token=query-secret"
	feed := feedTransport{"/path-secret": []byte(vless("one.example", "One"))}
	e.client.Transport = auditTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != link {
			t.Error("the provider request lost part of the subscription link")
		}
		return feed.RoundTrip(r)
	})
	check := func(method string, value any) {
		t.Helper()
		text := jsonText(t, value)
		for _, private := range []string{`"url":`, "test-pass", "path-secret", "query-secret"} {
			if strings.Contains(text, private) {
				t.Fatalf("%s exposed a subscription link", method)
			}
		}
	}
	h := e.Handlers()
	call := func(method string, params any) any {
		t.Helper()
		got, err := h[method](t.Context(), []byte(jsonText(t, params)))
		if err != nil {
			t.Fatalf("%s failed: %v", method, err)
		}
		check(method, got)
		return got
	}
	manual := call(MethodGroupsAdd, AddGroup{Name: "Local"}).(Group)
	added := call(MethodSubscriptionsAdd, AddSubscription{URL: link}).(SubscriptionUpdate)
	if manual.Host != "" || added.Group.Host != "provider.invalid" {
		t.Fatal("expected only the subscription hostname")
	}
	name := "Renamed"
	call(MethodGroupsConfigure, ConfigureGroup{ID: added.Group.ID, Name: &name})
	feed["/path-secret"] = []byte(vless("two.example", "Two"))
	updated := call(MethodSubscriptionsUpdate, ByID{ID: added.Group.ID}).(SubscriptionUpdate)
	if updated.Group.Host != added.Group.Host || updated.Group.Name != name || updated.Added != 1 || updated.Removed != 1 {
		t.Fatal("the subscription did not refresh using its saved link")
	}
	list := call(MethodGroupsList, nil).([]Group)
	if len(list) != 2 || list[0].Host != added.Group.Host || list[1].Host != "" {
		t.Fatal("incorrect hostnames in the group list")
	}
	checkSubscriptionReveal(t, e, added.Group.ID, link, "")
	checkSubscriptionReveal(t, e, "missing", "", ReasonNotFound)
	checkSubscriptionReveal(t, e, manual.ID, "", ReasonInvalidValue)
	lost := groupRecord{ID: newID(), Kind: GroupSubscription, Lost: []string{"url"}}
	if err := e.storeGroup(lost, []serverRecord{}); err != nil {
		t.Fatal(err)
	}
	checkSubscriptionReveal(t, e, lost.ID, "", ReasonSecretsLost)
	for _, ev := range *events {
		check(ev.method, ev.params)
	}
}

func TestAddSubscriptionFailures(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	unreachable := gone.URL + "/u/secret-token"
	gone.Close()

	for name, tt := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"error page":       {http.StatusNotFound, "gone", ReasonFetchFailed},
		"empty":            {http.StatusOK, " \n", ReasonNoServers},
		"only unsupported": {http.StatusOK, "juicity://key@198.51.100.7:443#Juicity", ReasonNoServers},
		"no format":        {http.StatusOK, `{"log": {}}`, ReasonInvalidSubscription},
		"unreachable":      {0, "", ReasonFetchFailed},
	} {
		t.Run(name, func(t *testing.T) {
			e, events := openTest(t, tempDir(t))
			link := unreachable
			if tt.status != 0 {
				p := newProvider(t)
				p.serve(tt.status, tt.body)
				link = p.url
			}
			_, err := e.AddSubscription(t.Context(), AddSubscription{URL: link})
			if reason(err) != tt.want {
				t.Fatalf("expected %s, got %v", tt.want, err)
			}
			if strings.Contains(err.Error(), "secret-token") {
				t.Errorf("the error %q gives away the subscription's token", err)
			}
			if list, _ := e.Groups(); len(list) != 0 || len(*events) != 0 {
				t.Fatalf("a subscription that failed is not added: %+v, %+v", list, *events)
			}
		})
	}
}

func TestUpdateSubscriptionKeepsServerIDs(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	p := newProvider(t)
	p.serve(http.StatusOK, vless("de.example.com", "DE"), vless("nl.example.com", "NL"), vless("fi.example.com", "FI"))
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatalf("AddSubscription: %v", err)
	}
	before, _ := e.Servers(ServersQuery{})

	// DE stays as it was, NL gets a new path, FI goes and SE comes.
	for _, s := range before {
		e.latency.results[s.ID] = 45
	}
	p.serve(http.StatusOK, vless("de.example.com", "DE"), vlessPath("nl.example.com", "NL", "/new"), vless("se.example.com", "SE"))
	*events = nil
	update, err := e.UpdateSubscription(t.Context(), added.Group.ID)
	if err != nil {
		t.Fatalf("UpdateSubscription: %v", err)
	}
	if update.Added != 1 || update.Removed != 1 || update.Changed != 1 ||
		!reflect.DeepEqual(update.AddedNames, []string{"SE"}) || !reflect.DeepEqual(update.RemovedNames, []string{"FI"}) {
		t.Fatalf("changes %+v", update)
	}
	after, _ := e.Servers(ServersQuery{})
	if len(after) != 3 || after[0].ID != before[0].ID || after[1].ID != before[1].ID || after[2].Name != "SE" ||
		after[2].ID == before[2].ID {
		t.Fatalf("servers that continue keep their IDs\nbefore %+v\n after %+v", before, after)
	}
	if after[0].Latency != 45 || after[1].Latency != 0 || e.latencyOf(before[2].ID) != 0 {
		t.Fatal("only an unchanged route may keep its last measurement")
	}
	if len(*events) != 2 || (*events)[1].params != (ServersChanged{added.Group.ID}) {
		t.Fatalf("an update announces the subscriptions and the servers: %+v", *events)
	}
	if _, err = e.UpdateSubscription(t.Context(), "missing"); reason(err) != ReasonNotFound {
		t.Fatalf("updating an unknown id: %v", err)
	}
}

func TestUpdateKeepsWireGuardPeersDistinct(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	p := newProvider(t)
	key := func(c string) string { return base64.StdEncoding.EncodeToString([]byte(strings.Repeat(c, 32))) }
	const endpoint = `{"type":"wireguard","tag":"VPN","address":["10.0.0.2/32"],`
	header := endpoint + `"private_key":"` + key("P") + `","peers":[`
	a := `{"tag":"A","address":"wg.example","port":51820,"public_key":"` + key("A") + `"}`
	b := `{"tag":"B","address":"wg.example","port":51820,"public_key":"` + key("B") + `"}`
	p.serve(http.StatusOK, header+a+","+b+"]}")
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatal(err)
	}
	before, err := e.Servers(ServersQuery{})
	if err != nil || len(before) != 2 {
		t.Fatalf("expected two peer profiles: %v", err)
	}
	p.serve(http.StatusOK, header+b+","+strings.Replace(a, `"tag":"A"`, `"tag":"Renamed"`, 1)+"]}")
	update, err := e.UpdateSubscription(t.Context(), added.Group.ID)
	if err != nil || update.Added != 0 || update.Removed != 0 || update.Changed != 1 {
		t.Fatalf("peer update: %+v, %v", update, err)
	}
	after, err := e.Servers(ServersQuery{})
	if err != nil || len(after) != 2 || after[0].ID != before[1].ID || after[1].ID != before[0].ID {
		t.Fatal("peer IDs changed after reordering")
	}
}

func TestUpdateKeepsSSHAccountsDistinct(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	p := newProvider(t)
	const first = "ssh://one:pw@ssh.example.com:22#"
	const second = "ssh://two:pw@ssh.example.com:22#"
	p.serve(http.StatusOK, first+"A", second+"B")
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatal(err)
	}
	before, err := e.Servers(ServersQuery{})
	if err != nil || len(before) != 2 {
		t.Fatalf("expected two profiles: %v", err)
	}
	setSettings(t, e, func(s *Settings) { s.Server = before[0].ID })
	p.serve(http.StatusOK, second+"B2", first+"A2")
	if _, err := e.UpdateSubscription(t.Context(), added.Group.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := e.Servers(ServersQuery{})
	settings, _ := e.Settings()
	if len(after) != 2 || after[0].ID != before[1].ID || after[1].ID != before[0].ID || settings.Server != after[1].ID {
		t.Fatal("the selected ID must follow its SSH account across a rename and reorder")
	}

	p.serve(http.StatusOK, first+"C", first+"D")
	update, err := e.UpdateSubscription(t.Context(), added.Group.ID)
	if err != nil || update.Added != 2 || update.Removed != 2 {
		t.Fatalf("ambiguous replacements must not inherit an arbitrary ID: %+v, %v", update, err)
	}
}

func TestSubscriptionRedirectDiagnostics(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	clock := time.UnixMilli(1_000_000)
	e.now = func() time.Time { return clock }
	p := newProvider(t)
	p.serve(http.StatusOK, vless("example.test", "Test"))
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.headers["Location"] = "/redirect-token/%zz?key=query-token"
	p.status = http.StatusFound
	p.mu.Unlock()
	*events = nil
	var output strings.Builder
	defer log.SetOutput(log.Writer())
	log.SetOutput(&output)
	_, err = e.UpdateSubscription(t.Context(), added.Group.ID)
	if reason(err) != ReasonFetchFailed {
		t.Fatal("broken redirect did not report a download failure")
	}
	clock = clock.Add(7 * time.Hour)
	e.updateDue(t.Context())
	groups, readErr := e.Groups()
	if readErr != nil || len(groups) != 1 || groups[0].Error != ReasonFetchFailed || groups[0].Servers != 1 || p.requests() != 3 {
		t.Fatal("manual and scheduled updates should keep the old servers and expose a failure")
	}
	check := func(where, text string) {
		t.Helper()
		if strings.Contains(text, "secret-token") || strings.Contains(text, "redirect-token") || strings.Contains(text, "query-token") {
			t.Errorf("%s exposes a private URL", where)
		}
	}
	check("request", err.Error())
	check("saved group", jsonText(t, groups))
	check("schedule log", output.String())
	changes := 0
	for _, ev := range *events {
		if ev.method == EventGroupsChanged {
			changes++
			check("group event", jsonText(t, ev.params))
		}
	}
	if changes != 2 || !strings.Contains(output.String(), ReasonFetchFailed) {
		t.Fatal("missing failure notification or diagnostic reason")
	}
}

func TestSubscriptionViewHidesLegacyRedirectDetails(t *testing.T) {
	record := groupRecord{Kind: GroupSubscription, Error: ReasonFetchFailed}
	for _, value := range []string{
		"failed to parse Location header /private-token/%zz",
		"the server answered 500 Internal Server Error private-token",
	} {
		record.ErrorText = value
		view := record.view()
		if view.Error != record.Error || view.ErrorText == "" || strings.Contains(view.ErrorText, "private-token") {
			t.Error("unsafe failure detail reached the group view")
		}
	}
	record.ErrorText = "the server answered 404 Not Found"
	if record.view().ErrorText != record.ErrorText {
		t.Fatal("lost the standard HTTP response code")
	}
}

func TestFailedUpdateKeepsServers(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	clock := time.UnixMilli(1_000_000)
	e.now = func() time.Time { return clock }
	p := newProvider(t)
	p.serve(http.StatusOK, vless("de.example.com", "DE"))
	added, _ := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})

	clock = clock.Add(time.Hour)
	p.serve(http.StatusInternalServerError, "down")
	if _, err := e.UpdateSubscription(t.Context(), added.Group.ID); reason(err) != ReasonFetchFailed {
		t.Fatalf("expected %s, got %v", ReasonFetchFailed, err)
	}
	list, _ := e.Groups()
	if sub := list[0]; sub.Error != ReasonFetchFailed || !strings.Contains(sub.ErrorText, "500") || sub.Servers != 1 ||
		sub.UpdatedAt != added.Group.UpdatedAt {
		t.Fatalf("a failed update keeps the servers and says why: %+v", sub)
	}
	if servers, _ := e.Servers(ServersQuery{}); len(servers) != 1 {
		t.Fatalf("servers after a failed update: %+v", servers)
	}

	p.serve(http.StatusOK, vless("de.example.com", "DE"))
	update, err := e.UpdateSubscription(t.Context(), added.Group.ID)
	if err != nil || update.Group.Error != "" || update.Group.ErrorText != "" {
		t.Fatalf("an update that works clears the error: %+v, %v", update.Group, err)
	}
}

func TestDeviceRefusalOnAddAndRefresh(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	now := time.UnixMilli(1_000_000)
	e.now = func() time.Time { return now }
	settings := DefaultSettings()
	settings.SendDeviceInfo = false
	e.SetSettings(settings)
	p := newProvider(t)
	p.serve(http.StatusOK, vless("a.example.com", "A"))
	p.headers["X-Hwid-Not-Supported"] = "true"
	if _, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url}); reason(err) != ReasonDeviceRequired || p.requests() != 1 {
		t.Fatalf("add: %v", err)
	}
	p.mu.Lock()
	p.headers["X-Hwid-Not-Supported"] = "false"
	p.mu.Unlock()
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(8 * time.Hour)
	p.mu.Lock()
	p.headers["X-Hwid-Not-Supported"] = "true"
	p.mu.Unlock()
	e.updateDue(t.Context())
	group, err := e.subscription(added.Group.ID)
	if err != nil || group.Error != ReasonDeviceRequired || !reflect.DeepEqual(p.hwids, []string{"", "", ""}) {
		t.Fatalf("background refresh: %v", err)
	}
}

func TestDeviceRefusalKeepsSubscription(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	p := newProvider(t)
	p.serve(http.StatusOK, vless("a.example.com", "A"), vless("b.example.com", "B"))
	p.headers["X-Hwid-Active"] = "true"
	p.headers["X-Hwid-Blocked"] = "false"
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := e.Servers(ServersQuery{})
	for _, tc := range []struct {
		header, want string
		status       int
	}{
		{"X-Hwid-Not-Supported", ReasonDeviceRequired, 200},
		{"X-Hwid-Max-Devices-Reached", ReasonDeviceLimit, 200},
		{"X-Hwid-Limit", ReasonDeviceLimit, 403},
		{"X-Hwid-Blocked", ReasonDeviceBlocked, 403},
	} {
		p.serve(tc.status, vless("placeholder.example.com", "Placeholder"))
		p.mu.Lock()
		p.headers = map[string]string{tc.header: "True", "Profile-Title": "Placeholder"}
		p.mu.Unlock()
		requests := p.requests()
		if _, err := e.UpdateSubscription(t.Context(), added.Group.ID); reason(err) != tc.want {
			t.Fatalf("%s: %v", tc.header, err)
		}
		after, _ := e.Servers(ServersQuery{})
		group, err := e.subscription(added.Group.ID)
		if err != nil || group.Error != tc.want || group.UpdatedAt != added.Group.UpdatedAt || group.Info.Title == "Placeholder" || !reflect.DeepEqual(before, after) || p.requests() != requests+1 {
			t.Fatalf("%s: retried or replaced the subscription", tc.header)
		}
	}
	p.mu.Lock()
	p.headers = nil
	p.mu.Unlock()
	p.serve(http.StatusOK, vless("c.example.com", "C"))
	update, err := e.UpdateSubscription(t.Context(), added.Group.ID)
	if err != nil || update.Group.Error != "" || update.Group.Servers != 1 {
		t.Fatalf("recovery: %v", err)
	}
}

func TestRemoveGroupAndRestart(t *testing.T) {
	dir := tempDir(t)
	e, _ := openTest(t, dir)
	first, second := newProvider(t), newProvider(t)
	first.serve(http.StatusOK, vless("de.example.com", "DE"))
	second.serve(http.StatusOK, vless("nl.example.com", "NL"))
	a, _ := e.AddSubscription(t.Context(), AddSubscription{URL: first.url})
	b, _ := e.AddSubscription(t.Context(), AddSubscription{URL: second.url})

	if err := e.RemoveGroup("missing"); reason(err) != ReasonNotFound {
		t.Fatalf("removing an unknown id: %v", err)
	}
	if err := e.RemoveGroup(a.Group.ID); err != nil {
		t.Fatalf("RemoveGroup: %v", err)
	}
	kept, _ := e.Servers(ServersQuery{})

	e.Close()
	reopened, _ := openTest(t, dir)
	list, _ := reopened.Groups()
	servers, _ := reopened.Servers(ServersQuery{})
	if len(list) != 1 || list[0].ID != b.Group.ID || !reflect.DeepEqual(servers, kept) || len(servers) != 1 {
		t.Fatalf("after a restart\nsubscriptions %+v\nservers %+v", list, servers)
	}
}

func TestDueAt(t *testing.T) {
	updated := time.UnixMilli(10_000_000)
	defaults := DefaultSettings()
	every24 := defaults
	every24.SubscriptionUpdateHours = 24
	for name, tt := range map[string]struct {
		rec      groupRecord
		settings Settings
		want     time.Duration
	}{
		"no advice":           {groupRecord{UpdatedAt: updated.UnixMilli()}, defaults, 6 * time.Hour},
		"provider's advice":   {withInterval(updated, 12*time.Hour), defaults, 12 * time.Hour},
		"the user's interval": {withInterval(updated, 12*time.Hour), every24, 24 * time.Hour},
		"retry after failure": {groupRecord{UpdatedAt: updated.UnixMilli(), CheckedAt: updated.Add(time.Minute).UnixMilli()}, defaults, time.Hour + time.Minute},
	} {
		if got := dueAt(tt.rec, tt.settings).Sub(updated); got != tt.want {
			t.Errorf("%s: due after %v, want %v", name, got, tt.want)
		}
	}
}

func withInterval(updated time.Time, interval time.Duration) groupRecord {
	rec := groupRecord{UpdatedAt: updated.UnixMilli()}
	rec.Info.UpdateInterval = interval
	return rec
}

func TestUpdateDue(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	clock := time.UnixMilli(1_000_000)
	e.now = func() time.Time { return clock }
	p := newProvider(t)
	p.serve(http.StatusOK, vless("de.example.com", "DE"))
	if _, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url}); err != nil {
		t.Fatalf("AddSubscription: %v", err)
	}

	clock = clock.Add(5 * time.Hour)
	e.updateDue(t.Context())
	if p.requests() != 1 {
		t.Fatalf("not due yet, but fetched %d times", p.requests())
	}
	clock = clock.Add(2 * time.Hour)
	settings := DefaultSettings()
	settings.SubscriptionAutoUpdate = false
	e.SetSettings(settings)
	e.updateDue(t.Context())
	if p.requests() != 1 {
		t.Fatal("automatic updates are off, but the subscription was fetched")
	}
	settings.SubscriptionAutoUpdate = true
	e.SetSettings(settings)
	e.updateDue(t.Context())
	if p.requests() != 2 {
		t.Fatalf("due and on, fetched %d times", p.requests())
	}
}

func TestUpdateDueRechecksQueuedSubscriptions(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	now := time.UnixMilli(1_000_000)
	e.now = func() time.Time { return now }
	body := []byte(vless("de.example.com", "DE"))
	feeds := feedTransport{"/first": body, "/second": body}
	e.client = &http.Client{Transport: feeds}
	var second string
	for _, path := range []string{"/first", "/second"} {
		now = now.Add(time.Second)
		added, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.example" + path})
		if err != nil {
			t.Fatal(err)
		}
		second = added.Group.ID
	}
	now = now.Add(7 * time.Hour)
	requests := 0
	e.client.Transport = auditTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.Path == "/first" {
			if _, err := e.ConfigureGroup(ConfigureGroup{ID: second, Settings: GroupSettings{Update: GroupUpdateNever}}); err != nil {
				t.Fatal(err)
			}
		}
		return feeds.RoundTrip(r)
	})
	e.updateDue(t.Context())
	if requests != 1 {
		t.Fatalf("got %d updates after disabling the second", requests)
	}
	if _, err := e.UpdateSubscription(t.Context(), second); err != nil || requests != 2 {
		t.Fatalf("manual update: %v, %d requests", err, requests)
	}
}

func TestCancelledSubscriptionIsNotAdded(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e.client = &http.Client{Transport: auditTransport(func(r *http.Request) (*http.Response, error) {
		cancel()
		return feedTransport{"/sub": []byte(vless("de.example.com", "DE"))}.RoundTrip(r)
	})}
	if _, err := e.AddSubscription(ctx, AddSubscription{URL: "https://provider.example/sub"}); err == nil || len(*events) != 0 {
		t.Fatalf("canceled subscription: %v, %d events", err, len(*events))
	}
}

func TestFlagCountry(t *testing.T) {
	for name, want := range map[string]string{"🇩🇪 Germany": "DE", "Fast 🇺🇸 NY": "US", "Germany": "", "🏴 Wales": "", "": ""} {
		if got := flagCountry(name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}
