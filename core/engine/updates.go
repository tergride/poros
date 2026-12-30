package engine

import (
	"cmp"
	"context"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"PorosCore/internal/jsonrpc"
)

const (
	updateInterval = 4 * time.Hour
	updaterName    = "updater.exe"
)

type updates struct {
	feedURL     string
	releasesURL string
	wg          sync.WaitGroup
	// A canceled check must finish writing its temporary file before a new one starts.
	worker sync.Mutex

	// mu guards the fields below; events leave under it, in the order of the changes.
	mu     sync.Mutex
	state  UpdateState
	ready  releaseFeed
	cancel context.CancelFunc
	beta   bool
	closed bool
	// lastTry is when a check last started; an automatic one waits updateInterval after it.
	lastTry time.Time
}

// openUpdates finds out whether this build updates itself and reads the install that failed before this start.
func (e *Engine) openUpdates(cfg Config) {
	info, err := os.Lstat(filepath.Join(e.programDir, updaterName))
	e.upd.state = UpdateState{
		Available: versionPattern.MatchString(cfg.Version) && err == nil && info.Mode().IsRegular(),
		Current:   cfg.Version,
		State:     UpdateIdle,
	}
	e.upd.feedURL = cmp.Or(cfg.UpdateFeed, releasesFeed)
	e.upd.releasesURL = cmp.Or(cfg.UpdateReleases, releasesAtom)
	if e.upd.state.Available {
		settings, err := e.Settings()
		if err == nil {
			e.upd.beta = settings.UpdateBeta
			e.loadUpdateCache()
		}
	}
}

func (e *Engine) UpdatesState() UpdateState {
	e.upd.mu.Lock()
	defer e.upd.mu.Unlock()
	return e.upd.state
}

// setUpdates changes the state and announces it; the caller holds upd.mu.
func (e *Engine) setUpdates(change func(*UpdateState)) {
	change(&e.upd.state)
	e.notify(EventUpdatesChanged, e.upd.state)
}

// CheckUpdates looks for a new release at the user's request and answers at once.
func (e *Engine) CheckUpdates() (UpdateState, error) {
	if !e.UpdatesState().Available {
		return UpdateState{}, jsonrpc.Failed(ReasonUpdateUnavailable, "this build does not update itself: it has no version or no updater.exe")
	}
	e.startUpdateCheck(false)
	return e.UpdatesState(), nil
}

// The schedule checks at launch and then updateInterval after the last check.
func (e *Engine) checkUpdatesIfDue() {
	settings, err := e.Settings()
	if err == nil && settings.UpdateCheck {
		e.startUpdateCheck(true)
	}
}

// A different feed must confirm the release before the shell can install it.
func (e *Engine) changeUpdateChannel(beta bool) {
	e.upd.mu.Lock()
	defer e.upd.mu.Unlock()
	if e.upd.closed {
		return
	}
	// Invalidate the offer even in a build without an updater. The ZIP can still be reused.
	e.forgetUpdateFiles(readyFile)
	if !e.upd.state.Available {
		return
	}
	e.upd.beta = beta
	e.upd.lastTry = time.Time{}
	if e.upd.cancel != nil {
		e.upd.cancel()
		e.upd.cancel = nil
	}
	e.upd.ready = releaseFeed{}
	e.setUpdates(func(s *UpdateState) {
		s.State, s.Version, s.Notes = UpdateIdle, "", nil
		s.CheckedAt, s.Error, s.ErrorText = 0, "", ""
	})
}

func (e *Engine) startUpdateCheck(automatic bool) {
	e.upd.mu.Lock()
	defer e.upd.mu.Unlock()
	if e.upd.cancel != nil || e.upd.closed || !e.upd.state.Available || e.upd.state.State == UpdateReady {
		return
	}
	now := e.now()
	if automatic && !e.upd.lastTry.IsZero() && now.Sub(e.upd.lastTry) < updateInterval {
		return
	}
	e.conn.mu.Lock()
	installing := e.conn.installing
	e.conn.mu.Unlock()
	if installing {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.upd.cancel = cancel
	e.upd.lastTry = now
	e.setUpdates(func(s *UpdateState) { s.State, s.Error, s.ErrorText = UpdateChecking, "", "" })
	e.upd.wg.Add(1)
	go func(beta bool, current string) {
		defer e.upd.wg.Done()
		defer cancel()
		e.upd.worker.Lock()
		defer e.upd.worker.Unlock()
		if ctx.Err() == nil {
			e.runUpdateCheck(ctx, beta, current)
		}
	}(e.upd.beta, e.upd.state.Current)
}

func (e *Engine) runUpdateCheck(ctx context.Context, beta bool, current string) {
	feedURL, err := e.feedURL(ctx, beta)
	var feed *releaseFeed
	if err == nil && feedURL != "" {
		feed, err = e.fetchFeed(ctx, feedURL)
	}
	newer := err == nil && feed != nil && offeredVersion(feed.Version, beta) && newerVersion(feed.Version, current)
	if newer {
		err = e.fetchArchive(ctx, *feed, feedURL)
	}
	e.upd.mu.Lock()
	defer e.upd.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	e.upd.cancel = nil
	if err != nil {
		log.Printf("update: %v", err)
	}
	e.setUpdates(func(s *UpdateState) {
		s.State, s.Version = UpdateIdle, ""
		switch {
		case err != nil:
			s.Error, s.ErrorText = ReasonUpdateFailed, err.Error()
		case newer:
			s.setReady(*feed)
			s.CheckedAt = e.now().UnixMilli()
		default:
			s.CheckedAt = e.now().UnixMilli()
		}
	})
	if newer && err == nil {
		e.upd.ready = *feed
		e.writeReady(*feed)
	}
}

// Reject an active connection immediately, including a pending sign-in.
// Reserve idle before waiting for background work that also uses lifecycle.
func (e *Engine) reserveInstall() (err error) {
	e.conn.mu.Lock()
	if err := e.conn.reservationError(); err != nil {
		e.conn.mu.Unlock()
		return err
	}
	if e.conn.state.State != ConnectionIdle {
		e.conn.mu.Unlock()
		return jsonrpc.Failed(ReasonUpdateDisconnect, "stop the connection before installing")
	}
	e.conn.installing = true
	e.conn.mu.Unlock()
	defer func() {
		if err != nil {
			e.cancelInstall()
		}
	}()
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	state := e.ConnectionState()
	if err := e.checkShutdown(state); err != nil {
		return err
	}
	block := e.KillSwitchState()
	if state.State != ConnectionIdle || e.conn.running != nil || block.needsStop() || e.sysProxy.Active() {
		return jsonrpc.Failed(ReasonUpdateDisconnect, "stop the connection before installing")
	}
	return nil
}

func (e *Engine) cancelInstall() {
	e.conn.mu.Lock()
	e.conn.installing = false
	e.conn.mu.Unlock()
}

func (u *updates) matches(choice UpdateChoice) bool {
	return !u.closed && u.state.State == UpdateReady && choice.Version != "" &&
		choice.Version == u.state.Version && choice.Version == u.ready.Version
}

// InstallUpdate verifies the chosen release and gives its archive to the shell.
func (e *Engine) InstallUpdate(choice UpdateChoice) (UpdateInstall, error) {
	e.upd.mu.Lock()
	ready := e.upd.matches(choice)
	beta, sum := e.upd.beta, e.upd.ready.SHA256
	e.upd.mu.Unlock()
	if !ready {
		return UpdateInstall{}, jsonrpc.Failed(ReasonUpdateNotReady, "the selected update is not ready")
	}
	// The connection lifecycle can wait on settings writes, which also change the feed.
	if err := e.reserveInstall(); err != nil {
		return UpdateInstall{}, err
	}
	e.upd.mu.Lock()
	defer e.upd.mu.Unlock()
	if !e.upd.matches(choice) || e.upd.beta != beta || e.upd.ready.SHA256 != sum {
		e.cancelInstall()
		return UpdateInstall{}, jsonrpc.Failed(ReasonUpdateNotReady, "the selected update changed")
	}
	path := filepath.Join(e.updateDir(), e.upd.ready.File)
	err := checkUpdateDir(e.updateDir())
	if err == nil {
		err = archiveIntact(path, e.upd.ready)
	}
	if err != nil {
		e.cancelInstall()
		e.forgetUpdateFiles(readyFile, e.upd.ready.File)
		e.upd.ready = releaseFeed{}
		e.setUpdates(func(s *UpdateState) {
			s.State, s.Version, s.Notes = UpdateIdle, "", nil
			s.Error, s.ErrorText = ReasonUpdateFailed, err.Error()
		})
		// The release is still there to download: the damaged archive comes again at once, not hours later.
		// The check takes upd.mu, which this call holds until it returns.
		go e.startUpdateCheck(false)
		return UpdateInstall{}, jsonrpc.Failed(ReasonUpdateNotReady, "%v", err)
	}
	return UpdateInstall{Archive: path}, nil
}

// closeUpdates stops a check or download in flight.
func (e *Engine) closeUpdates() {
	e.upd.mu.Lock()
	e.upd.closed = true
	if e.upd.cancel != nil {
		e.upd.cancel()
	}
	e.upd.mu.Unlock()
	e.upd.wg.Wait()
}
