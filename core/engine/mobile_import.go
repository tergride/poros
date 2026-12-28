package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/jsonrpc"
	"PorosCore/profile"
)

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

func previewExpired() error {
	return jsonrpc.Failed("preview_expired", "the catalog changed after the import was reviewed")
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
	revision := e.catalogRevision.Load()
	known := map[string]bool{}
	if err := e.db.View(func(tx *bbolt.Tx) error {
		list, err := groups(tx)
		if err != nil {
			return err
		}
		for _, g := range list {
			if kind == "update" && g.ID == id {
				continue
			}
			var rows []serverRecord
			if _, err := getJSON(tx, bucketServers, []byte(g.ID), &rows); err != nil {
				return err
			}
			for _, s := range rows {
				known[contentKey(s.Profile)] = true
			}
		}
		return nil
	}); err != nil {
		return nil, err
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
			_, err := e.restoreFile(file, parts, &revision)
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
				release, err := e.acquireUpdate(ctx, id)
				if err != nil {
					return nil, err
				}
				defer release()
				if revision != e.catalogRevision.Load() {
					return nil, previewExpired()
				}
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
				if err := e.checkNewSubscription(text); err != nil {
					return nil, err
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
		p.apply = func(bool) error { return e.commitMobileGroup(rec, rows, revision) }
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if revision != e.catalogRevision.Load() {
		return nil, previewExpired()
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

func (e *Engine) commitMobileGroup(g groupRecord, rows []serverRecord, revision uint64) error {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	if revision != e.catalogRevision.Load() {
		return previewExpired()
	}
	var previous, settings Settings
	err := e.db.Update(func(tx *bbolt.Tx) error {
		var err error
		previous, err = readSettings(tx)
		if err != nil {
			return err
		}
		if err := storeGroup(tx, &g, rows); err != nil {
			return err
		}
		settings = previous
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
		return storeSelection(tx, previous, settings)
	})
	if err != nil {
		return err
	}
	e.catalogChanged(g.ID)
	if previous.Server != settings.Server {
		e.settingsChanged(previous, settings)
	}
	return nil
}
