package engine

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/bbolt"
)

type auditTransport func(*http.Request) (*http.Response, error)

func (f auditTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDoHSkipsUnusableRecordsInTheSameAnswer(t *testing.T) {
	for _, tc := range []struct {
		kind int
		body string
		want string
	}{
		{1, `[{"type":1,"data":"198.18.0.1"},{"type":1,"data":"192.0.2.7"}]`, "192.0.2.7"},
		{1, `[{"type":1,"data":"192.0.2.7"},{"type":1,"data":"198.18.0.1"}]`, "192.0.2.7"},
		{1, `[{"type":1,"data":"invalid"},{"type":1,"data":"::ffff:198.18.0.1"}]`, ""},
		{28, `[{"type":28,"data":"fc00::1"},{"type":28,"data":"2001:db8::1"}]`, "2001:db8::1"},
		{28, `[{"type":1,"data":"192.0.2.7"},{"type":28,"data":"fc00::1"}]`, ""},
	} {
		client := &http.Client{Transport: auditTransport(func(*http.Request) (*http.Response, error) {
			body := `{"Answer":` + tc.body + `}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		answer := askDoH(t.Context(), client, "https://resolver.invalid/dns", "host.invalid", tc.kind)
		if tc.want == "" {
			if answer.err == nil || answer.addr.IsValid() {
				t.Errorf("accepted unusable answer %s", tc.body)
			}
		} else if answer.err != nil || answer.addr.String() != tc.want {
			t.Errorf("want %s, got %v, %v", tc.want, answer.addr, answer.err)
		}
	}
}

func TestAuditIPv6OnlyWithOneUnavailableResolver(t *testing.T) {
	oldClient, oldServers := dohClient, dohServers
	defer func() { dohClient, dohServers = oldClient, oldServers }()
	dohServers = []string{"https://responsive.invalid/dns", "https://unavailable.invalid/dns"}
	dohClient = func() *http.Client {
		return &http.Client{Transport: auditTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "unavailable.invalid" {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			if err := r.Context().Err(); err != nil {
				return nil, err
			}
			body := `{"Answer":[]}`
			if r.URL.Query().Get("type") == "28" {
				body = `{"Answer":[{"type":28,"data":"2001:db8::1"}]}`
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
	}
	addr, err := lookupDoH(context.Background(), "only-v6.invalid", false)
	if err != nil || addr != netip.MustParseAddr("2001:db8::1") {
		t.Fatal("reachable resolver had an IPv6 address but the fallback missed it")
	}
}

func TestAuditUpdateAcrossSubscriptionEdit(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	bodies := feedTransport{"/old": []byte(vless("initial.example", "initial"))}
	e.client.Transport = bodies
	initial, err := e.AddSubscription(t.Context(), AddSubscription{URL: "https://provider.invalid/old"})
	if err != nil {
		t.Fatal(err)
	}
	group := initial.Group
	started := make(chan struct{})
	release := make(chan struct{})
	bodies["/old"] = []byte(vless("obsolete.example", "obsolete"))
	e.client.Transport = auditTransport(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-release
		return bodies.RoundTrip(r)
	})
	done := make(chan error, 1)
	go func() {
		_, err := e.UpdateSubscription(t.Context(), group.ID)
		done <- err
	}()
	<-started
	_, err = e.ConfigureGroup(ConfigureGroup{ID: group.ID, URL: "https://provider.invalid/new", Settings: group.Settings})
	close(release)
	updateErr := <-done
	if err != nil {
		t.Fatal(err)
	}
	servers, err := e.Servers(ServersQuery{GroupID: group.ID})
	if err != nil {
		t.Fatal(err)
	}
	if reason(updateErr) != ReasonSubscriptionChanged || len(servers) != 1 || servers[0].Name != "initial" {
		t.Fatal("the old provider's response was not discarded after the URL changed")
	}
}

func TestRestoreRollbackOnSettingsValidationFailure(t *testing.T) {
	source, _, _, _ := backupSource(t)
	file, err := source.CreateBackup(BackupParts{Parts: []string{BackupProfiles}})
	if err != nil {
		t.Fatal(err)
	}
	target, own, _, _ := backupSource(t)
	if err := target.db.Update(func(tx *bbolt.Tx) error {
		settings, err := readSettings(tx)
		if err != nil {
			return err
		}
		settings.LogLines = -1
		return putJSON(tx, bucketSettings, keySettings, settings)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := target.RestoreBackup(BackupRestore{Text: file.Text}); reason(err) != ReasonInvalidValue {
		t.Fatalf("restore accepted invalid existing settings: %v", err)
	}
	if _, found, err := target.serverProfile(own); err != nil || !found {
		t.Fatalf("the restore removed a server before failing: %v", err)
	}
}

func TestSettingsRPCMergesExplicitFields(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	set := e.Handlers()[MethodSettingsSet]
	for _, patch := range []string{`{"debugLog":true}`, `{"showChanges":false,"language":"ru"}`, `{"language":""}`} {
		if _, err := set(t.Context(), []byte(patch)); err != nil {
			t.Fatal(err)
		}
	}
	if settings, err := e.Settings(); err != nil || !settings.DebugLog || settings.ShowChanges || settings.Language != "" {
		t.Fatalf("the supplied fields did not survive the updates: %v", err)
	}
}

func TestIPTestReportsPartialResultsOnlyForCurrentRun(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	old, endOld := e.tests.start(testIP, time.Minute)
	defer endOld()
	current, endCurrent := e.tests.start(testIP, 0)
	defer endCurrent()
	e.finishIPTest(old, nil, []ServerIP{{ServerID: "superseded"}})
	<-current.Done()
	got := ServerIP{ServerID: "done", IP: "192.0.2.1"}
	e.finishIPTest(current, nil, []ServerIP{got})
	if len(*events) != 1 || (*events)[0].method != EventServersIPTested {
		t.Fatal("only the current run should report completion")
	}
	report := (*events)[0].params.(ServersIPTested)
	if !report.Done || len(report.Results) != 1 || report.Results[0] != got {
		t.Fatalf("the deadline lost completed measurements: %+v", report)
	}
}
