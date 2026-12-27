package engine

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"strings"
	"testing"
)

func settingsWithTestSecrets(t *testing.T) Settings {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	s.ProxyPassword = proxySecret
	s.WARPWireGuard.PrivateKey = warpKey
	s.WARPMASQUE.PrivateKey = base64.StdEncoding.EncodeToString(der)
	return s
}

func TestSettingsRPCViewAndPatch(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	h := e.Handlers()
	want := settingsWithTestSecrets(t)
	const replacement = "replacement-password-32cd"
	secrets := []string{proxySecret, replacement, warpKey, want.WARPMASQUE.PrivateKey}
	checkSecrets := func(method, text string) {
		t.Helper()
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Fatalf("%s exposed a credential", method)
			}
		}
	}
	checkView := func(method string, value any) {
		t.Helper()
		text := jsonText(t, value)
		checkSecrets(method, text)
		if strings.Contains(text, `"proxyPassword":`) || strings.Contains(text, `"privateKey":`) ||
			!strings.Contains(text, `"hasProxyPassword":`) || strings.Count(text, `"hasPrivateKey":`) != 2 {
			t.Fatalf("%s returned unexpected credential fields", method)
		}
		view, ok := value.(SettingsView)
		if !ok || view.SettingsFields != want.SettingsFields || view.HasProxyPassword != (want.ProxyPassword != "") ||
			view.WARPWireGuard.HasPrivateKey != (want.WARPWireGuard.PrivateKey != "") ||
			view.WARPMASQUE.HasPrivateKey != (want.WARPMASQUE.PrivateKey != "") ||
			view.WARPWireGuard.Endpoint != want.WARPWireGuard.Endpoint || view.WARPMASQUE.HTTP != want.WARPMASQUE.HTTP {
			t.Fatalf("%s returned incorrect settings or presence flags", method)
		}
	}
	set := func(raw string) {
		t.Helper()
		*events = nil
		reply, err := h[MethodSettingsSet](t.Context(), []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		checkView(MethodSettingsSet, reply)
		seen := false
		for _, ev := range *events {
			if ev.method == EventSettingsChanged {
				checkView(ev.method, ev.params)
				seen = true
			}
		}
		if stored, err := e.Settings(); err != nil || stored != want || !seen {
			t.Fatalf("settings were not persisted and announced as expected: %v", err)
		}
	}
	set(jsonText(t, want))
	reply, err := h[MethodSettingsGet](t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkView(MethodSettingsGet, reply)
	debug, err := e.DebugInfo()
	if err != nil {
		t.Fatal(err)
	}
	checkSecrets(MethodAppDebugInfo, debug)

	want.Language, want.WARPWireGuard.Endpoint, want.WARPMASQUE.HTTP = "ru", "wg.example:2408", WARPHTTP2
	set(`{"language":"ru","warpWireGuard":{"endpoint":"wg.example:2408"},"warpMasque":{"http":"h2"}}`)
	want.ProxyPassword, want.WARPWireGuard.PrivateKey = replacement, ""
	set(`{"proxyPassword":"` + replacement + `","warpWireGuard":{"privateKey":""}}`)
	want.ProxyPassword, want.WARPMASQUE.PrivateKey = "", ""
	set(`{"proxyPassword":"","warpMasque":{"privateKey":""}}`)
}

func TestSettingsRevealOnlyRequestedField(t *testing.T) {
	e, events := openTest(t, tempDir(t))
	want := settingsWithTestSecrets(t)
	if _, err := e.SetSettings(want); err != nil {
		t.Fatal(err)
	}
	*events = nil
	reveal := e.Handlers()[MethodSettingsReveal]
	for field, secret := range map[string]string{
		"proxyPassword": want.ProxyPassword,
		"warpWireGuard": want.WARPWireGuard.PrivateKey,
		"warpMasque":    want.WARPMASQUE.PrivateKey,
	} {
		got, err := reveal(t.Context(), []byte(`{"field":"`+field+`"}`))
		if err != nil || jsonText(t, got) != jsonText(t, map[string]string{"value": secret}) {
			t.Fatalf("unexpected reveal reply for %s", field)
		}
	}
	const unknown = "unrecognized-field-1234"
	_, err := reveal(t.Context(), []byte(`{"field":"`+unknown+`"}`))
	if reason(err) != ReasonInvalidValue || strings.Contains(jsonText(t, err), unknown) {
		t.Fatal("an unknown credential should be rejected without echoing the field")
	}
	if stored, err := e.Settings(); err != nil || stored != want || len(*events) != 0 {
		t.Fatal("revealing a credential changed settings or published an event")
	}
}
