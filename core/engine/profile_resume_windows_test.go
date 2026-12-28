package engine

import (
	"errors"
	"testing"
)

func TestPortableResumeConnectionAfterUnlock(t *testing.T) {
	const password = "test profile password"
	states := make(chan ConnectionState, 16)
	cfg := Config{DataDir: tempDir(t), MixedPort: freePort(t), Notify: func(method string, data any) {
		if method == EventConnectionChanged {
			states <- data.(ConnectionState)
		}
	}}
	var current *Engine
	closeProfile := func() {
		t.Helper()
		if current != nil {
			err := current.Close()
			current = nil
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(closeProfile)
	open := func(access ProfileAccess) (*Engine, []byte) {
		t.Helper()
		e, session, err := OpenWithProfile(cfg, access)
		if err != nil {
			t.Fatal(err)
		}
		current = e
		t.Cleanup(func() { clear(session) })
		return e, session
	}

	open(ProfileAccess{})
	closeProfile()
	first, _ := open(ProfileAccess{Action: "change", Mode: profilePassword, Password: password})
	link, _ := startTrojanServer(t)
	added, err := first.AddServers(AddServers{NewGroup: "Local", Text: link})
	if err != nil || len(added.IDs) != 1 {
		t.Fatalf("adding the local server: %v", err)
	}
	page := webPage(t)
	setSettings(t, first, func(s *Settings) {
		s.Server, s.AutoConnect = added.IDs[0], true
		s.Tun, s.SystemProxy, s.CheckIP = false, false, false
		s.KillSwitch, s.LatencyURL = KillSwitchOff, page
	})
	connectAndFetch(t, first, states, page)
	closeProfile()

	reject := func(access ProfileAccess, want error) {
		t.Helper()
		e, session, err := OpenWithProfile(cfg, access)
		clear(session)
		if e != nil {
			e.Close()
		}
		if !errors.Is(err, want) || e != nil || len(session) != 0 {
			t.Fatalf("expected a locked profile with %v, got %v", want, err)
		}
	}
	reject(ProfileAccess{}, ErrProfileLocked)
	reject(ProfileAccess{Action: "unlock", Password: "wrong"}, ErrProfilePassword)
	unlocked, session := open(ProfileAccess{Action: "unlock", Password: password})
	if got := unlocked.Info().ResumeServer; got != added.IDs[0] {
		t.Fatalf("resume server %q, want %q", got, added.IDs[0])
	}
	closeProfile()
	restarted, _ := open(ProfileAccess{Session: session})
	if restarted.Info().ResumeServer != "" {
		t.Fatal("a core restart reused the previous launch's resume request")
	}
}
