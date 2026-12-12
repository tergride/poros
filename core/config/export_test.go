package config

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"PorosCore/profile"
)

func TestVLESSSystemCAOptIn(t *testing.T) {
	p := mustParse(t, "vless://b831381d-6324-4d53-ad4f-8cda48b30811@edge.example:443?security=tls")
	if p.VLESS.TLS.UseSystemCA || p.VLESS.NeedsXray() {
		t.Fatal("unexpected system trust on an old profile")
	}
	p.VLESS.TLS.UseSystemCA = true
	link := profile.ShareLink(p)
	restored, err := profile.ParseLink(link)
	if !strings.HasPrefix(link, "poros://add/") || err != nil || !restored.VLESS.TLS.UseSystemCA {
		t.Fatal("sharing lost the root store selection")
	}
	onXray, data, err := Export(restored, nil, false)
	if err != nil || !onXray || !strings.Contains(string(data), `"useSystemCA": true`) {
		t.Fatalf("missing system CA setting: %v", err)
	}
	doc, err := profile.ParseDocument(data)
	if err != nil || len(doc.Profiles) != 1 || !doc.Profiles[0].VLESS.TLS.UseSystemCA {
		t.Fatal("lost useSystemCA in Xray JSON")
	}
}

func TestExportXrayVerification(t *testing.T) {
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 1952))
	for _, tc := range []struct{ query, field, value string }{
		{"tls&vcn=a.example%2Cb.example", "verifyPeerCertByName", "a.example,b.example"},
		{"reality&pbk=Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw&pqv=" + key, "mldsa65Verify", key},
	} {
		p := mustParse(t, "vless://b831381d-6324-4d53-ad4f-8cda48b30811@de1.example.com:443?sni=front.example&security="+tc.query)
		onXray, data, err := Export(p, nil, false)
		if err != nil || !onXray || !strings.Contains(string(data), `"`+tc.field+`": "`+tc.value+`"`) {
			t.Fatalf("missing %s: %v", tc.field, err)
		}
		doc, err := profile.ParseDocument(data)
		if err != nil || len(doc.Profiles) != 1 {
			t.Fatalf("read exported %s: %v", tc.field, err)
		}
		again := doc.Profiles[0].VLESS
		if again == nil || again.TLS.ServerName != "front.example" || !again.NeedsXray() || again.TLS.Reality.MLDSA65Verify != p.VLESS.TLS.Reality.MLDSA65Verify || strings.Join(again.TLS.VerifyPeerCertByName, ",") != strings.Join(p.VLESS.TLS.VerifyPeerCertByName, ",") {
			t.Errorf("verification changed for %s", tc.field)
		}
	}
}

func TestExportPicksTheCoreAndKeepsNames(t *testing.T) {
	reality := mustParse(t, "vless://b831381d-6324-4d53-ad4f-8cda48b30811@de1.example.com:443?security=reality"+
		"&sni=www.example.com&fp=chrome&pbk=Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw&sid=ab&type=tcp#Germany")
	trojan := mustParse(t, "trojan://secret@tr.example.com:443?security=tls&sni=tr.example.com&type=ws&path=%2Ftr")

	onXray, data, err := Export(reality, nil, true)
	var xray map[string]any
	if err != nil || !onXray || json.Unmarshal(data, &xray) != nil {
		t.Fatalf("REALITY on Xray: %v, %s", err, data)
	}
	settings, _ := xray["settings"].(map[string]any)
	stream, _ := xray["streamSettings"].(map[string]any)
	if xray["protocol"] != "vless" || settings["address"] != "de1.example.com" || stream["sockopt"] != nil {
		t.Errorf("the Xray outbound keeps the name and binds no interface: %s", data)
	}

	onXray, data, err = Export(reality, nil, false)
	var box map[string]any
	if err != nil || onXray || json.Unmarshal(data, &box) != nil || box["type"] != "vless" {
		t.Errorf("REALITY on sing-box: %v, %s", err, data)
	}
	onXray, data, err = Export(trojan, nil, true)
	if err != nil || onXray || json.Unmarshal(data, &box) != nil || box["type"] != "trojan" || box["server"] != "tr.example.com" {
		t.Errorf("Trojan: %v, %s", err, data)
	}

	broken := trojan
	broken.Server = ""
	if _, _, err = Export(broken, nil, true); err == nil {
		t.Error("an invalid server is exported")
	}

	links := sampleLinks(t)
	_, data, err = Export(mustParse(t, links["wireguard"]), nil, true)
	var endpoint map[string]any
	if err != nil || json.Unmarshal(data, &endpoint) != nil || endpoint["type"] != "wireguard" || endpoint["peers"] == nil {
		t.Errorf("WireGuard is an endpoint: %v, %s", err, data)
	}
	_, data, err = Export(mustParse(t, links["ss over shadowtls"]), nil, true)
	var pair struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err != nil || json.Unmarshal(data, &pair) != nil || len(pair.Outbounds) != 2 ||
		pair.Outbounds[0]["detour"] != pair.Outbounds[1]["tag"] || pair.Outbounds[1]["type"] != "shadowtls" {
		t.Errorf("Shadowsocks over ShadowTLS: %v, %s", err, data)
	}
}
