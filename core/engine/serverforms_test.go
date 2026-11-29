package engine

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"PorosCore/profile"
)

func TestCheckServer(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	mine, err := e.AddServers(AddServers{NewGroup: "Mine", Text: vless("fi.example.com", "Finland") + "\n" + vless("se.example.com", "Sweden")})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := e.Server(ByID{ID: mine.IDs[0]})
	if err != nil {
		t.Fatal(err)
	}
	ws := stored.Profile
	xhttp := ws
	xhttpPart := *ws.VLESS
	xhttpPart.Transport = profile.Transport{Type: profile.TransportXHTTP, Path: "/x"}
	xhttpPart.TLS = profile.TLS{Enabled: true, ServerName: "fi.example.com"}
	xhttp.VLESS = &xhttpPart
	noUUID := ws
	noUUIDPart := *ws.VLESS
	noUUIDPart.UUID = ""
	noUUID.VLESS = &noUUIDPart
	// ShadowTLS from «New profile»: its TLS is on by itself.
	shadowTLS := profile.Profile{Type: profile.TypeShadowsocks, Server: "stls.example.com", ServerPort: 443, Shadowsocks: &profile.Shadowsocks{
		Method: "aes-128-gcm", Password: "pw", ShadowTLS: profile.ShadowTLS{Version: 3, Password: "pw", TLS: profile.TLS{ServerName: "www.example.com"}}}}
	noWrapKey := profile.Profile{Type: profile.TypeOpenVPN, Server: "v.example.com", ServerPort: 1194, OpenVPN: &profile.OpenVPN{
		PeerFingerprint: []string{strings.Repeat("ab", 32)}, ControlWrap: profile.OpenVPNControlWrap{Type: "tls_crypt"}}}
	hopping := profile.Profile{Type: profile.TypeHysteria2, Server: "hy.example.com", ServerPort: 443, Hysteria2: &profile.Hysteria2{
		Password: "pw", ServerPorts: []string{"20000:30000"}, HopInterval: "30", TLS: profile.TLS{Enabled: true}}}

	for name, tt := range map[string]struct {
		id     string
		p      profile.Profile
		core   string
		reason string
		field  string
		text   string
		link   bool
	}{
		"VLESS over WebSocket": {p: ws, core: CoreSingBox, link: true},
		"VLESS over XHTTP":     {p: xhttp, core: CoreXray, link: true},
		"ShadowTLS":            {p: shadowTLS, core: CoreSingBox, link: true},
		"no UUID":              {p: noUUID, core: CoreSingBox, reason: profile.ProblemMissing, field: "uuid", text: "the VLESS UUID is missing"},
		"no key of the OpenVPN protection": {p: noWrapKey, core: CoreSingBox, reason: profile.ProblemMissing, field: "openvpn.wrapKey",
			text: "the key of the control channel protection is missing"},
		"a hop interval without its unit": {p: hopping, core: CoreSingBox, reason: profile.ProblemNotDuration, field: "hysteria.hopInterval",
			text: `"30" is not a duration`},
		"a chain": {p: chainProfile(mine.IDs...), core: CoreSingBox},
		"a chain through itself": {id: mine.IDs[0], p: chainProfile(mine.IDs...), core: CoreSingBox,
			reason: profile.ProblemChainSelf, field: "chain.servers", text: "a chain cannot go through itself"},
		"a chain through a server that is gone": {p: chainProfile(mine.IDs[0], "gone"), core: CoreSingBox,
			reason: profile.ProblemChainGone, field: "chain.servers", text: `there is no server "gone"`},
		"a custom sing-box refuses": {p: profile.Profile{Type: profile.TypeCustom, Custom: &profile.Custom{
			JSON: json.RawMessage(`{"type": "trojan", "server": "c.example.com", "server_port": 443, "password": "pw", "unknown": 1}`)}},
			core: CoreSingBox, reason: profile.ProblemSingBoxRefused, field: "custom.json", text: "unknown"},
	} {
		check, err := e.CheckServer(SaveServer{ID: tt.id, Profile: tt.p})
		var problem profile.Problem
		if check.Problem != nil {
			problem = *check.Problem
		}
		switch {
		case err != nil:
			t.Errorf("%s: %v", name, err)
		case check.Core != tt.core:
			t.Errorf("%s runs on %s, want %s", name, check.Core, tt.core)
		case tt.reason == "" && check.Problem != nil:
			t.Errorf("%s: %+v", name, problem)
		case problem.Reason != tt.reason || problem.Field != tt.field || !strings.Contains(problem.Text, tt.text):
			t.Errorf("%s: problem %+v, want %s in %q with %q", name, problem, tt.reason, tt.field, tt.text)
		case tt.reason == profile.ProblemSingBoxRefused && !strings.Contains(problem.Value, tt.text):
			t.Errorf("%s: sing-box says %q, want %q", name, problem.Value, tt.text)
		case tt.link != (check.Link != ""):
			t.Errorf("%s: link %q", name, check.Link)
		}
	}
}

// The stub core of the interface draws the editor from the same forms. POROS_UPDATE_FORMS=1 writes them anew.
func TestStubForms(t *testing.T) {
	data, err := json.MarshalIndent(ServerForms{Forms: profile.Forms(), New: profile.NewProfiles()}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	path := filepath.Join("..", "..", "src", "platform", "stubForms.json")
	if os.Getenv("POROS_UPDATE_FORMS") != "" {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
		t.Errorf("src/platform/stubForms.json is out of date (%v): run TestStubForms with POROS_UPDATE_FORMS=1", err)
	}
}
