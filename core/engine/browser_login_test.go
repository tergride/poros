package engine

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"

	"PorosCore/config"
	"PorosCore/profile"
)

func waitBrowserLogin(t *testing.T, states <-chan ConnectionState) BrowserLogin {
	t.Helper()
	timeout := time.After(15 * time.Second)
	for {
		select {
		case state := <-states:
			if state.State != ConnectionStarting {
				t.Fatalf("no login, state=%s error=%s %s", state.State, state.Error, state.ErrorText)
			}
			if state.Login != nil && !state.Login.Opened {
				return *state.Login
			}
		case <-timeout:
			t.Fatal("no browser challenge")
		}
	}
}

func TestF5Login(t *testing.T) {
	for _, before := range []bool{false, true} {
		t.Run(map[bool]string{true: "before startup", false: "gateway challenge"}[before], func(t *testing.T) {
			// A real OpenConnect client, up to the authenticated request for the tunnel profile.
			request := make(chan bool, 1)
			var authenticated atomic.Bool
			gateway := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/staff":
					if before && !authenticated.Load() {
						t.Error("a preauthenticated client asked for a password")
					}
					http.Redirect(w, r, "/login?SAMLRequest=test", http.StatusFound)
				case "/vdesk/vpn/index.php3":
					authenticated.Store(true)
					mrh, err1 := r.Cookie("MRHSession")
					st, err2 := r.Cookie("F5_ST")
					select {
					case request <- err1 == nil && err2 == nil && mrh.Value == "test-session" && st.Value == "test-token":
					default:
					}
					w.WriteHeader(http.StatusForbidden)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(gateway.Close)
			addr := gateway.Listener.Addr().(*net.TCPAddr)
			o := &profile.OpenConnect{Flavor: "f5", SAML: before, Path: "/staff",
				CA: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: gateway.Certificate().Raw}))}
			if before {
				o.Password = "{otp}"
			}
			p := profile.Profile{Type: profile.TypeOpenConnect, Name: "F5", Server: "127.0.0.1", ServerPort: addr.Port, OpenConnect: o}
			e, states := openConnectionTest(t)
			useServer(t, e, profile.PorosLink(p))
			if e.mayNeedBrowserLogin() != before {
				t.Fatal("only explicit sign-in can defer initial protection")
			}
			if _, err := e.StartConnection(); err != nil {
				t.Fatal(err)
			}
			login := waitBrowserLogin(t, states)
			if login.ID == "" || login.Gateway != addr.String() {
				t.Fatal("wrong gateway in approval")
			}
			result := browserResult{ID: login.ID, Status: "ok", MRHSession: "test-session", F5ST: "test-token"}
			if _, err := e.finishBrowserLogin(result); err == nil {
				t.Fatal("session accepted before approval")
			}
			claim, err := e.claimBrowserLogin(ByID{ID: login.ID})
			if err != nil || claim.URL != gateway.URL+"/staff" || claim.Expires <= time.Now().UnixMilli() {
				t.Fatalf("claim: %v", err)
			}
			if _, err = e.claimBrowserLogin(ByID{ID: login.ID}); err == nil {
				t.Fatal("claimed twice")
			}
			invalid := result
			invalid.F5ST += "; other=value"
			if _, err = e.finishBrowserLogin(invalid); err == nil {
				t.Fatal("accepted a third cookie")
			}
			data, _ := json.Marshal(result)
			if _, err = e.Handlers()[MethodBrowserResult](t.Context(), data); err != nil {
				t.Fatal(err)
			}
			if _, err = e.finishBrowserLogin(result); err == nil {
				t.Fatal("replayed a session")
			}
			select {
			case valid := <-request:
				if !valid {
					t.Fatal("incorrect session for the gateway")
				}
			case <-time.After(12 * time.Second):
				t.Fatalf("no authenticated request: %s", e.ConnectionState().ErrorText)
			}
			state := waitState(t, states)
			if state.Login != nil || state.State != ConnectionIdle || state.Error != ReasonLoginFailed {
				t.Fatalf("rejected session: %s %s %s", state.State, state.Error, state.ErrorText)
			}
			settings, _ := e.Settings()
			saved, err := e.Server(ByID{ID: settings.Server})
			if err != nil || saved.Profile.OpenConnect.Password != o.Password || saved.Profile.OpenConnect.SAML != before {
				t.Fatal("login changed the saved profile")
			}
			data, _ = json.Marshal(saved)
			if strings.Contains(string(data), "test-session") || strings.Contains(string(data), "test-token") {
				t.Fatal("saved the transient session")
			}
		})
	}
}

func TestCloseWithNetworkCheckWaitingForBrowserLogin(t *testing.T) {
	e, states := openConnectionTest(t)
	useServer(t, e, profile.PorosLink(profile.Profile{Type: profile.TypeOpenConnect, Name: "F5", Server: "127.0.0.1", ServerPort: 443,
		OpenConnect: &profile.OpenConnect{Flavor: "f5", SAML: true}}))
	if _, err := e.StartConnection(); err != nil {
		t.Fatal(err)
	}
	login := waitBrowserLogin(t, states)
	if _, err := e.CheckNetwork(); err != nil {
		t.Fatal(err)
	}
	// No request should reach an external service, even as the lifecycle unlocks.
	e.clearNetworkCheck()
	done := make(chan error, 1)
	go func() { done <- e.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		_, _ = e.finishBrowserLogin(browserResult{ID: login.ID, Status: "cancelled"})
		t.Fatal("close waited on the pending browser login")
	}
	if _, err := e.StartConnection(); !errors.Is(err, context.Canceled) {
		t.Fatalf("start after shutdown: %v", err)
	}
	if _, err := e.CheckNetwork(); !errors.Is(err, context.Canceled) {
		t.Fatalf("network check after shutdown: %v", err)
	}
}

func TestBrowserLoginCancellation(t *testing.T) {
	e, states := openConnectionTest(t)
	useServer(t, e, profile.PorosLink(profile.Profile{Type: profile.TypeOpenConnect, Name: "F5", Server: "127.0.0.1", ServerPort: 443,
		OpenConnect: &profile.OpenConnect{Flavor: "f5", SAML: true}}))
	_, _ = e.StartConnection()
	first := waitBrowserLogin(t, states)
	settings, err := e.Settings()
	if err != nil {
		t.Fatal(err)
	}
	e.forgetResults(map[string]bool{settings.Server: true}, true)
	e.conn.mu.Lock()
	stale := e.latency.changedSerial == e.conn.serial
	e.conn.mu.Unlock()
	if !stale {
		t.Fatal("an edit did not invalidate the profile read before login")
	}
	_, _ = e.StartConnection()
	second := waitBrowserLogin(t, states)
	if first.ID == second.ID {
		t.Fatal("reused login ID")
	}
	if _, err := e.finishBrowserLogin(browserResult{ID: first.ID, Status: "cancelled"}); err == nil {
		t.Fatal("cancelled the wrong start")
	}
	if _, err := e.finishBrowserLogin(browserResult{ID: second.ID, Status: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	if state := waitState(t, states); state.Error != ReasonLoginCancelled || state.Login != nil {
		t.Fatalf("cancel: %s", state.Error)
	}
	_, _ = e.StartConnection()
	third := waitBrowserLogin(t, states)
	_, _ = e.StopConnection()
	if state := waitState(t, states); state.Error != "" || state.Login != nil {
		t.Fatalf("stop: %s", state.Error)
	}
	if _, err := e.claimBrowserLogin(ByID{ID: third.ID}); err == nil {
		t.Fatal("claimed after stop")
	}
	_, _ = e.StartConnection()
	fourth := waitBrowserLogin(t, states)
	setMode(t, e, KillSwitchOff)
	if state := waitState(t, states); state.Error != ReasonLoginCancelled || state.Login != nil {
		t.Fatal("a protection change left an outdated login pending")
	}
	if _, err := e.claimBrowserLogin(ByID{ID: fourth.ID}); err == nil {
		t.Fatal("claimed after a protection change")
	}
}

func TestF5LoginCannotPublishAfterSelectionChange(t *testing.T) {
	e, states, servers := openRestartTest(t)
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	e.conn.mu.Lock()
	serial := e.nextRequest()
	e.setState(ConnectionState{State: ConnectionStarting})
	e.conn.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	plan, err := e.prepareConnection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.browserLogin(ctx, "https://vpn.example:443", false)
		done <- err
	}()
	login := waitBrowserLogin(t, states)
	if _, err := e.claimBrowserLogin(ByID{ID: login.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.finishBrowserLogin(browserResult{ID: login.ID, Status: "ok", MRHSession: "test", F5ST: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	setSettings(t, e, func(s *Settings) { s.TunMTU-- })
	if err := e.checkStartIntent(ctx); err != nil {
		t.Fatalf("a pending settings edit canceled the login: %v", err)
	}
	setSettings(t, e, func(s *Settings) { s.Server = servers.IDs[1] })
	stale := ConnectionState{State: ConnectionRunning, ServerID: plan.settings.Server}
	err = e.publishStart(ctx, serial, stale)
	var failed connError
	if !errors.As(err, &failed) || failed.reason != ReasonLoginCancelled || e.ConnectionState().State != ConnectionStarting {
		t.Fatalf("the old approval was not rejected: %v", err)
	}
}

func TestF5LoginProtection(t *testing.T) {
	gateways := []config.F5Gateway{
		{Tag: config.TagProxy, URL: "https://vpn.example:443", SAML: true},
		{Tag: config.EndpointTag(0), URL: "https://other.example:443", SAML: true},
	}
	for _, mode := range []string{"cold", "cancel", "held", "refused", "ordinary"} {
		t.Run(mode, func(t *testing.T) {
			g := &fakeGuard{rights: mode != "refused"}
			k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
			s := Settings{SettingsFields: SettingsFields{Tun: true, KillSwitch: KillSwitchConnected}}
			if mode == "held" {
				if err := k.armBlock(); err != nil {
					t.Fatal(err)
				}
			}
			k.conn.mu.Lock()
			k.setState(ConnectionState{State: ConnectionStarting})
			k.conn.mu.Unlock()
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				k.conn.lifecycle.Lock()
				defer k.conn.lifecycle.Unlock()
				entries := gateways
				if mode == "ordinary" {
					entries = nil
				}
				_, err := k.prepareLogins(ctx, s, entries)
				done <- err
			}()
			if mode == "cold" || mode == "cancel" || mode == "refused" {
				for i, gateway := range gateways {
					login := waitBrowserLogin(t, k.states)
					if !login.BeforeBlock || g.on() || "https://"+login.Gateway != gateway.URL {
						t.Fatal("wrong warning, block or gateway before login")
					}
					if _, err := k.claimBrowserLogin(ByID{ID: login.ID}); err != nil {
						t.Fatal(err)
					}
					result := browserResult{ID: login.ID, Status: "ok", MRHSession: "test", F5ST: "test"}
					if mode == "cancel" && i == 1 {
						result = browserResult{ID: login.ID, Status: "cancelled"}
					}
					if _, err := k.finishBrowserLogin(result); err != nil {
						t.Fatal(err)
					}
				}
			}
			err := <-done
			want := map[string]string{"cancel": ReasonLoginCancelled, "held": ReasonLoginBlocked, "refused": ReasonKillSwitchNeedsElevation}[mode]
			var problem connError
			if want == "" && err != nil || want != "" && (!errors.As(err, &problem) || problem.reason != want) {
				t.Fatalf("want %q, got %v", want, err)
			}
			arms, disarms := g.counts()
			wantBlock := mode != "cancel" && mode != "refused"
			if g.on() != wantBlock || arms > 1 || disarms != 0 || k.ConnectionState().Login != nil {
				t.Fatalf("block=%t, armed %d times, disarmed %d times", g.on(), arms, disarms)
			}
		})
	}
}

func TestF5LoginScope(t *testing.T) {
	for _, raw := range []string{"http://test.invalid", "https://user@host.invalid", "https://test.invalid/path?a=b", "https://test.invalid/#fragment", "https://test.invalid/\\path"} {
		if _, err := loginURL(raw); err == nil {
			t.Fatal("unsafe login URL")
		}
	}
	const target = "https://test.invalid:443"
	e := &Engine{notify: func(string, any) {}}
	e.conn.state.State = ConnectionStarting
	logins := f5Logins{gateways: []config.F5Gateway{{Tag: "first", URL: target}}}
	request := &adapter.VPNBrowserRequest{URL: target, Cookies: &adapter.VPNBrowserCookies{Names: []string{"MRHSession", "F5_ST"}}}
	var problem connError
	if _, err := e.answerF5(t.Context(), logins, true, "first", request); !errors.As(err, &problem) || problem.reason != ReasonLoginBeforeTun {
		t.Fatal("opened after TUN")
	}
	if _, err := e.answerF5(t.Context(), logins, false, "other", request); !errors.As(err, &problem) || problem.reason != ReasonLoginFailed {
		t.Fatal("unrecognized gateway")
	}
	e.ks.activating = true
	if _, err := e.answerF5(t.Context(), logins, false, "first", request); !errors.As(err, &problem) || problem.reason != ReasonLoginBlocked {
		t.Fatal("a gateway challenge must respect existing protection")
	}
	e.ks.activating = false
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := e.answerF5(ctx, logins, false, "first", request); !errors.As(err, &problem) || problem.reason != ReasonLoginTimeout || e.ConnectionState().Login != nil {
		t.Fatalf("expiry: %v", err)
	}
}
