package engine

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/subfetch"
)

// groupRecord is a group as stored. The fields after Servers are a subscription's.
type groupRecord struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Name is the user's name for it, "" for none; a group of the user's always has one.
	Name    string `json:"name,omitempty"`
	AddedAt int64  `json:"addedAt"`
	Servers int    `json:"servers"`

	URL       string `json:"url,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
	// CheckedAt is the last attempt to update, whether it worked or not.
	CheckedAt int64         `json:"checkedAt,omitempty"`
	Skipped   int           `json:"skipped,omitempty"`
	Info      subfetch.Info `json:"info,omitzero"`
	Error     string        `json:"error,omitempty"`
	ErrorText string        `json:"errorText,omitempty"`
	Settings  GroupSettings `json:"settings,omitzero"`
	// Lost is ["url"] for a link sealed on another computer, which this one cannot open.
	Lost []string `json:"lost,omitempty"`
}

func (r groupRecord) manual() bool { return r.Kind == GroupManual }

func (r groupRecord) view() Group {
	var host string
	if r.URL != "" {
		if parsed, err := url.Parse(r.URL); err == nil {
			host = parsed.Hostname()
		}
	}
	name := cmp.Or(r.Name, r.Info.Title, host)
	detail := r.ErrorText
	if r.Error == ReasonFetchFailed {
		detail = subfetch.SavedError(detail)
	}
	return Group{
		ID:         r.ID,
		Kind:       r.Kind,
		Name:       name,
		Host:       host,
		AddedAt:    r.AddedAt,
		UpdatedAt:  r.UpdatedAt,
		Servers:    r.Servers,
		Skipped:    r.Skipped,
		Upload:     r.Info.Upload,
		Download:   r.Info.Download,
		Total:      r.Info.Total,
		Expire:     r.Info.Expire * 1000,
		WebPageURL: r.Info.WebPageURL,
		SupportURL: r.Info.SupportURL,
		Announce:   r.Info.Announce,
		Error:      r.Error,
		ErrorText:  detail,
		Settings:   r.Settings,
		Need:       r.Lost,
	}
}

// groups lists the stored groups: subscriptions first, each kind in the order it was added.
func groups(tx *profileTx) ([]groupRecord, error) {
	list := []groupRecord{}
	for key := range tx.keys(bucketGroups) {
		var rec groupRecord
		if _, err := getJSON(tx, bucketGroups, key, &rec); err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	slices.SortStableFunc(list, func(a, b groupRecord) int {
		return cmp.Or(cmp.Compare(boolRank(a.manual()), boolRank(b.manual())), cmp.Compare(a.AddedAt, b.AddedAt))
	})
	return list, nil
}

func (e *Engine) groups() (list []groupRecord, err error) {
	err = e.db.View(func(tx *profileTx) error {
		list, err = groups(tx)
		return err
	})
	return list, err
}

func (e *Engine) group(id string) (rec groupRecord, found bool, err error) {
	err = e.db.View(func(tx *profileTx) error {
		found, err = getJSON(tx, bucketGroups, []byte(id), &rec)
		return err
	})
	return rec, found, err
}

func groupNotFound(id string) error {
	return jsonrpc.Failed(ReasonNotFound, "there is no group %q", id)
}

// Groups lists the subscriptions, then the user's groups.
func (e *Engine) Groups() ([]Group, error) {
	list, err := e.groups()
	if err != nil {
		return nil, err
	}
	views := make([]Group, len(list))
	for i, rec := range list {
		views[i] = rec.view()
	}
	return views, nil
}

// The writer holds writeMu until views of the committed catalog are published.
// A review includes duplicate counts across all groups, even for one import.
func (e *Engine) catalogChanged(ids ...string) {
	e.catalogRevision.Add(1)
	if list, err := e.Groups(); err == nil {
		e.notify(EventGroupsChanged, list)
	}
	for _, id := range ids {
		e.notify(EventServersChanged, ServersChanged{GroupID: id})
	}
}

// storeGroup writes the group and, unless servers is nil, its servers, which it counts.
func storeGroup(tx *profileTx, rec *groupRecord, servers []serverRecord) error {
	if servers != nil {
		rec.Servers = len(servers)
		if err := putJSON(tx, bucketServers, []byte(rec.ID), servers); err != nil {
			return err
		}
	}
	return putJSON(tx, bucketGroups, []byte(rec.ID), rec)
}

func (e *Engine) storeGroup(rec groupRecord, servers []serverRecord) error {
	return e.db.Update(func(tx *profileTx) error { return storeGroup(tx, &rec, servers) })
}

// AddedAt orders groups of the same kind even if the clock stalls or moves back.
// Refresh scheduling uses the unadjusted UpdatedAt and CheckedAt timestamps.
func nextGroupAddedAt(list []groupRecord, kind string, now int64) int64 {
	for _, group := range list {
		if group.Kind == kind {
			now = max(now, group.AddedAt+1)
		}
	}
	return now
}

func (e *Engine) newManualGroup(name string, list []groupRecord) (groupRecord, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return groupRecord{}, jsonrpc.Failed(ReasonInvalidValue, "a group needs a name")
	}
	addedAt := nextGroupAddedAt(list, GroupManual, e.now().UnixMilli())
	return groupRecord{ID: newID(), Kind: GroupManual, Name: name, AddedAt: addedAt}, nil
}

// AddGroup creates a group of the user's, empty.
func (e *Engine) AddGroup(req AddGroup) (Group, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	var rec groupRecord
	if err := e.db.Update(func(tx *profileTx) error {
		list, err := groups(tx)
		if err != nil {
			return err
		}
		rec, err = e.newManualGroup(req.Name, list)
		if err != nil {
			return err
		}
		return storeGroup(tx, &rec, []serverRecord{})
	}); err != nil {
		return Group{}, err
	}
	e.catalogChanged()
	return rec.view(), nil
}

func (r *groupRecord) rename(name string) error {
	name = strings.TrimSpace(name)
	if name == "" && r.manual() {
		return jsonrpc.Failed(ReasonInvalidValue, "a group needs a name")
	}
	r.Name = name
	return nil
}

// RenameGroup gives a group the user's name; an empty one takes a subscription back to the provider's title.
func (e *Engine) RenameGroup(req RenameGroup) (Group, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	var rec groupRecord
	var found bool
	err := e.db.Update(func(tx *profileTx) error {
		var err error
		if found, err = getJSON(tx, bucketGroups, []byte(req.ID), &rec); err != nil || !found {
			return err
		}
		if err = rec.rename(req.Name); err != nil {
			return err
		}
		return putJSON(tx, bucketGroups, []byte(req.ID), rec)
	})
	if err != nil {
		return Group{}, err
	}
	if !found {
		return Group{}, groupNotFound(req.ID)
	}
	e.catalogChanged()
	return rec.view(), nil
}

// RemoveGroup removes the group, its servers and any obsolete choice together.
func (e *Engine) RemoveGroup(id string) error {
	return e.changeServers(func(store *serverStore) error { return store.removeGroup(id) })
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}
