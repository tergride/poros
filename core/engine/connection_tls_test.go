package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"PorosCore/profile"
)

func TestTLSConsentFollowsTheEntryProfile(t *testing.T) {
	if !windowsTun && elevated() {
		t.Skip("the platform permits native spoofing in this process")
	}
	e, _, servers := openRestartTest(t)
	first, second := servers.IDs[0], servers.IDs[1]
	setTLS := func(id, mode string) {
		t.Helper()
		record, err := e.Server(ByID{ID: id})
		if err != nil {
			t.Fatal(err)
		}
		record.Profile.Trojan.TLS = profile.TLS{Enabled: true, ServerName: "actual.example.com", Spoof: mode}
		if mode == profile.SwitchOn {
			record.Profile.Trojan.TLS.SpoofSNI = "alternate.example.com"
		}
		if _, err := e.SaveServer(SaveServer{ID: id, Profile: record.Profile}); err != nil {
			t.Fatal(err)
		}
	}
	chain, err := e.SaveServer(SaveServer{GroupID: servers.Group.ID, Profile: chainProfile(first, second)})
	if err != nil {
		t.Fatal(err)
	}
	setTLS(first, profile.SwitchOff)
	setTLS(second, profile.SwitchOn)
	setSettings(t, e, func(s *Settings) {
		s.Server, s.SpoofDefault, s.SpoofSNI = chain.ID, true, "default.example.com"
	})
	if needed, err := e.needsTLSConsent(); err != nil || needed {
		t.Fatalf("an inner server or disabled entry prompted: %v", err)
	}
	setSettings(t, e, func(s *Settings) { s.SpoofDefault = false })
	setTLS(first, profile.SwitchOn)
	if needed, err := e.needsTLSConsent(); err != nil || !needed {
		t.Fatalf("an entry profile override was missed: %v", err)
	}
	if _, err := e.StartConnection(); reason(err) != ReasonSpoofUnavailable {
		t.Fatalf("a chain started without confirmation: %v", err)
	}
	if record, err := e.Server(ByID{ID: first}); err != nil || record.Profile.Trojan.TLS.Spoof != profile.SwitchOn || record.Profile.Trojan.TLS.SpoofSNI != "alternate.example.com" {
		t.Fatal("the profile override was lost")
	}
}

func TestTLSConsentIsForOneStart(t *testing.T) {
	if !windowsTun && elevated() {
		t.Skip("the platform permits native spoofing in this process")
	}
	e, states := openConnectionTest(t)
	useServer(t, e, fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=tls&sni=t.example.com#tls", freePort(t)))
	setSettings(t, e, func(s *Settings) {
		s.SystemProxy, s.Tun, s.CheckIP, s.KillSwitch = false, false, false, KillSwitchOff
	})
	check := func(want bool) {
		t.Helper()
		got, err := e.Handlers()[MethodConnectionNeedsTLSConsent](t.Context(), nil)
		if err != nil || got != want {
			t.Fatalf("TLS consent: got %v, %v, want %v", got, err, want)
		}
	}
	check(false)
	if _, err := e.StartConnection(); err != nil {
		t.Fatal(err)
	}
	first := waitState(t, states)
	if first.State != ConnectionRunning {
		t.Fatalf("ordinary TLS did not start: %s", first.Error)
	}
	setSettings(t, e, func(s *Settings) {
		s.SpoofDefault, s.SpoofSNI = true, "alternate.example.com"
	})
	check(true)
	before := e.conn.box.Load()
	if _, err := e.StartConnection(); reason(err) != ReasonSpoofUnavailable || e.conn.box.Load() != before {
		t.Fatalf("the prompt replaced the live connection: %v", err)
	}
	s, err := e.Settings()
	if err != nil {
		t.Fatal(err)
	}
	approval := ConnectionTarget{RequestID: first.RequestID, Server: s.Server, Preset: s.Preset}
	retry := func(approval ConnectionTarget) ConnectionState {
		t.Helper()
		raw, err := json.Marshal(ConnectionStart{WithoutSpoof: &approval})
		if err != nil {
			t.Fatal(err)
		}
		got, err := e.Handlers()[MethodConnectionStart](t.Context(), raw)
		if err != nil {
			t.Fatal(err)
		}
		return got.(ConnectionState)
	}
	wrong := approval
	wrong.SystemProxy = true
	if got := retry(wrong); got.RequestID != first.RequestID || got.State != ConnectionRunning || e.conn.box.Load() != before {
		t.Fatal("confirmation for a different mode was accepted")
	}
	if got := retry(approval); got.State != ConnectionStarting || got.RequestID == first.RequestID {
		t.Fatal("the current retry was not accepted")
	}
	for {
		state := waitState(t, states)
		if state.RequestID == first.RequestID {
			continue
		}
		if state.State != ConnectionRunning {
			t.Fatalf("confirmed start failed: %s", state.Error)
		}
		break
	}
	if saved, err := e.Settings(); err != nil || !saved.SpoofDefault || saved.SpoofSNI != s.SpoofSNI {
		t.Fatal("an exception for one connection changed saved settings")
	}
	after := e.conn.box.Load()
	if got := retry(approval); got.State != ConnectionRunning || got.RequestID == first.RequestID || after != e.conn.box.Load() {
		t.Fatal("the same consent started a second connection")
	}
	if _, err := e.StartConnection(); reason(err) != ReasonSpoofUnavailable || after != e.conn.box.Load() {
		t.Fatalf("later restart inherited consent: %v", err)
	}
	if _, err := e.StopConnection(); err != nil {
		t.Fatal(err)
	}
	if got := waitState(t, states); got.State != ConnectionIdle {
		t.Fatal("stop failed")
	}
	if got := retry(approval); got.State != ConnectionIdle {
		t.Fatal("stale confirmation reversed Stop")
	}
	check(true)
	if _, err := e.StartConnection(); reason(err) != ReasonSpoofUnavailable || e.ConnectionState().State != ConnectionIdle {
		t.Fatalf("idle start proceeded without confirmation: %v", err)
	}

	plan, err := e.loadConnectionPlan(s)
	if err != nil {
		t.Fatal(err)
	}
	plan.withoutSpoof = true
	built, err := e.buildConnection(t.Context(), plan, e.mixedPort, 0, f5Logins{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(built.singBox, []byte("t.example.com")) || bytes.Contains(built.singBox, []byte("alternate.example.com")) ||
		bytes.Contains(built.singBox, []byte(`"spoof"`)) {
		t.Fatal("the one-time exception changed the real SNI or kept spoofing")
	}
}
