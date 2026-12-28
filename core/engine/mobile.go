package engine

import (
	"errors"
	"net/http"
	"slices"

	"github.com/sagernet/bbolt"

	"PorosCore/config"
	"PorosCore/internal/jsonrpc"
	"PorosCore/profile"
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

func mobileGroupCompatible(g GroupSettings) bool {
	return g.FrontProxy == "" && g.LandingProxy == "" && g.ServerAddress == ""
}

func mobileServerCompatible(r serverRecord, g GroupSettings) bool {
	return len(r.Lost) == 0 && mobileGroupCompatible(g) && config.MobileSupported(r.Profile)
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

func (e *Engine) MobileLibrary() (lib MobileLibrary, err error) {
	err = e.db.View(func(tx *bbolt.Tx) error {
		lib, err = e.mobileLibrary(tx)
		return err
	})
	return lib, err
}

func (e *Engine) mobileLibrary(tx *bbolt.Tx) (MobileLibrary, error) {
	lib := MobileLibrary{Groups: []MobileGroup{}, Servers: []MobileServer{}}
	settings, err := readSettings(tx)
	if err != nil {
		return lib, err
	}
	lib.Server, lib.Preset = settings.Server, settings.Preset
	lib.Presets, err = e.presetsTx(tx)
	if err != nil {
		return lib, err
	}
	list, err := groups(tx)
	if err != nil {
		return lib, err
	}
	for _, record := range list {
		g := record.view()
		lib.Groups = append(lib.Groups, MobileGroup{g.ID, g.Name, g.Kind, int64(g.Upload + g.Download), int64(g.Total), g.Expire})
		var rows []serverRecord
		if _, err := getJSON(tx, bucketServers, []byte(g.ID), &rows); err != nil {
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
			preset, found, err := e.presetTx(tx, view.ID)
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
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	var before, after Settings
	err := e.db.Update(func(tx *bbolt.Tx) error {
		var err error
		before, err = readSettings(tx)
		if err != nil {
			return err
		}
		after = before
		if server != "" {
			if _, err := mobileProfile(tx, server); err != nil {
				return err
			}
			after.Server = server
		}
		if preset != "" {
			if _, found, err := e.presetTx(tx, preset); err != nil || !found {
				return jsonrpc.Failed("incompatible", "invalid preset")
			}
			after.Preset = preset
		}
		if err := e.validateSettingsTx(tx, after); err != nil {
			return err
		}
		return storeSelection(tx, before, after)
	})
	if err == nil && before != after {
		e.settingsChanged(before, after)
	}
	return err
}

func (e *Engine) MobileProfile(id string) (p profile.Profile, err error) {
	err = e.db.View(func(tx *bbolt.Tx) error {
		p, err = mobileProfile(tx, id)
		return err
	})
	return p, err
}

func mobileProfile(tx *bbolt.Tx, id string) (profile.Profile, error) {
	place, err := findServer(tx, id)
	if err != nil {
		return profile.Profile{}, err
	}
	if !place.found() {
		return profile.Profile{}, serverNotFound(id)
	}
	row := place.servers[place.index]
	if !mobileServerCompatible(row, place.group.Settings) {
		return profile.Profile{}, jsonrpc.Failed("incompatible", "unsupported profile")
	}
	return row.Profile, nil
}

func (e *Engine) MobileConnection(approvedServer string) (p profile.Profile, route config.Preset, err error) {
	err = e.db.View(func(tx *bbolt.Tx) error {
		p, route, err = e.mobileConnection(tx, approvedServer)
		return err
	})
	return p, route, err
}

func (e *Engine) mobileConnection(tx *bbolt.Tx, approvedServer string) (profile.Profile, config.Preset, error) {
	s, err := readSettings(tx)
	if err != nil {
		return profile.Profile{}, config.Preset{}, err
	}
	preset, found, err := e.presetTx(tx, s.Preset)
	if err != nil || !found {
		return profile.Profile{}, config.Preset{}, errors.New("missing preset")
	}
	server, err := mobileProfile(tx, s.Server)
	if err == nil && config.MobileTCPOnly(server) && config.MobileUDPDNS(preset) {
		return profile.Profile{}, config.Preset{}, errors.New("incompatible DNS transport")
	}
	if err == nil && config.MobileUnencrypted(server) && (approvedServer == "" || approvedServer != s.Server) {
		return profile.Profile{}, config.Preset{}, errors.New("unencrypted connection requires confirmation")
	}
	return server, preset, err
}
