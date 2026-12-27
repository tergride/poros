package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"PorosCore/config"
	"PorosCore/internal/jsonrpc"
	"PorosCore/profile"
	"github.com/sagernet/bbolt"
)

func OpenMobile(cfg Config) (*Engine, error) {
	e, err := Open(cfg)
	if err != nil {
		return nil, err
	}
	e.client.CheckRedirect = mobileRedirect
	return e, nil
}

func mobileRedirect(next *http.Request, via []*http.Request) error {
	if len(via) >= 10 || next.URL.Scheme != "https" || next.URL.User != nil {
		return http.ErrUseLastResponse
	}
	// A subscription path can contain the access token.
	next.Header.Del("Referer")
	return nil
}

// MobilePreview keeps credentials and the exact downloaded document in Go.
// Only its summary crosses the WebView boundary. A confirmation never refetches.
type MobilePreview struct {
	Token       string      `json:"token"`
	Kind        string      `json:"kind"`
	Name        string      `json:"name"`
	Count       int         `json:"count"`
	Skipped     int         `json:"skipped"`
	Unsupported int         `json:"unsupported"`
	Duplicates  int         `json:"duplicates"`
	Names       []string    `json:"names"`
	Backup      *BackupInfo `json:"backup,omitempty"`
	Routing     bool        `json:"routing"`
	expires     time.Time
	apply       func(bool) error
	resolve     func(context.Context, string) (*MobilePreview, error)
}

// Files, QR images and shared text can contain an ambiguous HTTPS link.
// The WebView chooses the operation by token without seeing the address.
func (p *MobilePreview) ResolveLink(ctx context.Context, token, kind string) (*MobilePreview, error) {
	if p == nil || p.resolve == nil || p.Token != token || time.Now().After(p.expires) {
		return nil, jsonrpc.Failed("preview_expired", "expired link")
	}
	if kind != "subscription" && (kind != "server" || p.Kind != "link") {
		return nil, jsonrpc.Failed(ReasonInvalidValue, "invalid link type")
	}
	preview, err := p.resolve(ctx, kind)
	if err == nil {
		p.resolve = nil
	}
	return preview, err
}

func (p *MobilePreview) Confirm(token string, routing bool) error {
	if p == nil || p.apply == nil || p.Token != token || time.Now().After(p.expires) {
		return jsonrpc.Failed("preview_expired", "expired import")
	}
	commit := p.apply
	p.apply = nil
	if routing && !p.Routing {
		return jsonrpc.Failed("incompatible", "incompatible routing")
	}
	return commit(routing)
}

func mobileGroupCompatible(g GroupSettings) bool {
	return g.FrontProxy == "" && g.LandingProxy == "" && g.ServerAddress == ""
}

func mobileServerCompatible(r serverRecord, g GroupSettings) bool {
	return len(r.Lost) == 0 && mobileGroupCompatible(g) && config.MobileSupported(r.Profile)
}

func (e *Engine) PreviewMobile(ctx context.Context, kind, text, name, password, id string) (*MobilePreview, error) {
	p := &MobilePreview{Token: newID(), Kind: kind, Names: []string{}}
	text = strings.TrimSpace(text)
	if kind == "text" || kind == "subscription" {
		lower := strings.ToLower(text)
		wrapped := strings.HasPrefix(lower, "poros://addsub/") || strings.HasPrefix(lower, "throne://addsub/")
		if wrapped {
			link, err := e.ParseLink(OutsideLink{Link: text})
			if err != nil {
				return nil, err
			}
			text = link.URL
			if strings.TrimSpace(name) == "" {
				name = link.Name
			}
		}
		if kind == "text" && !strings.ContainsAny(text, "\r\n") {
			u, err := url.Parse(text)
			if wrapped || err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.User == nil && u.Host != "" {
				p.Kind = "link"
				if wrapped {
					p.Kind = "subscriptionLink"
				}
				p.expires = time.Now().Add(5 * time.Minute)
				p.resolve = func(ctx context.Context, choice string) (*MobilePreview, error) {
					return e.PreviewMobile(ctx, choice, text, name, "", "")
				}
				return p, nil
			}
		}
	}
	known := map[string]bool{}
	store, err := e.groups()
	if err != nil {
		return nil, err
	}
	for _, g := range store {
		if id != "" && g.ID == id {
			continue
		}
		rows, err := e.serverRecords(g.ID)
		if err != nil {
			return nil, err
		}
		for _, s := range rows {
			known[contentKey(s.Profile)] = true
		}
	}
	count := func(rows []serverRecord, g GroupSettings) {
		for _, s := range rows {
			p.Count++
			if !mobileServerCompatible(s, g) {
				p.Unsupported++
			}
			k := contentKey(s.Profile)
			if known[k] {
				p.Duplicates++
			}
			known[k] = true
			if len(p.Names) < 4 {
				p.Names = append(p.Names, s.view("").Name)
			}
		}
	}
	if kind == "backup" {
		var sealed sealedBackup
		if json.Unmarshal([]byte(text), &sealed) != nil || sealed.Sealed == nil {
			return nil, jsonrpc.Failed("sealed_required", "expected a sealed backup")
		}
		// Desktop allows larger KDF allocations than a mobile process can afford.
		if sealed.Sealed.Memory > 128*1024 || sealed.Sealed.Threads > 8 {
			return nil, invalidBackup("backup exceeds mobile resource limits")
		}
		file, err := e.readBackup(text, password)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(file.Parts, BackupProfiles) {
			return nil, jsonrpc.Failed("no_profiles", "no profile section")
		}
		info := backupInfo(file)
		p.Backup = &info
		p.Routing = slices.Contains(file.Parts, BackupRouting) && len(file.Endpoints) == 0
		for _, preset := range file.Presets {
			if !mobileRules(preset) {
				p.Routing = false
			}
		}
		for _, g := range file.Groups {
			count(file.Servers[g.ID], g.Settings)
		}
		// Drop unrelated desktop secrets before retaining the reviewed sections.
		file.OTP = nil
		file.Settings = nil
		file.Endpoints = nil
		file.Parts = []string{BackupProfiles}
		if p.Routing {
			file.Parts = append(file.Parts, BackupRouting)
		} else {
			file.Presets = nil
		}
		p.apply = func(routing bool) error {
			parts := []string{BackupProfiles}
			if routing {
				parts = append(parts, BackupRouting)
			}
			body, err := json.Marshal(file)
			if err != nil {
				return err
			}
			_, err = e.RestoreBackup(BackupRestore{Text: string(body), Parts: parts})
			return err
		}
	} else {
		now := e.now().UnixMilli()
		rec := groupRecord{ID: newID(), Kind: GroupManual, Name: strings.TrimSpace(name), AddedAt: now}
		var rows []serverRecord
		switch kind {
		case "subscription", "update":
			var old []serverRecord
			if kind == "update" {
				rec, err = e.subscription(id)
				if err != nil {
					return nil, err
				}
				old, err = e.serverRecords(id)
				if err != nil {
					return nil, err
				}
			} else {
				if err := checkSubscriptionURL(text); err != nil {
					return nil, err
				}
				if e.hasURL(text) {
					return nil, jsonrpc.Failed(ReasonDuplicate, "already added")
				}
				rec.Kind, rec.URL = GroupSubscription, text
			}
			u, err := url.Parse(rec.URL)
			if err != nil || u.Scheme != "https" || u.User != nil {
				return nil, jsonrpc.Failed("https_required", "expected HTTPS")
			}
			// A desktop backup can carry a device ID and provider overrides.
			// Never send them on the phone without a separate opt-in.
			request := rec
			request.Settings.DeviceInfo = "off"
			doc, info, failure := e.download(ctx, request)
			if failure != nil {
				return nil, failure.rpc()
			}
			rows, _ = e.applySubscription(&rec, doc, info, old, now)
		case "text", "server":
			doc, err := profile.ParseDocument([]byte(text))
			if err != nil || len(doc.Profiles) == 0 {
				return nil, jsonrpc.Failed(ReasonNoServers, "no servers")
			}
			kind = "text"
			if rec.Name == "" {
				rec.Name = "Poros"
			}
			rec.Servers, rec.Skipped = len(doc.Profiles), doc.SkippedCount
			for _, server := range doc.Profiles {
				rows = append(rows, serverRecord{ID: newID(), Profile: server})
			}
		default:
			return nil, errors.New("invalid import")
		}
		p.Name, p.Kind, p.Skipped = rec.view().Name, kind, rec.Skipped
		count(rows, rec.Settings)
		p.apply = func(bool) error { return e.commitMobileGroup(rec, rows, kind == "update") }
	}
	p.expires = time.Now().Add(5 * time.Minute)
	return p, nil
}

func mobileRules(p copyRecord) bool {
	if p.DirectDNS != "" || p.Default == ActionWARP || p.Default == ActionEndpoint {
		return false
	}
	for _, rule := range p.Rules {
		if rule.Action == ActionWARP || rule.Action == ActionEndpoint {
			return false
		}
		for _, cond := range rule.Conditions {
			switch cond.Kind {
			case CondProcessName, CondProcessPath, CondProcessPathRegex:
				return false
			}
		}
	}
	return true
}

func (e *Engine) commitMobileGroup(g groupRecord, rows []serverRecord, update bool) error {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	if update {
		old, err := e.subscription(g.ID)
		if err != nil || old.URL != g.URL {
			return jsonrpc.Failed("preview_expired", "subscription changed")
		}
	} else if g.URL != "" && e.hasURL(g.URL) {
		return jsonrpc.Failed(ReasonDuplicate, "already added")
	}
	err := e.db.Update(func(tx *bbolt.Tx) error {
		settings, err := readSettings(tx)
		if err != nil {
			return err
		}
		if err := storeGroup(tx, &g, rows); err != nil {
			return err
		}
		if settings.Server != "" {
			place, err := findServer(tx, settings.Server)
			if err != nil {
				return err
			}
			if place.found() {
				return nil
			}
			settings.Server = ""
		}
		for _, row := range rows {
			if mobileServerCompatible(row, g.Settings) {
				settings.Server = row.ID
				break
			}
		}
		return e.writeSettings(tx, settings)
	})
	if err == nil {
		e.announce(g.ID)
	}
	return err
}

type MobileGroup struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Used   int64  `json:"used"`
	Total  int64  `json:"total"`
	Expire int64  `json:"expire"`
}
type MobileServer struct {
	ID          string `json:"id"`
	Group       string `json:"group"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	Country     string `json:"country"`
	Supported   bool   `json:"supported"`
	TCPLatency  bool   `json:"tcpLatency"`
	TCPOnly     bool   `json:"tcpOnly"`
	Unencrypted bool   `json:"unencrypted"`
}
type MobileLibrary struct {
	Groups  []MobileGroup  `json:"groups"`
	Servers []MobileServer `json:"servers"`
	Presets []Preset       `json:"presets"`
	UDPDNS  []string       `json:"udpDns,omitempty"`
	Server  string         `json:"server"`
	Preset  string         `json:"preset"`
}

func (e *Engine) MobileLibrary() (MobileLibrary, error) {
	lib := MobileLibrary{Groups: []MobileGroup{}, Servers: []MobileServer{}}
	settings, err := e.Settings()
	if err != nil {
		return lib, err
	}
	lib.Server, lib.Preset = settings.Server, settings.Preset
	lib.Presets, err = e.Presets()
	if err != nil {
		return lib, err
	}
	groups, err := e.Groups()
	if err != nil {
		return lib, err
	}
	for _, g := range groups {
		lib.Groups = append(lib.Groups, MobileGroup{g.ID, g.Name, g.Kind, int64(g.Upload + g.Download), int64(g.Total), g.Expire})
		rows, err := e.serverRecords(g.ID)
		if err != nil {
			return lib, err
		}
		for _, r := range rows {
			s := r.view(g.ID)
			supported := mobileServerCompatible(r, g.Settings)
			lib.Servers = append(lib.Servers, MobileServer{
				ID: s.ID, Group: g.ID, Name: s.Name, Protocol: s.Protocol, Country: s.Country,
				Supported: supported, TCPLatency: supported && config.MobileTCP(r.Profile),
				TCPOnly:     supported && config.MobileTCPOnly(r.Profile),
				Unencrypted: supported && config.MobileUnencrypted(r.Profile),
			})
		}
	}
	if slices.ContainsFunc(lib.Servers, func(s MobileServer) bool { return s.TCPOnly }) {
		for _, view := range lib.Presets {
			preset, found, err := e.preset(view.ID)
			if err != nil {
				return lib, err
			}
			if found && config.MobileUDPDNS(preset) {
				lib.UDPDNS = append(lib.UDPDNS, view.ID)
			}
		}
	}
	return lib, nil
}

func (e *Engine) ChooseMobile(server, preset string) error {
	s, err := e.Settings()
	if err != nil {
		return err
	}
	if server != "" {
		if _, err := e.MobileProfile(server); err != nil {
			return err
		}
		s.Server = server
	}
	if preset != "" {
		if _, found, err := e.preset(preset); err != nil || !found {
			return jsonrpc.Failed("incompatible", "invalid preset")
		}
		s.Preset = preset
	}
	_, err = e.SetSettings(s)
	return err
}

func (e *Engine) MobileProfile(id string) (profile.Profile, error) {
	server, err := e.Server(ByID{ID: id})
	if err != nil {
		return profile.Profile{}, err
	}
	group, found, err := e.group(server.Server.GroupID)
	if err != nil || !found || len(server.Server.Need) != 0 || !mobileGroupCompatible(group.Settings) || !config.MobileSupported(server.Profile) {
		return profile.Profile{}, jsonrpc.Failed("incompatible", "unsupported profile")
	}
	return server.Profile, nil
}

func (e *Engine) MobileConnection(approvedServer string) (profile.Profile, config.Preset, error) {
	s, err := e.Settings()
	if err != nil {
		return profile.Profile{}, config.Preset{}, err
	}
	preset, found, err := e.preset(s.Preset)
	if err != nil || !found {
		return profile.Profile{}, config.Preset{}, errors.New("missing preset")
	}
	server, err := e.MobileProfile(s.Server)
	if err == nil && config.MobileTCPOnly(server) && config.MobileUDPDNS(preset) {
		return profile.Profile{}, config.Preset{}, errors.New("incompatible DNS transport")
	}
	if err == nil && config.MobileUnencrypted(server) && (approvedServer == "" || approvedServer != s.Server) {
		return profile.Profile{}, config.Preset{}, errors.New("unencrypted connection requires confirmation")
	}
	return server, preset, err
}
