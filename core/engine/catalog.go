package engine

import (
	"maps"
	"slices"

	"PorosCore/internal/jsonrpc"
)

// serverStore is every group with its servers, read in one transaction so that several of them change at once.
type serverStore struct {
	groups  []groupRecord
	servers map[string][]serverRecord
	changed map[string]bool
	edited  map[string]bool
	removed []string
}

func loadServers(tx *profileTx) (*serverStore, error) {
	list, err := groups(tx)
	if err != nil {
		return nil, err
	}
	store := &serverStore{groups: list, servers: map[string][]serverRecord{}, changed: map[string]bool{}, edited: map[string]bool{}}
	for _, group := range list {
		var servers []serverRecord
		if _, err := getJSON(tx, bucketServers, []byte(group.ID), &servers); err != nil {
			return nil, err
		}
		store.servers[group.ID] = servers
	}
	return store, nil
}

// locate finds a server: the index of its group and its own index in that group, or -1 and -1.
func (s *serverStore) locate(id string) (int, int) {
	for g, group := range s.groups {
		if i := slices.IndexFunc(s.servers[group.ID], func(r serverRecord) bool { return r.ID == id }); i >= 0 {
			return g, i
		}
	}
	return -1, -1
}

// A new destination belongs to this edit. save writes it only with its servers.
func (e *Engine) manualTarget(s *serverStore, id, name string) (int, error) {
	if id == "" {
		group, err := e.newManualGroup(name, s.groups)
		if err != nil {
			return -1, err
		}
		s.groups = append(s.groups, group)
		return len(s.groups) - 1, nil
	}
	if name != "" {
		return -1, jsonrpc.Failed(ReasonInvalidValue, "choose one destination group")
	}
	g := s.groupIndex(id)
	switch {
	case g < 0:
		return -1, groupNotFound(id)
	case !s.groups[g].manual():
		return -1, jsonrpc.Failed(ReasonNotManual, "servers go only to a group of the user's, and %q is a subscription", id)
	}
	return g, nil
}

// changedIDs are the groups whose servers changed, in the order of the groups.
func (s *serverStore) changedIDs() []string {
	ids := slices.Clone(s.removed)
	for _, group := range s.groups {
		if s.changed[group.ID] {
			ids = append(ids, group.ID)
		}
	}
	return ids
}

func (s *serverStore) save(tx *profileTx) error {
	for _, id := range s.removed {
		if err := tx.remove(bucketServers, []byte(id)); err != nil {
			return err
		}
		if err := tx.remove(bucketGroups, []byte(id)); err != nil {
			return err
		}
	}
	for i := range s.groups {
		if group := &s.groups[i]; s.changed[group.ID] {
			if err := storeGroup(tx, group, s.servers[group.ID]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *serverStore) groupIndex(id string) int {
	return slices.IndexFunc(s.groups, func(r groupRecord) bool { return r.ID == id })
}

func (s *serverStore) removeGroup(id string) error {
	g := s.groupIndex(id)
	if g < 0 {
		return groupNotFound(id)
	}
	for _, r := range s.servers[id] {
		s.edited[r.ID] = true
	}
	s.removed = append(s.removed, id)
	s.groups = slices.Delete(s.groups, g, g+1)
	delete(s.servers, id)
	return nil
}

// An existing choice follows a move. A removed one passes to the first
// server of its former group, then to the first server in catalog order.
func (s *serverStore) nextChoice(server, preferred string) string {
	if server == "" {
		return ""
	}
	if g, _ := s.locate(server); g >= 0 {
		return server
	}
	if rows := s.servers[preferred]; len(rows) != 0 {
		return rows[0].ID
	}
	for _, group := range s.groups {
		if rows := s.servers[group.ID]; len(rows) != 0 {
			return rows[0].ID
		}
	}
	return ""
}

func (e *Engine) changeServers(change func(s *serverStore) error) error {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return e.changeServersLocked(change)
}

// The caller holds writeMu through the notifications. The first catalog
// observer must already see a choice that belongs to the committed servers.
func (e *Engine) changeServersLocked(change func(*serverStore) error) error {
	var store *serverStore
	var before, after Settings
	var changed []string
	err := e.db.Update(func(tx *profileTx) error {
		var err error
		if before, err = readSettings(tx); err != nil {
			return err
		}
		if store, err = loadServers(tx); err != nil {
			return err
		}
		var preferred string
		if g, _ := store.locate(before.Server); g >= 0 {
			preferred = store.groups[g].ID
		}
		if err := change(store); err != nil {
			return err
		}
		changed = store.changedIDs()
		if len(changed) == 0 {
			return nil
		}
		if err := store.save(tx); err != nil {
			return err
		}
		after = before
		after.Server = store.nextChoice(before.Server, preferred)
		return storeSelection(tx, before, after)
	})
	if err != nil || len(changed) == 0 {
		return err
	}
	e.announceServerEdits(store, changed, store.edited)
	if after.Server != before.Server {
		e.settingsChanged(before, after)
	}
	return nil
}

// A chain and a group using an edited server as a proxy were measured through the old hop too.
// Invalidate only after the transaction commits, before the interface asks for the new server views.
func (e *Engine) announceServerEdits(store *serverStore, groups []string, edited map[string]bool) {
	if len(edited) != 0 {
		e.serversEdited(edited)
		affected := maps.Clone(edited)
		for _, group := range store.groups {
			through := edited[group.Settings.FrontProxy] || edited[group.Settings.LandingProxy]
			changed := false
			for _, r := range store.servers[group.ID] {
				if through || r.Profile.Chain != nil && slices.ContainsFunc(r.Profile.Chain.Servers, func(id string) bool { return edited[id] }) {
					affected[r.ID] = true
					changed = true
				}
			}
			if changed && !slices.Contains(groups, group.ID) {
				groups = append(groups, group.ID)
			}
		}
		e.forgetResults(affected, true)
	}
	e.catalogChanged(groups...)
}
