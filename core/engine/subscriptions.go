package engine

import (
	"context"
	"errors"
	"log"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/subfetch"
	"PorosCore/profile"
)

// updateFailure is an update that did not work, with the reason the interface translates.
type updateFailure struct {
	reason string
	text   string
}

func (f *updateFailure) Error() string { return f.text }

func (f *updateFailure) rpc() error { return jsonrpc.Failed(f.reason, "%s", f.text) }

// AddSubscription downloads the subscription and stores it with its servers; one that does not download, or holds
// no server Poros can run, is not added.
func (e *Engine) AddSubscription(ctx context.Context, req AddSubscription) (SubscriptionUpdate, error) {
	generation := e.profileGeneration.Load()
	link := strings.TrimSpace(req.URL)
	if err := checkSubscriptionURL(link); err != nil {
		return SubscriptionUpdate{}, err
	}
	if _, err := e.checkNewSubscription(link); err != nil {
		return SubscriptionUpdate{}, err
	}
	doc, info, failure := e.download(ctx, groupRecord{Kind: GroupSubscription, URL: link})
	if failure != nil {
		return SubscriptionUpdate{}, failure.rpc()
	}

	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return SubscriptionUpdate{}, err
	}
	if generation != e.profileGeneration.Load() {
		return SubscriptionUpdate{}, subscriptionChanged()
	}
	// The same link may have been added while this one downloaded.
	addedAt, err := e.checkNewSubscription(link)
	if err != nil {
		return SubscriptionUpdate{}, err
	}
	rec := groupRecord{ID: newID(), Kind: GroupSubscription, URL: link, Name: strings.TrimSpace(req.Name), AddedAt: addedAt}
	servers, update := e.applySubscription(&rec, doc, info, nil, e.now().UnixMilli())
	if err := e.addSubscriptionGroup(ctx, rec, servers, req.SelectIfEmpty); err != nil {
		return SubscriptionUpdate{}, err
	}
	return update, nil
}

// The caller holds writeMu. A selection made during the download takes precedence.
func (e *Engine) addSubscriptionGroup(ctx context.Context, rec groupRecord, servers []serverRecord, selectIfEmpty bool) error {
	var before, after Settings
	err := e.db.Update(func(tx *profileTx) error {
		if err := storeGroup(tx, &rec, servers); err != nil {
			return err
		}
		if selectIfEmpty && len(servers) != 0 {
			var err error
			if before, err = readSettings(tx); err != nil {
				return err
			}
			after = before
			if before.Server == "" {
				after.Server = servers[0].ID
				if err := storeSelection(tx, before, after); err != nil {
					return err
				}
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return err
	}
	e.catalogChanged(rec.ID)
	if before.Server != after.Server {
		e.settingsChanged(before, after)
	}
	return nil
}

func validHTTPURL(link string) bool {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n > 0
	}
	return true
}

// checkSubscriptionURL takes an http or https link; a link to one server is told apart, as the simple mode adds
// none by hand.
func checkSubscriptionURL(link string) error {
	lower := strings.ToLower(link)
	if validHTTPURL(link) {
		return nil
	}
	if strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:") {
		return jsonrpc.Failed(ReasonInvalidURL, "the subscription needs a valid HTTP or HTTPS address")
	}
	if strings.HasPrefix(lower, "poros://add/") || strings.HasPrefix(lower, "throne://add/") {
		return jsonrpc.Failed(ReasonSingleServer, "this is a link to one server, not a subscription")
	}
	if _, err := profile.ParseLink(link); !errors.Is(err, profile.ErrNotLink) {
		return jsonrpc.Failed(ReasonSingleServer, "this is a link to one server, not a subscription")
	}
	return jsonrpc.Failed(ReasonInvalidURL, "a subscription link starts with http:// or https://")
}

func subscriptionID(list []groupRecord, link string) string {
	for _, r := range list {
		if r.Kind == GroupSubscription && r.URL == link {
			return r.ID
		}
	}
	return ""
}

// AddedAt orders subscriptions even when two downloads finish in the same millisecond.
// UpdatedAt and CheckedAt still use the wall clock for refresh scheduling.
func (e *Engine) checkNewSubscription(link string) (int64, error) {
	list, err := e.groups()
	if err != nil {
		return 0, err
	}
	if subscriptionID(list, link) != "" {
		return 0, jsonrpc.Failed(ReasonDuplicate, "this subscription is already added")
	}
	addedAt := e.now().UnixMilli()
	for _, r := range list {
		if r.Kind == GroupSubscription {
			addedAt = max(addedAt, r.AddedAt+1)
		}
	}
	return addedAt, nil
}

// download fetches and reads a subscription as its group asks. Its errors leave out the URL, which carries the
// user's token.
func (e *Engine) download(ctx context.Context, rec groupRecord) (profile.Document, subfetch.Info, *updateFailure) {
	if len(rec.Lost) > 0 {
		return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonSecretsLost, "the link of the subscription was saved on another computer, and it cannot be read here"}
	}
	settings, err := e.Settings()
	if err != nil {
		return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonFetchFailed, "could not read subscription settings"}
	}
	request := e.requestOf(rec, settings)
	base, done := e.fetchClient()
	defer done()
	client := request.client(base)
	if client != base {
		defer client.CloseIdleConnections()
	}
	result, err := subfetch.Fetch(ctx, client, rec.URL, request.userAgent, request.device)
	if err != nil {
		switch {
		case errors.Is(err, subfetch.ErrDeviceRequired):
			return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonDeviceRequired, err.Error()}
		case errors.Is(err, subfetch.ErrDeviceLimit):
			return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonDeviceLimit, err.Error()}
		case errors.Is(err, subfetch.ErrDeviceBlocked):
			return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonDeviceBlocked, err.Error()}
		case errors.Is(err, subfetch.ErrEmpty):
			return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonNoServers, err.Error()}
		}
		return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonFetchFailed, err.Error()}
	}
	doc, err := profile.ParseDocument(result.Body)
	if err != nil {
		return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonInvalidSubscription, err.Error()}
	}
	doc.Profiles = afterDownload(rec.Settings, doc.Profiles)
	if len(doc.Profiles) == 0 {
		text := "the subscription holds no servers"
		if doc.SkippedCount > 0 {
			text = "none of the servers in the subscription can run in Poros"
		}
		return profile.Document{}, subfetch.Info{}, &updateFailure{ReasonNoServers, text}
	}
	return doc, result.Info, nil
}

// applySubscription takes a downloaded subscription into the record and returns the servers to store and what changed.
func (e *Engine) applySubscription(r *groupRecord, doc profile.Document, info subfetch.Info, old []serverRecord, now int64) ([]serverRecord, SubscriptionUpdate) {
	servers, update := e.reconcile(r.Settings, old, doc.Profiles)
	r.Info = info
	r.UpdatedAt, r.CheckedAt = now, now
	r.Servers, r.Skipped = len(servers), doc.SkippedCount
	r.Error, r.ErrorText = "", ""
	update.Skips = skipReasons(doc.Skipped)
	update.Group = r.view()
	return servers, update
}

// subscription is the stored subscription id; a group of the user's is none.
func (e *Engine) subscription(id string) (groupRecord, error) {
	rec, found, err := e.group(id)
	switch {
	case err != nil:
		return rec, err
	case !found:
		return rec, groupNotFound(id)
	case rec.manual():
		return rec, jsonrpc.Failed(ReasonInvalidValue, "the group %q is no subscription", id)
	}
	return rec, nil
}

func (e *Engine) revealSubscription(p ByID) (SubscriptionLink, error) {
	rec, err := e.subscription(p.ID)
	if err != nil {
		return SubscriptionLink{}, err
	}
	if len(rec.Lost) != 0 || rec.URL == "" {
		return SubscriptionLink{}, jsonrpc.Failed(ReasonSecretsLost, "the subscription link is unavailable")
	}
	return SubscriptionLink{URL: rec.URL}, nil
}

// Only downloads for the same subscription wait for one another. Closing the
// slot wakes queued requests without retaining locks for deleted groups.
func (e *Engine) acquireUpdate(ctx context.Context, id string) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e.updatingMu.Lock()
		done := e.updating[id]
		if done == nil {
			done = make(chan struct{})
			e.updating[id] = done
			e.updatingMu.Unlock()
			return func() {
				e.updatingMu.Lock()
				delete(e.updating, id)
				close(done)
				e.updatingMu.Unlock()
			}, nil
		}
		e.updatingMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-done:
		}
	}
}

// UpdateSubscription downloads the subscription again. A failed update keeps the servers and records why.
func (e *Engine) UpdateSubscription(ctx context.Context, id string) (SubscriptionUpdate, error) {
	return e.updateSubscription(ctx, id, false)
}

func (e *Engine) updateSubscription(ctx context.Context, id string, scheduled bool) (SubscriptionUpdate, error) {
	generation := e.profileGeneration.Load()
	release, err := e.acquireUpdate(ctx, id)
	if err != nil {
		return SubscriptionUpdate{}, err
	}
	defer release()
	if generation != e.profileGeneration.Load() {
		return SubscriptionUpdate{}, subscriptionChanged()
	}
	rec, err := e.subscription(id)
	if err != nil {
		return SubscriptionUpdate{}, err
	}
	if scheduled {
		// A manual update or a change to the schedule may have won the lock.
		settings, err := e.Settings()
		if err != nil {
			return SubscriptionUpdate{}, err
		}
		if !updateIsDue(rec, settings, e.now()) {
			return SubscriptionUpdate{}, nil
		}
	}
	doc, info, failure := e.download(ctx, rec)
	if err := ctx.Err(); err != nil {
		return SubscriptionUpdate{}, err
	}
	return e.commitSubscription(ctx, generation, rec, doc, info, failure)
}

func subscriptionChanged() error {
	return jsonrpc.Failed(ReasonSubscriptionChanged, "the subscription changed while it was being updated")
}

// An edit made during the download can invalidate its result. A new display
// name is independent of the download and belongs to the current record.
func (e *Engine) commitSubscription(ctx context.Context, generation uint64, requested groupRecord, doc profile.Document, info subfetch.Info, failure *updateFailure) (SubscriptionUpdate, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return SubscriptionUpdate{}, err
	}
	if generation != e.profileGeneration.Load() {
		return SubscriptionUpdate{}, subscriptionChanged()
	}
	id := requested.ID
	rec, err := e.subscription(id)
	if err != nil {
		return SubscriptionUpdate{}, err
	}
	if rec.URL != requested.URL || rec.Settings != requested.Settings || !slices.Equal(rec.Lost, requested.Lost) {
		return SubscriptionUpdate{}, subscriptionChanged()
	}
	now := e.now().UnixMilli()
	if failure != nil {
		rec.CheckedAt, rec.Error, rec.ErrorText = now, failure.reason, failure.text
		if err = e.storeGroup(rec, nil); err != nil {
			return SubscriptionUpdate{}, err
		}
		log.Printf("subscription %s: the update failed (%s)", rec.ID, failure.reason)
		e.catalogChanged()
		return SubscriptionUpdate{}, failure.rpc()
	}

	var servers []serverRecord
	var update SubscriptionUpdate
	if err := e.changeServersLocked(func(store *serverStore) error {
		g := store.groupIndex(id)
		if g < 0 {
			return groupNotFound(id)
		}
		old := store.servers[id]
		servers, update = e.applySubscription(&store.groups[g], doc, info, old, now)
		store.servers[id], store.changed[id] = servers, true
		store.edited = changedServerIDs(old, servers)
		return ctx.Err()
	}); err != nil {
		return SubscriptionUpdate{}, err
	}
	if rec.Settings.Test {
		// The test runs on its own: it reports through servers.tested, and what it decides lands when it ends.
		if _, err := e.testServers(ServersQuery{GroupID: id}, func(ctx context.Context, results map[string]int) {
			e.afterTest(ctx, id, servers, results)
		}); err != nil {
			log.Printf("subscription %s: the test after the update did not start: %v", id, err)
		}
	}
	return update, nil
}

// maxSkipGroups bounds the reasons an update reports; the items beyond still count in Group.Skipped.
const maxSkipGroups = 20

// skipReasons groups skipped items by reason, in the order the reasons first came.
func skipReasons(skipped []profile.Skipped) []SkipReason {
	reasons := []SkipReason{}
	for _, item := range skipped {
		i := slices.IndexFunc(reasons, func(r SkipReason) bool { return r.Reason == item.Reason })
		if i < 0 {
			if len(reasons) == maxSkipGroups {
				continue
			}
			reasons = append(reasons, SkipReason{Reason: item.Reason, Unsupported: item.Unsupported, Names: []string{}})
			i = len(reasons) - 1
		}
		reasons[i].Count++
		if item.Name != "" && len(reasons[i].Names) < 3 {
			reasons[i].Names = append(reasons[i].Names, item.Name)
		}
	}
	return reasons
}
