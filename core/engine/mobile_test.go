package engine

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"PorosCore/profile"
	"golang.org/x/crypto/ssh"
)

func TestMobileSubscriptionRedirect(t *testing.T) {
	origin, _ := http.NewRequest(http.MethodGet, "https://sub.example/private", nil)
	for _, target := range []string{"http://sub.example/other", "https://user@other.example"} {
		next, _ := http.NewRequest(http.MethodGet, target, nil)
		if mobileRedirect(next, []*http.Request{origin}) == nil {
			t.Fatal("accepted unsafe redirect")
		}
	}
	next, _ := http.NewRequest(http.MethodGet, "https://other.example", nil)
	next.Header.Set("Referer", origin.URL.String())
	if mobileRedirect(next, []*http.Request{origin}) != nil || next.Referer() != "" {
		t.Fatal("expected HTTPS redirect without the subscription link")
	}
}

func TestMobileLinkChoice(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, vless("edge.example", "Chosen"))
	}))
	defer server.Close()
	e.client = server.Client()
	link := server.URL + "/private-token"
	for _, test := range []struct {
		kind, input string
		count       int
	}{
		{"server", server.URL, 1},
		{"text", strings.Replace(server.URL, "://", "://user:pass@", 1), 1},
		{"text", server.URL + "\nhttp://127.0.0.1:8080", 2},
	} {
		p, err := e.PreviewMobile(t.Context(), test.kind, test.input, "", "", "")
		if err != nil || p.Kind != "text" || p.Count != test.count || requests.Load() != 0 {
			t.Fatal("proxy import must stay local", err)
		}
	}
	choice := func(input, kind string) *MobilePreview {
		t.Helper()
		p, err := e.PreviewMobile(t.Context(), "text", input, "", "", "")
		if err != nil || p.Kind != kind || p.Confirm(p.Token, false) == nil {
			t.Fatal("expected an unconfirmed link", err)
		}
		raw, _ := json.Marshal(p)
		if strings.Contains(string(raw), "private-token") || strings.Contains(string(raw), server.URL) {
			t.Fatal("exposed link to WebView")
		}
		return p
	}
	p := choice(server.URL, "link")
	if _, err := p.ResolveLink(t.Context(), "wrong", "subscription"); err == nil {
		t.Fatal("accepted wrong token")
	}
	proxy, err := p.ResolveLink(t.Context(), p.Token, "server")
	if err != nil || proxy.Count != 1 || proxy.Kind != "text" {
		t.Fatal("did not preview proxy")
	}
	if _, err := p.ResolveLink(t.Context(), p.Token, "subscription"); err == nil {
		t.Fatal("reused link token")
	}
	p = choice("poros://addsub/"+link, "subscriptionLink")
	if _, err := p.ResolveLink(t.Context(), p.Token, "server"); err == nil {
		t.Fatal("an explicit subscription is not a proxy")
	}
	p = choice("http://127.0.0.1:8080", "link")
	if _, err := p.ResolveLink(t.Context(), p.Token, "subscription"); err == nil {
		t.Fatal("accepted HTTP subscription")
	}
	if retry, err := p.ResolveLink(t.Context(), p.Token, "server"); err != nil || retry.Count != 1 {
		t.Fatal("could not correct the choice after a rejected download")
	}
	p = choice(link, "link")
	if requests.Load() != 0 {
		t.Fatal("fetched a subscription before consent")
	}
	sub, err := p.ResolveLink(t.Context(), p.Token, "subscription")
	if err != nil || sub.Kind != "subscription" || sub.Count != 1 || requests.Load() != 1 {
		t.Fatal("expected one download", err)
	}
	lib, err := e.MobileLibrary()
	if err != nil || len(lib.Groups) != 0 {
		t.Fatal("a preview must not save a group")
	}
}

func TestMobileReviewedSubscription(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, vless("edge.example", fmt.Sprintf("Edge %d", requests.Add(1))))
	}))
	defer server.Close()
	e.client = server.Client()
	link := server.URL + "/secret-token"
	preview, err := e.PreviewMobile(t.Context(), "subscription", link, "Test", "", "")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := e.MobileLibrary()
	if err != nil || len(lib.Groups) != 0 || len(preview.Names) != 1 || preview.Names[0] != "Edge 1" {
		t.Fatal("preview was not read only")
	}
	if preview.Confirm("other", false) == nil {
		t.Fatal("wrong confirmation")
	}
	if err = preview.Confirm(preview.Token, false); err != nil {
		t.Fatal(err)
	}
	if preview.Confirm(preview.Token, false) == nil {
		t.Fatal("replayed confirmation")
	}
	lib, err = e.MobileLibrary()
	if err != nil || len(lib.Servers) != 1 || requests.Load() != 1 || lib.Server != lib.Servers[0].ID {
		t.Fatal("did not apply the reviewed server")
	}
	for _, value := range []any{preview, lib} {
		raw, _ := json.Marshal(value)
		if strings.Contains(string(raw), "secret-token") || strings.Contains(string(raw), testUUID) {
			t.Fatal("credential in mobile view")
		}
	}
	if _, err = e.PreviewMobile(t.Context(), "subscription", link, "", "", ""); err == nil {
		t.Fatal("duplicate subscription")
	}
	update, err := e.PreviewMobile(t.Context(), "update", "", "", "", lib.Groups[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	lib, _ = e.MobileLibrary()
	if lib.Servers[0].Name != "Edge 1" {
		t.Fatal("unconfirmed update")
	}
	if err = update.Confirm(update.Token, false); err != nil {
		t.Fatal(err)
	}
	lib, _ = e.MobileLibrary()
	if len(lib.Servers) != 1 || lib.Servers[0].Name != "Edge 2" || requests.Load() != 2 {
		t.Fatal("update did not use preview")
	}
}

func TestMobileDesktopBackup(t *testing.T) {
	desktop, _, _, _ := backupSource(t)
	mobile, _ := openTest(t, tempDir(t))
	original, err := mobile.AddServers(AddServers{NewGroup: "Original", Text: vless("local.example", "Local")})
	if err != nil {
		t.Fatal(err)
	}
	export := func(password string) string {
		b, err := desktop.CreateBackup(BackupParts{Parts: backupParts, Password: password})
		if err != nil {
			t.Fatal(err)
		}
		return b.Text
	}
	inspect := func(body, password string) (*MobilePreview, error) {
		return mobile.PreviewMobile(t.Context(), "backup", body, "", password, "")
	}
	sealed := export("test backup")
	var oversized sealedBackup
	if err := json.Unmarshal([]byte(sealed), &oversized); err != nil {
		t.Fatal(err)
	}
	oversized.Sealed.Memory = 129 * 1024
	data, _ := json.Marshal(oversized)
	if _, err := inspect(string(data), "test backup"); err == nil || !strings.Contains(err.Error(), "mobile resource") {
		t.Fatal("expected resource check before opening the backup", err)
	}
	if _, err = inspect(sealed, "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	if _, err = inspect(export(""), "test backup"); err == nil {
		t.Fatal("unsealed copy accepted")
	}
	rule := PresetRule{Action: ActionDirect, Conditions: []RuleCondition{{Kind: CondProcessName, Values: []string{"sample.exe"}}, {Kind: CondSuffix, Values: []string{"example.org"}}}}
	if _, err = desktop.SavePreset(PresetCopy{Name: "Programs", BasedOn: "all", Advanced: true, Rules: []PresetRule{rule}}); err != nil {
		t.Fatal(err)
	}
	mixed, err := inspect(export("test backup"), "test backup")
	if err != nil {
		t.Fatal(err)
	}
	if mixed.Routing || mixed.Confirm(mixed.Token, true) == nil {
		t.Fatal("incompatible preset accepted")
	}
	before, _ := mobile.MobileLibrary()
	if len(before.Servers) != 1 || before.Servers[0].ID != original.IDs[0] || len(before.Presets) != 2 {
		t.Fatal("partial restore")
	}
	stale, err := inspect(sealed, "test backup")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mobile.AddGroup(AddGroup{Name: "Created after preview"}); err != nil {
		t.Fatal(err)
	}
	if err := stale.Confirm(stale.Token, true); reason(err) != "preview_expired" {
		t.Fatalf("restore over a changed mobile catalog: %v", err)
	}
	unchanged, err := mobile.MobileLibrary()
	if err != nil || len(unchanged.Groups) != 2 || len(unchanged.Presets) != 2 {
		t.Fatal("stale confirmation replaced mobile data", err)
	}
	ready, err := inspect(sealed, "test backup")
	if err != nil {
		t.Fatal(err)
	}
	if err = ready.Confirm(ready.Token, true); err != nil {
		t.Fatal(err)
	}
	after, err := mobile.MobileLibrary()
	if err != nil || len(after.Servers) != 1 || after.Servers[0].Name != "Home" || len(after.Presets) != 3 {
		t.Fatal("did not restore profiles and routing")
	}
	settings, _ := mobile.Settings()
	if settings.LogLines == 700 || settings.Preset != "all" {
		t.Fatal("restored desktop settings")
	}
}

func TestMobileSSHSelection(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	server := profile.Profile{Type: profile.TypeSSH, Name: "Tunnel", Server: "host.example", ServerPort: 22,
		SSH: &profile.SSH{User: "client", Password: "pw", HostKey: []string{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}}}
	preview, err := e.PreviewMobile(t.Context(), "text", profile.PorosLink(server), "Test", "", "")
	if err != nil || preview.Unsupported != 0 || preview.Confirm(preview.Token, false) != nil {
		t.Fatal("could not import a pinned SSH profile", err)
	}
	source, err := e.MobilePreset("all")
	if err != nil {
		t.Fatal(err)
	}
	edit := source.MobilePresetEdit
	edit.Name, edit.DNS = "Packet DNS", "192.0.2.53"
	result, err := e.SaveMobilePreset(edit)
	if err != nil || result.Saved == nil {
		t.Fatal("could not prepare a preset with UDP DNS", err)
	}
	lib, err := e.MobileLibrary()
	if err != nil || len(lib.Servers) != 1 || !lib.Servers[0].TCPOnly || len(lib.UDPDNS) != 1 || lib.UDPDNS[0] != result.Saved.ID {
		t.Fatal("incorrect mobile DNS capabilities")
	}
	if err := e.ChooseMobile(lib.Servers[0].ID, result.Saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.MobileConnection(""); err == nil {
		t.Fatal("started SSH with packet DNS")
	}
	if e.ChooseMobile("", "all") != nil {
		t.Fatal("could not change preset")
	}
	if _, _, err := e.MobileConnection(""); err != nil {
		t.Fatal(err)
	}
}

func TestMobileImportAndChoice(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	line := vless("first.example", "First")
	input := strings.Join([]string{line, line, "trojan://pw@other.example:443#Other", "trojan://pw@other.example:1080?allowInsecure=1#Unsupported"}, "\n")
	p, err := e.PreviewMobile(t.Context(), "text", input, "Test", "", "")
	if err != nil || p.Duplicates != 1 || p.Unsupported != 1 {
		t.Fatal("missing summary", err)
	}
	if err = p.Confirm(p.Token, false); err != nil {
		t.Fatal(err)
	}
	lib, err := e.MobileLibrary()
	if err != nil || len(lib.Servers) != 4 {
		t.Fatal("missing servers")
	}
	if !lib.Servers[2].Supported || !lib.Servers[2].TCPLatency || lib.Servers[3].TCPLatency {
		t.Fatal("incorrect connection or latency capabilities")
	}
	if e.ChooseMobile(lib.Servers[3].ID, "hardened") == nil {
		t.Fatal("unsupported server selected")
	}
	if err = e.ChooseMobile(lib.Servers[2].ID, "hardened"); err != nil {
		t.Fatal(err)
	}
	selected, preset, err := e.MobileConnection("")
	if err != nil || selected.Name != "Other" || !preset.Hardened {
		t.Fatal("selection not applied")
	}
}
