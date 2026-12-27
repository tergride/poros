package engine

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sagernet/bbolt"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"

	"PorosCore/config"
	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/marker"
	"PorosCore/internal/probe"
)

const browserLoginTimeout = 5 * time.Minute

type browserRequest struct {
	URL     string `json:"url"`
	Expires int64  `json:"expires"`
}

type browserResult struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	MRHSession string `json:"mrhSession,omitempty"`
	F5ST       string `json:"f5St,omitempty"`
}

type pendingLogin struct {
	ctx       context.Context
	request   browserRequest
	reply     chan browserResult
	delivered bool
}

func loginURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(raw, "\\ ?#\t\r\n") {
		return nil, failure(ReasonLoginFailed, "invalid F5 login URL")
	}
	return u, nil
}

func (e *Engine) browserLogin(parent context.Context, raw string, beforeBlock bool) (browserResult, error) {
	u, err := loginURL(raw)
	if err != nil {
		return browserResult{}, err
	}
	ctx, cancel := context.WithTimeout(parent, browserLoginTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	pending := &pendingLogin{ctx: ctx, request: browserRequest{URL: raw, Expires: deadline.UnixMilli()}, reply: make(chan browserResult, 1)}
	e.conn.mu.Lock()
	if a := e.conn.applied; a != nil {
		a.login = true
	}
	if err := e.conn.checkIntent(ctx); err != nil {
		e.conn.mu.Unlock()
		return browserResult{}, err
	}
	state := e.conn.state
	if state.State != ConnectionStarting || e.conn.login != nil {
		e.conn.mu.Unlock()
		return browserResult{}, failure(ReasonLoginFailed, "no connection waiting for a login")
	}
	e.conn.login = pending
	state.Login = &BrowserLogin{ID: newID(), Gateway: u.Host, BeforeBlock: beforeBlock}
	e.setState(state)
	e.conn.mu.Unlock()
	defer func() {
		e.conn.mu.Lock()
		defer e.conn.mu.Unlock()
		e.conn.login = nil
		if state := e.conn.state; state.Login != nil {
			state.Login = nil
			e.setState(state)
		}
	}()
	select {
	case <-ctx.Done():
		if parent.Err() == context.Canceled {
			return browserResult{}, parent.Err()
		}
		return browserResult{}, failure(ReasonLoginTimeout, "F5 login timed out")
	case result := <-pending.reply:
		if ctx.Err() == context.DeadlineExceeded {
			return browserResult{}, failure(ReasonLoginTimeout, "F5 login timed out")
		}
		if err := ctx.Err(); err != nil {
			return browserResult{}, err
		}
		switch result.Status {
		case "ok":
			if err := e.checkStartIntent(ctx); err != nil {
				return browserResult{}, err
			}
			return result, nil
		case "cancelled":
			return browserResult{}, failure(ReasonLoginCancelled, "F5 login cancelled")
		default:
			return browserResult{}, failure(ReasonLoginFailed, "F5 login failed")
		}
	}
}

func (c *connection) pendingBrowserLogin(id string) bool {
	return c.login != nil && c.login.ctx.Err() == nil && c.state.Login != nil && c.state.Login.ID == id && !c.login.delivered
}

func (e *Engine) claimBrowserLogin(p ByID) (browserRequest, error) {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if !e.conn.pendingBrowserLogin(p.ID) || e.conn.state.Login.Opened {
		return browserRequest{}, jsonrpc.Failed(ReasonInvalidValue, "no pending browser login")
	}
	state := e.conn.state
	login := *state.Login
	login.Opened = true
	state.Login = &login
	e.setState(state)
	return e.conn.login.request, nil
}

func validSessionValue(value string) bool {
	return len(value) > 0 && len(value) <= 4096 && !strings.ContainsAny(value, " ,") &&
		(&http.Cookie{Name: "session", Value: value}).Valid() == nil
}

func (e *Engine) finishBrowserLogin(p browserResult) (any, error) {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	valid := e.conn.pendingBrowserLogin(p.ID)
	if p.Status == "ok" {
		valid = valid && e.conn.state.Login.Opened && validSessionValue(p.MRHSession) && validSessionValue(p.F5ST)
	} else {
		valid = valid && (p.Status == "cancelled" || p.Status == "failed") && p.MRHSession == "" && p.F5ST == ""
	}
	if !valid {
		return nil, jsonrpc.Failed(ReasonInvalidValue, "invalid browser login response")
	}
	e.conn.login.delivered = true
	e.conn.login.reply <- p
	return nil, nil
}

type f5Logins struct {
	gateways []config.F5Gateway
	sessions map[string]browserResult
}

// Most starts can arm the system block before decoding any subscriptions.
// The flag is stored in clear JSON even when credentials are sealed. A hit
// only asks for local profile resolution, never authorizes browser access.
func (e *Engine) mayNeedBrowserLogin() bool {
	var found bool
	err := e.db.View(func(tx *bbolt.Tx) error {
		for _, name := range [][]byte{bucketServers, bucketEndpoints} {
			cursor := tx.Bucket(name).Cursor()
			for key, data := cursor.First(); key != nil; key, data = cursor.Next() {
				if bytes.Contains(data, []byte(`"saml":true`)) {
					found = true
					return nil
				}
			}
		}
		return nil
	})
	return err == nil && found
}

func (e *Engine) armBeforeTunnel() error {
	if marker.Taken(marker.Tun) {
		return tunTaken()
	}
	return e.armBlock()
}

// A restart never suspends protection or adds an exception for the webview.
func (e *Engine) loginBlocked(tun bool) bool {
	e.ks.mu.Lock()
	blocked := e.ks.link != nil || e.ks.local != nil || e.ks.activating || e.ks.releaseErr != nil
	held := e.ks.state.On
	e.ks.mu.Unlock()
	return blocked || held && (tun || e.sysProxy.Active())
}

// The caller holds the lifecycle. A cold start can defer the connected-mode
// block only for the explicit sign-ins the user approves before TUN.
func (e *Engine) prepareLogins(ctx context.Context, settings Settings, gateways []config.F5Gateway) (f5Logins, error) {
	logins := f5Logins{gateways: gateways}
	beforeBlock := settings.Tun && settings.KillSwitch == KillSwitchConnected
	for _, g := range gateways {
		if !g.SAML {
			continue
		}
		if e.loginBlocked(settings.Tun) {
			return f5Logins{}, failure(ReasonLoginBlocked, "the kill switch prevents F5 sign-in")
		}
		result, err := e.browserLogin(ctx, g.URL, beforeBlock)
		if err != nil {
			return f5Logins{}, err
		}
		if logins.sessions == nil {
			logins.sessions = make(map[string]browserResult)
		}
		logins.sessions[g.Tag] = result
	}
	if err := e.checkStartIntent(ctx); err != nil {
		return f5Logins{}, err
	}
	if beforeBlock {
		if err := e.armBeforeTunnel(); err != nil {
			return f5Logins{}, err
		}
	}
	return logins, nil
}

// Only the in-memory options of this start receive the session.
func (l f5Logins) apply(options *option.Options) error {
	for _, g := range l.gateways {
		session, ok := l.sessions[g.Tag]
		if !ok {
			continue
		}
		matched := false
		for _, ep := range options.Endpoints {
			if ep.Tag != g.Tag {
				continue
			}
			o, ok := ep.Options.(*option.OpenConnectEndpointOptions)
			if !ok || o.Flavor != "f5" || o.Server != g.URL || o.Detour.Tag != "" || o.TLS.Insecure || matched {
				return failure(ReasonLoginFailed, "F5 login gateway changed")
			}
			o.Username, o.Password = "", ""
			o.Cookie = "MRHSession=" + session.MRHSession + "; F5_ST=" + session.F5ST
			matched = true
		}
		if !matched {
			return failure(ReasonLoginFailed, "F5 login gateway missing")
		}
	}
	return nil
}

func (e *Engine) handleF5(logins f5Logins, tun bool) probe.BrowserAuth {
	if len(logins.gateways) == 0 {
		return nil
	}
	// OpenConnect may ask again after a rejected session. Never reopen the
	// browser or reuse the previous response during the same start.
	answered := make(map[string]bool)
	return func(ctx context.Context, tag string, request *adapter.VPNBrowserRequest) (*adapter.VPNBrowserResult, error) {
		if answered[tag] {
			return nil, failure(ReasonLoginFailed, "F5 rejected the session")
		}
		answered[tag] = true
		return e.answerF5(ctx, logins, tun, tag, request)
	}
}

func (e *Engine) answerF5(ctx context.Context, logins f5Logins, tun bool, tag string, request *adapter.VPNBrowserRequest) (*adapter.VPNBrowserResult, error) {
	if request == nil || request.Cookies == nil || request.Callback != nil || request.Headers != nil ||
		request.Cookies.FinalURL != "" || len(request.Cookies.EarlyNames) != 0 || len(request.Cookies.Names) != 2 ||
		request.Cookies.Names[0] != "MRHSession" || request.Cookies.Names[1] != "F5_ST" {
		return nil, errors.New("unsupported browser authentication request")
	}
	for _, g := range logins.gateways {
		if g.Tag != tag || g.URL != request.URL {
			continue
		}
		if g.SAML {
			return nil, failure(ReasonLoginFailed, "F5 rejected the session")
		}
		if tun {
			return nil, failure(ReasonLoginBeforeTun, "enable SAML before starting TUN")
		}
		if e.loginBlocked(tun) {
			return nil, failure(ReasonLoginBlocked, "the kill switch prevents F5 sign-in")
		}
		result, err := e.browserLogin(ctx, g.URL, false)
		if err != nil {
			return nil, err
		}
		return &adapter.VPNBrowserResult{Cookies: []adapter.VPNBrowserCookie{
			{Name: "MRHSession", Value: result.MRHSession}, {Name: "F5_ST", Value: result.F5ST},
		}}, nil
	}
	return nil, failure(ReasonLoginFailed, "unrecognized F5 login gateway")
}
