package engine

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

func TestLinksParseMatchesExactSubscription(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	e.client.Transport = feedTransport{"/sub": []byte(vless("edge.example", "Edge"))}
	const base = "https://provider.invalid/sub?token="
	ids := map[string]string{}
	for _, token := range []string{"first-secret", "second-secret"} {
		added, err := e.AddSubscription(t.Context(), AddSubscription{URL: base + token})
		if err != nil {
			t.Fatal(err)
		}
		ids[token] = added.Group.ID
	}
	parse := e.Handlers()[MethodLinksParse]
	for token, id := range ids {
		link := base + token
		input := OutsideLink{Link: "poros://addsub/" + base64.RawURLEncoding.EncodeToString([]byte(link))}
		got, err := parse(t.Context(), []byte(jsonText(t, input)))
		if err != nil || got != (LinkInfo{Kind: LinkSubscription, GroupID: id}) || strings.Contains(jsonText(t, got), token) {
			t.Fatal("a known link must identify only its exact subscription")
		}
		if original, err := e.ParseLink(input); err != nil || original.URL != link {
			t.Fatal("the internal parser must keep the original link for mobile imports")
		}
		checkSubscriptionReveal(t, e, id, link, "")
	}
	input := OutsideLink{Link: "poros://addsub/" + base + "new-secret#Work"}
	got, err := parse(t.Context(), []byte(jsonText(t, input)))
	if err != nil || got != (LinkInfo{Kind: LinkSubscription, URL: base + "new-secret", Name: "Work"}) {
		t.Fatal("a new link on the same host must remain available for import")
	}
}

func TestOutsideLinks(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	encode := func(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }

	info, err := e.ParseLink(OutsideLink{Link: "poros://AddSub/" + encode("https://sub.example.com/u/8f3a#My%20VPN")})
	if err != nil || info.Kind != LinkSubscription || info.URL != "https://sub.example.com/u/8f3a" || info.Name != "My VPN" {
		t.Fatalf("subscription link: %+v, %v", info, err)
	}
	padded := base64.StdEncoding.EncodeToString([]byte("https://vpn.example.org/s/71bd"))
	if info, err = e.ParseLink(OutsideLink{Link: "throne://addsub/" + padded}); err != nil || info.URL != "https://vpn.example.org/s/71bd" || info.Name != "" {
		t.Fatalf("Throne subscription link: %+v, %v", info, err)
	}
	// The URL as it is, the way provider pages link other clients: its query stays, the fragment is the name.
	for link, want := range map[string]LinkInfo{
		"poros://addsub/https://sub.example.com/u/8f3a?token=a%2Fb&flag=1#My%20VPN": {URL: "https://sub.example.com/u/8f3a?token=a%2Fb&flag=1", Name: "My VPN"},
		" poros://addsub/HTTP://vpn.example.org/s/71bd ":                            {URL: "HTTP://vpn.example.org/s/71bd"},
		"poros://addsub/https://sub.example.com/u/8f3a#":                            {URL: "https://sub.example.com/u/8f3a"},
	} {
		info, err := e.ParseLink(OutsideLink{Link: link})
		if err != nil || info.Kind != LinkSubscription || info.URL != want.URL || info.Name != want.Name {
			t.Errorf("%s: %+v, %v", link, info, err)
		}
	}

	draft := PresetCopy{BasedOn: "all", Name: "Home", Rules: []PresetRule{rule(CondSuffix, "example.org", ActionBlock)}, DNS: "tls://1.1.1.1"}
	saved, err := e.SavePreset(draft)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := e.ExportPreset(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, err = e.ParseLink(OutsideLink{Link: exported.Link})
	if err != nil || info.Kind != LinkPreset || info.Preset == nil || info.Preset.Name != "Home" || info.Preset.BasedOn != "all" ||
		len(info.Preset.Rules) != 1 || info.Preset.DNS != "tls://1.1.1.1" {
		t.Fatalf("preset link: %+v, %v", info, err)
	}
	if presets, _ := e.Presets(); len(presets) != 3 {
		t.Fatalf("reading a link added a preset: %d presets", len(presets))
	}

	server := `{"type":"trojan","name":"🇩🇪 Home","server":"de.example.com","server_port":443,"trojan":{"password":"p","tls":{"enabled":true}}}`
	info, err = e.ParseLink(OutsideLink{Link: "poros://add/" + encode(server)})
	if err != nil || info.Kind != LinkServer || info.Server == nil ||
		!reflect.DeepEqual(*info.Server, Server{Name: "🇩🇪 Home", Protocol: "trojan", Host: "de.example.com", Port: 443, Country: "DE"}) {
		t.Fatalf("server link: %+v, %v", info, err)
	}

	throne := `{"type":"trojan","tag":"Throne","server":"th.example.com","server_port":8443,"password":"p"}`
	info, err = e.ParseLink(OutsideLink{Link: "throne://add/" + encode(throne)})
	if err != nil || info.Kind != LinkServer || info.Server == nil ||
		!reflect.DeepEqual(*info.Server, Server{Name: "Throne", Protocol: "trojan", Host: "th.example.com", Port: 8443, Security: "none"}) {
		t.Fatalf("Throne server link: %+v, %v", info, err)
	}

	for link, want := range map[string]string{
		"poros://add/" + encode(`{"type":"vless"}`): ReasonInvalidLink,
		"poros://add/%%%": ReasonInvalidLink,
		"throne://add/" + encode(`{"type":"direct"}`):     ReasonInvalidLink,
		"poros://addsub/" + encode("vless://id@host:443"): ReasonSingleServer,
		"poros://addsub/" + encode("ftp://example.com/x"): ReasonInvalidURL,
		"poros://addsub/%%%":                              ReasonInvalidLink,
		"poros://addsub/https://":                         ReasonInvalidURL,
		"poros://addsub/https:/sub.example.com/u/8f3a":    ReasonInvalidLink,
		"poros://addsub/vless://id@host:443":              ReasonInvalidLink,
		"throne://route/" + encode("{}"):                  ReasonInvalidLink,
		"poros://remoteroute/x":                           ReasonInvalidLink,
		"https://sub.example.com/u/8f3a":                  ReasonInvalidLink,
	} {
		if _, err := e.ParseLink(OutsideLink{Link: link}); reason(err) != want {
			t.Errorf("%s: %v, want %s", link, err, want)
		}
	}
	if err := checkSubscriptionURL("poros://add/" + encode("{}")); reason(err) != ReasonSingleServer {
		t.Errorf("a poros://add/ link pasted as a subscription: %v", err)
	}
}
