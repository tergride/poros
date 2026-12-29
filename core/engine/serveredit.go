package engine

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"PorosCore/internal/jsonrpc"
	"PorosCore/profile"
)

// serverPlace is where a server is stored: its group, the group's servers and its index among them, -1 for none.
type serverPlace struct {
	group   groupRecord
	servers []serverRecord
	index   int
}

func (p serverPlace) found() bool { return p.index >= 0 }

// findServer looks for a server in every group.
func findServer(tx *profileTx, id string) (serverPlace, error) {
	list, err := groups(tx)
	if err != nil {
		return serverPlace{index: -1}, err
	}
	for _, group := range list {
		var servers []serverRecord
		if _, err := getJSON(tx, bucketServers, []byte(group.ID), &servers); err != nil {
			return serverPlace{index: -1}, err
		}
		if i := slices.IndexFunc(servers, func(r serverRecord) bool { return r.ID == id }); i >= 0 {
			return serverPlace{group, servers, i}, nil
		}
	}
	return serverPlace{index: -1}, nil
}

func serverNotFound(id string) error {
	return jsonrpc.Failed(ReasonNotFound, "there is no server %q", id)
}

// Server gives a server with its whole profile.
func (e *Engine) Server(req ByID) (ServerProfile, error) {
	var place serverPlace
	err := e.db.View(func(tx *profileTx) error {
		var err error
		place, err = findServer(tx, req.ID)
		return err
	})
	if err != nil {
		return ServerProfile{}, err
	}
	if !place.found() {
		return ServerProfile{}, serverNotFound(req.ID)
	}
	r := place.servers[place.index]
	return ServerProfile{Server: e.serverView(r, place.group.ID), Profile: r.Profile}, nil
}

// AddServers adds the servers of a text to a group of the user's, or to a new one.
func (e *Engine) AddServers(req AddServers) (ServersAdded, error) {
	text := strings.TrimSpace(req.Text)
	if isSubscriptionURL(text) {
		return ServersAdded{}, jsonrpc.Failed(ReasonSubscriptionURL, "this is a subscription's link: add it as a subscription")
	}
	doc, err := profile.ParseDocument([]byte(text))
	if err != nil {
		return ServersAdded{}, jsonrpc.Failed(ReasonNoServers, "%s", err.Error())
	}
	// An .ovpn that keeps its keys in files of their own goes to the editor, where the user chooses them.
	if doc.Format == profile.FormatOpenVPN && len(doc.Profiles) == 0 {
		if p, files, err := profile.ReadOpenVPNConfig([]byte(text)); err == nil && files.Any() {
			return ServersAdded{IDs: []string{}, Skips: []SkipReason{}, Draft: &p}, nil
		}
	}
	if len(doc.Profiles) == 0 {
		message := "the text holds no servers"
		if doc.SkippedCount > 0 {
			message = "none of the servers in the text can run in Poros"
		}
		return ServersAdded{}, jsonrpc.Failed(ReasonNoServers, "%s", message)
	}
	if req.GroupID != "" {
		// servers.add has always given the existing group precedence.
		req.NewGroup = ""
	}
	added := ServersAdded{IDs: []string{}, Skips: skipReasons(doc.Skipped)}
	err = e.changeServers(func(s *serverStore) error {
		g, err := e.manualTarget(s, req.GroupID, req.NewGroup)
		if err != nil {
			return err
		}
		id := s.groups[g].ID
		for _, p := range doc.Profiles {
			r := serverRecord{ID: newID(), Profile: p}
			s.servers[id] = append(s.servers[id], r)
			added.IDs = append(added.IDs, r.ID)
		}
		s.changed[id] = true
		s.groups[g].Servers = len(s.servers[id])
		added.Group = s.groups[g].view()
		return nil
	})
	if err != nil {
		return ServersAdded{}, err
	}
	return added, nil
}

// isSubscriptionURL is an http or https address without a port or a login: a subscription, not an HTTP proxy.
func isSubscriptionURL(text string) bool {
	if strings.ContainsAny(text, " \t\r\n") {
		return false
	}
	parsed, err := url.Parse(text)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" &&
		parsed.Port() == "" && parsed.User == nil
}

// SaveServer stores a changed server, or a new one in a group of the user's, once its profile is valid.
func (e *Engine) SaveServer(req SaveServer) (Server, error) {
	if req.ID != "" && req.NewGroup != "" {
		return Server{}, jsonrpc.Failed(ReasonInvalidValue, "a server update cannot create a group")
	}
	if err := req.Profile.Validate(); err != nil {
		reason := ReasonInvalidValue
		if errors.Is(err, profile.ErrUnsupported) {
			reason = ReasonServerUnsupported
		}
		return Server{}, jsonrpc.Failed(reason, "%s", err.Error())
	}
	if err := checkCustom(req.Profile); err != nil {
		return Server{}, err
	}
	var saved serverRecord
	var groupID string
	err := e.changeServers(func(s *serverStore) error {
		if err := checkChain(s, req.ID, req.Profile); err != nil {
			return err
		}
		r := serverRecord{ID: req.ID, Profile: req.Profile}
		if req.ID != "" {
			g, i := s.locate(req.ID)
			if g < 0 {
				return serverNotFound(req.ID)
			}
			groupID = s.groups[g].ID
			// A secret lost on another computer stays lost until the user types it in.
			old := s.servers[groupID][i]
			r.Lost = stillLost(r.Profile, old.Lost)
			if !old.sameConnection(r) {
				s.edited[r.ID] = true
			}
			s.servers[groupID][i] = r
		} else {
			g, err := e.manualTarget(s, req.GroupID, req.NewGroup)
			if err != nil {
				return err
			}
			groupID, r.ID = s.groups[g].ID, newID()
			s.servers[groupID] = append(s.servers[groupID], r)
		}
		s.changed[groupID] = true
		saved = r
		return nil
	})
	if err != nil {
		return Server{}, err
	}
	return e.serverView(saved, groupID), nil
}

// RemoveServers removes servers from any group; a subscription brings its own back with its next update.
func (e *Engine) RemoveServers(req ServerIDs) error {
	return e.changeServers(func(s *serverStore) error {
		for _, id := range req.IDs {
			g, i := s.locate(id)
			if g < 0 {
				continue
			}
			groupID := s.groups[g].ID
			s.servers[groupID] = slices.Delete(s.servers[groupID], i, i+1)
			s.edited[id] = true
			s.changed[groupID] = true
		}
		return nil
	})
}

// CloneServers puts a copy of each server right after it, in its own group.
func (e *Engine) CloneServers(req ServerIDs) (ServerIDs, error) {
	copies := ServerIDs{IDs: []string{}}
	err := e.changeServers(func(s *serverStore) error {
		for _, id := range req.IDs {
			g, i := s.locate(id)
			if g < 0 {
				return serverNotFound(id)
			}
			groupID := s.groups[g].ID
			clone := s.servers[groupID][i]
			clone.ID, clone.Lost = newID(), slices.Clone(clone.Lost)
			s.servers[groupID] = slices.Insert(s.servers[groupID], i+1, clone)
			s.changed[groupID] = true
			copies.IDs = append(copies.IDs, clone.ID)
		}
		return nil
	})
	return copies, err
}

// MoveServers moves servers to the end of a group of the user's; those of a subscription are copied there.
func (e *Engine) MoveServers(req MoveServers) (ServerIDs, error) {
	if req.NewGroup != "" && len(req.IDs) == 0 {
		return ServerIDs{}, jsonrpc.Failed(ReasonInvalidValue, "choose servers for the new group")
	}
	moved := ServerIDs{IDs: []string{}}
	err := e.changeServers(func(s *serverStore) error {
		target, err := e.manualTarget(s, req.GroupID, req.NewGroup)
		if err != nil {
			return err
		}
		targetID := s.groups[target].ID
		for _, id := range req.IDs {
			g, i := s.locate(id)
			if g < 0 {
				return serverNotFound(id)
			}
			sourceID := s.groups[g].ID
			r := s.servers[sourceID][i]
			switch {
			case sourceID == targetID:
			case s.groups[g].manual():
				gs := s.groups[target].Settings
				if gs.FrontProxy == id || gs.LandingProxy == id {
					return jsonrpc.Failed(ReasonInvalidValue, "a front or landing proxy is a server of another group")
				}
				if !sameGroupRoute(s.groups[g].Settings, gs) {
					s.edited[id] = true
				}
				s.servers[sourceID] = slices.Delete(s.servers[sourceID], i, i+1)
				s.servers[targetID] = append(s.servers[targetID], r)
				s.changed[sourceID], s.changed[targetID] = true, true
			default:
				r.ID = newID()
				s.servers[targetID] = append(s.servers[targetID], r)
				s.changed[targetID] = true
			}
			moved.IDs = append(moved.IDs, r.ID)
		}
		return nil
	})
	if err != nil {
		return ServerIDs{}, err
	}
	return moved, nil
}
