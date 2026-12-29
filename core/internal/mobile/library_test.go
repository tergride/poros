package mobile

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"PorosCore/engine"
	"PorosCore/internal/qr"
)

func TestMobileSharedLinkToken(t *testing.T) {
	var host Host
	defer host.Close()
	if _, err := host.Info(t.TempDir(), new(testKeys)); err != nil {
		t.Fatal(err)
	}
	send := func(r request) (p struct {
		Token string `json:"token"`
		Kind  string `json:"kind"`
		Count int    `json:"count"`
		Error string `json:"error"`
	}) {
		t.Helper()
		data, _ := json.Marshal(r)
		raw := host.Call(data)
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		return
	}
	input := request{Action: "preview", Kind: "text", Text: "https://127.0.0.1:8443"}
	link := send(input)
	if link.Kind != "link" || link.Token == "" {
		t.Fatal("missing choice")
	}
	send(request{Action: "discard", Token: link.Token})
	if send(request{Action: "resolveLink", Kind: "server", Token: link.Token}).Error != "preview_expired" {
		t.Fatal("resolved discarded link")
	}
	link = send(input)
	preview := send(request{Action: "resolveLink", Kind: "server", Token: link.Token})
	if preview.Kind != "text" || preview.Count != 1 || preview.Token == "" || preview.Token == link.Token {
		t.Fatal("expected a fresh confirmation")
	}
	if send(request{Action: "confirm", Token: link.Token}).Error != "preview_expired" {
		t.Fatal("link choice saved without preview")
	}
	send(request{Action: "discard", Token: link.Token})
	send(request{Action: "discard"})
	if send(request{Action: "confirm", Token: preview.Token}).Error != "" {
		t.Fatal("an earlier request consumed the new preview")
	}
	if send(request{Action: "confirm", Token: preview.Token}).Error != "preview_expired" {
		t.Fatal("applied a preview twice")
	}
}

func TestMobilePresetBridge(t *testing.T) {
	var host Host
	defer host.Close()
	if _, err := host.Info(t.TempDir(), new(testKeys)); err != nil {
		t.Fatal(err)
	}
	send := func(r request, reply any) {
		t.Helper()
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(host.Call(data), reply); err != nil {
			t.Fatal(err)
		}
	}
	var view engine.MobilePresetView
	send(request{Action: "preset", ID: "all"}, &view)
	if !view.Builtin || len(view.Lists) != 3 || view.Default != "proxy" {
		t.Fatal("missing preset")
	}
	edit := view.MobilePresetEdit
	edit.Name = "Local"
	edit.Lists["block"] = "invalid private text"
	data, _ := json.Marshal(request{Action: "savePreset", Edit: &edit})
	if got := string(host.Call(data)); got != `{"problem":{"action":"block","line":1,"reason":"invalid_entry"}}` {
		t.Fatal("expected a safe line error")
	}
	edit.Lists["block"] = "example.org"
	var result engine.MobilePresetResult
	send(request{Action: "savePreset", Edit: &edit}, &result)
	if result.Saved == nil || result.Saved.BasedOn != "all" || result.Saved.Rules != 1 {
		t.Fatal("missing saved preset")
	}
	if got := string(host.Call([]byte(`{"action":"savePreset","edit":{"extra":true}}`))); got != `{"error":"invalid"}` {
		t.Fatal("accepted invalid preset payload")
	}
	send(request{Action: "removePreset", ID: result.Saved.ID}, &struct{}{})
	var library engine.MobileLibrary
	send(request{Action: "library"}, &library)
	if len(library.Presets) != 2 {
		t.Fatal("preset still present after removal")
	}
}

func TestMobileWireGuardPeers(t *testing.T) {
	var host Host
	defer host.Close()
	if _, err := host.Info(t.TempDir(), new(testKeys)); err != nil {
		t.Fatal(err)
	}
	e := host.core
	key := func() *ecdh.PrivateKey {
		k, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	encode := base64.StdEncoding.EncodeToString
	private := encode(key().Bytes())
	text := "[Interface]\nPrivateKey = " + private + "\nAddress = 10.77.0.2/32,fd77::2/128\n"
	for _, host := range []string{"192.0.2.14", "192.0.2.15"} {
		text += "[Peer]\nPublicKey = " + encode(key().PublicKey().Bytes()) + "\nEndpoint = " + host + ":51820\nAllowedIPs = 0.0.0.0/0,::/0\n"
	}
	preview, err := e.PreviewMobile(t.Context(), "text", text, "VPN", "", "")
	if err != nil || preview.Count != 2 || preview.Unsupported != 0 || preview.Confirm(preview.Token, false) != nil {
		t.Fatal("cannot import both WireGuard peers")
	}
	lib, err := e.MobileLibrary()
	if err != nil || len(lib.Servers) != 2 {
		t.Fatal("missing peer in the library")
	}
	raw, _ := json.Marshal(lib)
	if strings.Contains(string(raw), private) {
		t.Fatal("private key visible in the library")
	}
	hosts := make(map[string]bool)
	for _, row := range lib.Servers {
		if !row.Supported || row.TCPLatency || e.ChooseMobile(row.ID, "") != nil {
			t.Fatal("invalid WireGuard selection")
		}
		selected, _, err := e.MobileConnection("")
		if err != nil || selected.WireGuard == nil || selected.WireGuard.PrivateKey != private {
			t.Fatal("lost WireGuard credentials")
		}
		opts, err := host.VPN("")
		if err != nil || len(opts.Endpoints) != 1 || opts.Endpoints[0].Type != "wireguard" {
			t.Fatal("missing selected WireGuard endpoint")
		}
		hosts[selected.Server] = true
	}
	if !hosts["192.0.2.14"] || !hosts["192.0.2.15"] {
		t.Fatal("peer selection was not independent")
	}
}

func TestMobileUnencryptedRequiresCurrentSelection(t *testing.T) {
	var host Host
	defer host.Close()
	if _, err := host.Info(t.TempDir(), new(testKeys)); err != nil {
		t.Fatal(err)
	}
	e := host.core
	text := "socks5://user:pw@127.0.0.1:19080#One\nhttp://127.0.0.1:18080#Two"
	preview, err := e.PreviewMobile(t.Context(), "text", text, "VPN", "", "")
	if err != nil || preview.Unsupported != 0 || preview.Confirm(preview.Token, false) != nil {
		t.Fatal("cannot import proxies")
	}
	lib, err := e.MobileLibrary()
	if err != nil || len(lib.Servers) != 2 {
		t.Fatal("proxies missing from library")
	}
	for i, row := range lib.Servers {
		if !row.Supported || !row.Unencrypted || !row.TCPLatency || e.ChooseMobile(row.ID, "") != nil {
			t.Fatal("incorrect proxy selection or capability")
		}
		for _, id := range []string{"", lib.Servers[1-i].ID} {
			if _, err := host.VPN(id); err == nil {
				t.Fatal("started without consent to this first hop")
			}
		}
		if _, err := host.VPN(row.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := host.VPN(""); err == nil {
			t.Fatal("previous consent reused")
		}
	}
}

func TestMobileQUICSelectionWithoutTCPProbe(t *testing.T) {
	var host Host
	defer host.Close()
	if _, err := host.Info(t.TempDir(), new(testKeys)); err != nil {
		t.Fatal(err)
	}
	send := func(r request) []byte {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return host.Call(b)
	}
	link := "hysteria2://secret@127.0.0.1:18443/?sni=peer.example#Lab"
	var preview engine.MobilePreview
	if err := json.Unmarshal(send(request{Action: "preview", Kind: "text", Text: link}), &preview); err != nil ||
		preview.Count != 1 || preview.Unsupported != 0 {
		t.Fatal("invalid preview")
	}
	send(request{Action: "confirm", Token: preview.Token})
	var lib engine.MobileLibrary
	if err := json.Unmarshal(send(request{Action: "library"}), &lib); err != nil || len(lib.Servers) != 1 ||
		!lib.Servers[0].Supported || lib.Servers[0].TCPLatency || lib.Server != lib.Servers[0].ID {
		t.Fatal("QUIC profile not selected")
	}
	if string(send(request{Action: "latency", ID: lib.Server})) != `{"error":"incompatible"}` {
		t.Fatal("TCP probe was not rejected by the core")
	}
	opts, err := host.VPN("")
	if err != nil || len(opts.Outbounds) == 0 || opts.Outbounds[0].Type != "hysteria2" {
		t.Fatal("could not build VPN from the selected profile")
	}
}

func TestQRPreviewAndDiscard(t *testing.T) {
	var host Host
	defer host.Close()
	if _, err := host.Info(t.TempDir(), new(testKeys)); err != nil {
		t.Fatal(err)
	}
	const id = "550e8400-e29b-41d4-a716-446655440000"
	rows, err := qr.Encode("vless://" + id + "@edge.example:443?security=tls#Lab")
	if err != nil {
		t.Fatal(err)
	}
	const scale = 5
	side := (len(rows) + 8) * scale
	picture := image.NewGray(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			i, j := x/scale-4, y/scale-4
			if i < 0 || j < 0 || i >= len(rows) || j >= len(rows) || rows[j][i] == '0' {
				picture.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, picture); err != nil {
		t.Fatal(err)
	}
	send := func(r request) string {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(host.Call(b))
	}
	p := send(request{Action: "preview", Kind: "qr", Text: base64.StdEncoding.EncodeToString(data.Bytes())})
	if !strings.Contains(p, `"names":["Lab"]`) || strings.Contains(p, id) {
		t.Fatal("expected redacted preview")
	}
	token := host.preview.Token
	send(request{Action: "discard", Token: token})
	if send(request{Action: "confirm", Token: token}) != `{"error":"preview_expired"}` ||
		!strings.Contains(send(request{Action: "library"}), `"servers":[]`) {
		t.Fatal("discarded preview was applied")
	}
	if send(request{Action: "preview", Kind: "qr", Text: "!"}) != `{"error":"bad_picture"}` {
		t.Fatal("invalid image accepted")
	}
}
