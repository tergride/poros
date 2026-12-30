package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// releaseServer stands for GitHub: latest.json of a release and its archive next to it.
type releaseServer struct {
	url       string
	mu        sync.Mutex
	status    int
	version   string
	archive   []byte
	served    []byte
	feeds     atomic.Int32
	downloads atomic.Int32
}

func newReleaseServer(t *testing.T, version string) *releaseServer {
	t.Helper()
	r := &releaseServer{status: http.StatusOK, version: version, archive: []byte("the archive of " + version)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		file := "Poros-" + r.version + "-windows-amd64.zip"
		switch req.URL.Path {
		case "/releases/latest.json":
			r.feeds.Add(1)
			if r.status != http.StatusOK {
				w.WriteHeader(r.status)
				return
			}
			sum := sha256.Sum256(r.archive)
			json.NewEncoder(w).Encode(map[string]any{
				"version": r.version, "file": file, "size": len(r.archive), "sha256": hex.EncodeToString(sum[:]),
				"notes": map[string]string{"ru": "Новое", "en": "New"},
			})
		case "/releases/" + file:
			r.downloads.Add(1)
			body := r.archive
			if r.served != nil {
				body = r.served
			}
			w.Write(body)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(server.Close)
	r.url = server.URL + "/releases/latest.json"
	return r
}

func (r *releaseServer) set(change func(*releaseServer)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(r)
}

// openUpdatesTest opens an engine of version on the feed; withUpdater puts updater.exe next to the program.
func openUpdatesTest(t *testing.T, dir, feed, version string, withUpdater bool) *Engine {
	t.Helper()
	program := tempDir(t)
	if withUpdater {
		if err := os.WriteFile(filepath.Join(program, updaterName), []byte("updater"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e, err := Open(Config{DataDir: dir, Version: version, UpdateFeed: feed, ProgramDir: program})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func waitUpdates(t *testing.T, e *Engine, done func(UpdateState) bool) UpdateState {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		state := e.UpdatesState()
		if done(state) {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("the update check did not settle: %+v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func settled(state UpdateState) bool {
	return state.State == UpdateIdle || state.State == UpdateReady
}

func waitUpdateReservation(t *testing.T, e *Engine, result <-chan error) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		e.conn.mu.Lock()
		reserved := e.conn.installing
		e.conn.mu.Unlock()
		if reserved {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("an idle network check must not look like a connection: %v", err)
		case <-timeout:
			t.Fatal("the idle session was not reserved")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestUpdateReservesIdleDuringBackgroundWork(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	e.conn.lifecycle.Lock()
	unlock := sync.OnceFunc(e.conn.lifecycle.Unlock)
	defer unlock()
	result := make(chan error, 1)
	go func() { result <- e.reserveInstall() }()
	waitUpdateReservation(t, e, result)
	if _, err := e.StartConnection(); reason(err) != ReasonUpdateInstalling {
		t.Fatalf("a connection slipped into the reservation: %v", err)
	}
	unlock()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the update never resumed")
	}
}

func TestUpdateChannelChangeWhileReservingInstall(t *testing.T) {
	stable := newReleaseServer(t, "0.2.0")
	e := openUpdatesTest(t, tempDir(t), stable.url, "0.1.0", true)
	if _, err := e.CheckUpdates(); err != nil {
		t.Fatal(err)
	}
	state := waitUpdates(t, e, settled)
	if state.State != UpdateReady {
		t.Fatalf("no release to install: %+v", state)
	}
	e.conn.lifecycle.Lock()
	unlock := sync.OnceFunc(e.conn.lifecycle.Unlock)
	defer unlock()
	result := make(chan error, 1)
	go func() {
		_, err := e.InstallUpdate(UpdateChoice{Version: state.Version})
		result <- err
	}()
	waitUpdateReservation(t, e, result)
	settings, err := e.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.UpdateBeta = true
	changed := make(chan error, 1)
	go func() {
		_, err := e.SetSettings(settings)
		changed <- err
	}()
	select {
	case err := <-changed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a pending install blocked a settings change")
	}
	unlock()
	select {
	case err := <-result:
		if reason(err) != ReasonUpdateNotReady {
			t.Fatalf("an installation survived a channel change: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stale installation did not finish")
	}
	if err := e.reserveInstall(); err != nil {
		t.Fatalf("the stale installation kept its reservation: %v", err)
	}
	e.cancelInstall()
}

func TestUpdatesDownloadAndInstall(t *testing.T) {
	releases := newReleaseServer(t, "0.1.1")
	dir := tempDir(t)
	e := openUpdatesTest(t, dir, releases.url, "0.1.0", true)
	if state := e.UpdatesState(); !state.Available || state.Current != "0.1.0" || state.State != UpdateIdle {
		t.Fatalf("a build with a version and the updater updates itself: %+v", state)
	}

	if state, err := e.CheckUpdates(); err != nil || state.State != UpdateChecking {
		t.Fatalf("a check answers at once: %+v, %v", state, err)
	}
	state := waitUpdates(t, e, settled)
	if state.State != UpdateReady || state.Version != "0.1.1" || state.CheckedAt == 0 || state.Error != "" {
		t.Fatalf("the newer release is downloaded: %+v", state)
	}
	wantNotes := UpdateNotes{RU: "Новое", EN: "New"}
	if state.Notes == nil || *state.Notes != wantNotes {
		t.Fatalf("the downloaded release's notes: %+v", state.Notes)
	}
	archive := filepath.Join(dir, updateFolder, "Poros-0.1.1-windows-amd64.zip")
	choice := UpdateChoice{Version: state.Version}
	installChosen := e.Handlers()[MethodUpdatesInstall]
	if _, err := installChosen(t.Context(), []byte(`{"version":"0.1.1","archive":"another.zip"}`)); err == nil {
		t.Fatal("the caller was allowed to supply an archive")
	}
	for _, params := range []string{`{"version":"0.1.2"}`, `{}`} {
		if _, err := installChosen(t.Context(), []byte(params)); reason(err) != ReasonUpdateNotReady {
			t.Fatalf("install with a different or missing version %s: %v", params, err)
		}
	}
	if got := e.UpdatesState(); got.State != UpdateReady || got.Version != state.Version {
		t.Fatalf("the requested release changed the ready one: %+v", got)
	}
	for _, connection := range []string{ConnectionStarting, ConnectionRunning, ConnectionStopping} {
		e.conn.mu.Lock()
		e.conn.state.State = connection
		e.conn.mu.Unlock()
		if _, err := e.InstallUpdate(choice); reason(err) != ReasonUpdateDisconnect {
			t.Fatalf("installation while %s: %v", connection, err)
		}
	}
	e.conn.mu.Lock()
	e.conn.state = ConnectionState{State: ConnectionIdle, Error: ReasonStopTimeout}
	e.conn.mu.Unlock()
	if _, err := e.InstallUpdate(choice); reason(err) != ReasonStopTimeout {
		t.Fatalf("installation after a failed stop: %v", err)
	}
	e.conn.mu.Lock()
	e.conn.state = ConnectionState{State: ConnectionIdle}
	e.conn.mu.Unlock()
	e.setGuarding(true, &runningConnection{})
	if _, err := e.InstallUpdate(choice); reason(err) != ReasonUpdateDisconnect {
		t.Fatalf("installation with a held connection: %v", err)
	}
	e.setGuarding(false, nil)
	install, err := e.InstallUpdate(choice)
	if err != nil || install.Archive != archive {
		t.Fatalf("install: %+v, %v", install, err)
	}
	if _, err := e.StartConnection(); reason(err) != ReasonUpdateInstalling {
		t.Fatalf("connection during installation: %v", err)
	}
	if _, err := e.InstallUpdate(choice); reason(err) != ReasonUpdateInstalling {
		t.Fatalf("duplicate installation: %v", err)
	}
	if _, err := e.Handlers()[MethodUpdatesCancelInstall](t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := installChosen(t.Context(), []byte(`{"version":"0.1.1"}`)); err != nil {
		t.Fatalf("could not retry after an updater launch failure: %v", err)
	}
	// A release waiting for its install is not looked for again.
	e.CheckUpdates()
	if releases.feeds.Load() != 1 {
		t.Errorf("the feed was read %d times", releases.feeds.Load())
	}
	e.Close()

	// The next run, a core started again among them, offers the archive that is whole at once, without a check.
	next := openUpdatesTest(t, dir, releases.url, "0.1.0", true)
	if state := next.UpdatesState(); state.State != UpdateReady || state.Version != "0.1.1" || state.Notes == nil || *state.Notes != wantNotes {
		t.Fatalf("the ready release is offered at the start: %+v", state)
	}
	next.CheckUpdates()
	if releases.feeds.Load() != 1 || releases.downloads.Load() != 1 {
		t.Fatalf("the ready release was looked for again: %d feeds, %d downloads", releases.feeds.Load(), releases.downloads.Load())
	}
	// An archive changed after its check is not given to the updater, and the release is downloaded again at once.
	if err := os.WriteFile(archive, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := next.InstallUpdate(choice); reason(err) != ReasonUpdateNotReady {
		t.Fatalf("a changed archive: %v", err)
	}
	if state := waitUpdates(t, next, func(s UpdateState) bool { return s.State == UpdateReady }); state.Error != "" {
		t.Errorf("after a changed archive: %+v", state)
	}
	if releases.downloads.Load() != 2 {
		t.Errorf("the release must come again: %d downloads", releases.downloads.Load())
	}
	next.Close()

	// A release that is no longer newer, or whose archive went, is not offered.
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	if state := openUpdatesTest(t, dir, releases.url, "0.1.0", true).UpdatesState(); state.State != UpdateIdle {
		t.Errorf("an archive that went is no ready release: %+v", state)
	}
	if _, err := os.Stat(filepath.Join(dir, updateFolder, readyFile)); !os.IsNotExist(err) {
		t.Errorf("the note of a ready release that went must go too: %v", err)
	}
}

func TestUpdatesWithNothingNew(t *testing.T) {
	releases := newReleaseServer(t, "0.1.0")
	for _, tc := range []struct {
		name   string
		change func(*releaseServer)
	}{
		{"no release yet", func(r *releaseServer) { r.status = http.StatusNotFound }},
		{"the same version", func(r *releaseServer) { r.status = http.StatusOK }},
		{"an older version", func(r *releaseServer) { r.version = "0.0.9" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			releases.set(tc.change)
			e := openUpdatesTest(t, tempDir(t), releases.url, "0.1.0", true)
			e.CheckUpdates()
			if state := waitUpdates(t, e, settled); state.State != UpdateIdle || state.Version != "" || state.CheckedAt == 0 || state.Error != "" {
				t.Errorf("%+v", state)
			}
		})
	}
	if releases.downloads.Load() != 0 {
		t.Errorf("%d downloads without a newer release", releases.downloads.Load())
	}
}

func TestUpdatesThatFail(t *testing.T) {
	releases := newReleaseServer(t, "0.2.0")
	dir := tempDir(t)
	releases.set(func(r *releaseServer) { r.served = []byte("not the archive the feed describes") })
	e := openUpdatesTest(t, dir, releases.url, "0.1.0", true)
	e.CheckUpdates()
	state := waitUpdates(t, e, settled)
	if state.State != UpdateIdle || state.Error != ReasonUpdateFailed || state.CheckedAt != 0 || state.Notes != nil {
		t.Fatalf("a damaged download: %+v", state)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, updateFolder)); len(entries) != 0 {
		t.Errorf("a damaged download left %v", entries)
	}
	if _, err := e.InstallUpdate(UpdateChoice{Version: "0.2.0"}); reason(err) != ReasonUpdateNotReady {
		t.Errorf("an install with nothing downloaded: %v", err)
	}

	releases.set(func(r *releaseServer) { r.status = http.StatusInternalServerError })
	e.CheckUpdates()
	if state := waitUpdates(t, e, settled); state.Error != ReasonUpdateFailed {
		t.Errorf("a feed that fails: %+v", state)
	}

	for _, tc := range []struct{ version, why string }{{"", "a local build"}, {"dev", "a build without a release version"}} {
		local := openUpdatesTest(t, tempDir(t), releases.url, tc.version, true)
		if _, err := local.CheckUpdates(); reason(err) != ReasonUpdateUnavailable || local.UpdatesState().Available {
			t.Errorf("%s does not update itself: %v", tc.why, err)
		}
	}
	bare := openUpdatesTest(t, tempDir(t), releases.url, "0.1.0", false)
	if _, err := bare.CheckUpdates(); reason(err) != ReasonUpdateUnavailable {
		t.Errorf("a build without updater.exe does not update itself: %v", err)
	}
}

func TestUpdatesAfterAFailedInstall(t *testing.T) {
	releases := newReleaseServer(t, "0.1.1")
	for _, tc := range []struct{ report, reason string }{
		{"busy\ncould not replace PorosCore.exe: the file is in use", InstallBusy},
		{"damaged\nthe archive has no Poros.exe", InstallDamaged},
		{"something else went wrong", InstallFailed},
	} {
		dir := tempDir(t)
		folder := filepath.Join(dir, updateFolder)
		os.MkdirAll(folder, 0o700)
		os.WriteFile(filepath.Join(folder, "Poros-0.1.1-windows-amd64.zip"), []byte("left by the updater"), 0o600)
		os.WriteFile(filepath.Join(folder, installErrorFile), []byte(tc.report), 0o600)

		e := openUpdatesTest(t, dir, releases.url, "0.1.0", true)
		if state := e.UpdatesState(); state.InstallError != tc.reason || state.InstallVersion != "0.1.1" {
			t.Errorf("%q: %+v", tc.report, state)
		}
		if _, err := os.Stat(filepath.Join(folder, installErrorFile)); !os.IsNotExist(err) {
			t.Errorf("the report is told once: %v", err)
		}
		// The same install would fail again: the first automatic check stays quiet.
		e.checkUpdatesIfDue()
		if e.UpdatesState().State != UpdateIdle || releases.feeds.Load() != 0 {
			t.Errorf("an automatic check right after a failed install")
		}
	}
}

func TestUpdatesSchedule(t *testing.T) {
	releases := newReleaseServer(t, "0.1.0")
	e := openUpdatesTest(t, tempDir(t), releases.url, "0.1.0", true)
	now := time.Now()
	e.now = func() time.Time { return now }
	check := func(want int32, why string) {
		t.Helper()
		e.checkUpdatesIfDue()
		waitUpdates(t, e, settled)
		if got := releases.feeds.Load(); got != want {
			t.Fatalf("%s: the feed was read %d times, want %d", why, got, want)
		}
	}
	check(1, "at launch")
	check(1, "right after a check")
	now = now.Add(updateInterval)
	check(2, "after the interval")

	settings, _ := e.Settings()
	settings.UpdateCheck = false
	if _, err := e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	now = now.Add(updateInterval)
	check(2, "with automatic checks off")
}

func TestParseFeed(t *testing.T) {
	good := `{"version":"0.1.1","file":"Poros-0.1.1-windows-amd64.zip","size":100,"sha256":"` + hex.EncodeToString(make([]byte, 32)) + `"}`
	if feed, err := parseFeed([]byte(good)); err != nil || feed.Version != "0.1.1" {
		t.Fatalf("%+v, %v", feed, err)
	}
	for _, notes := range []string{"", `,"notes":{"en":42}`, `,"notes":{"ru":"` + strings.Repeat("x", notesMaxBytes) + `"}`} {
		feed, err := parseFeed([]byte(strings.TrimSuffix(good, "}") + notes + "}"))
		if err != nil {
			t.Fatalf("optional notes prevented an update: %v", err)
		}
		var state UpdateState
		state.setReady(feed)
		if state.State != UpdateReady || state.Notes != nil {
			t.Fatalf("expected a ready release without notes: %+v", state)
		}
	}
	for _, bad := range []string{
		`not json`,
		`{"version":"v0.1.1","file":"Poros-v0.1.1-windows-amd64.zip","size":100,"sha256":"` + hex.EncodeToString(make([]byte, 32)) + `"}`,
		`{"version":"0.1.1","file":"../Poros-0.1.1-windows-amd64.zip","size":100,"sha256":"` + hex.EncodeToString(make([]byte, 32)) + `"}`,
		`{"version":"0.1.1","file":"Poros-0.1.2-windows-amd64.zip","size":100,"sha256":"` + hex.EncodeToString(make([]byte, 32)) + `"}`,
		`{"version":"0.1.1","file":"Poros-0.1.1-windows-amd64.zip","size":0,"sha256":"` + hex.EncodeToString(make([]byte, 32)) + `"}`,
		`{"version":"0.1.1","file":"Poros-0.1.1-windows-amd64.zip","size":100,"sha256":"ABC"}`,
	} {
		if _, err := parseFeed([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, tc := range []struct {
		a, b  string
		newer bool
	}{{"0.1.1", "0.1.0", true}, {"0.10.0", "0.9.9", true}, {"1.0.0", "0.99.99", true}, {"0.1.0", "0.1.0", false}, {"0.1.0", "0.2.0", false}} {
		if newerVersion(tc.a, tc.b) != tc.newer {
			t.Errorf("newerVersion(%s, %s) = %v", tc.a, tc.b, !tc.newer)
		}
	}
}

func TestReleaseChannels(t *testing.T) {
	ordered := []string{"0.13.1", "0.14.0-alpha.1", "0.14.0-alpha.11", "0.14.0-beta.2", "0.14.0-beta.10", "0.14.0", "0.14.1-alpha.1", "0.15.0"}
	for i, a := range ordered {
		for j, b := range ordered {
			if newerVersion(a, b) != (i > j) {
				t.Fatalf("unexpected order of %s and %s", a, b)
			}
		}
	}
	for _, bad := range []string{"0.14.0-alpha.0", "0.14.0-beta", "0.14.0-beta.01", "0.14.0-rc.3", "0.14.00", "0.14.0-beta.2/other"} {
		if versionPattern.MatchString(bad) || newerVersion(bad, "0.1.0") {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, version := range []string{"0.14.0-alpha.1", "0.14.0-beta.1", "0.14.0"} {
		server := newReleaseServer(t, version)
		current := "0.13.1"
		if version == "0.14.0" {
			current = "0.14.0-beta.1"
		}
		e := openUpdatesTest(t, tempDir(t), server.url, current, true)
		if _, err := e.CheckUpdates(); err != nil {
			t.Fatal(err)
		}
		state := waitUpdates(t, e, settled)
		if version == "0.14.0" {
			if state.State != UpdateReady || state.Version != version {
				t.Fatalf("stable after beta: %+v", state)
			}
		} else if state.State != UpdateIdle || server.downloads.Load() != 0 {
			t.Fatalf("prerelease on stable feed: %+v", state)
		}
	}
}

func TestUpdatesBeta(t *testing.T) {
	stable := newReleaseServer(t, "0.2.0")
	beta := []byte("the archive of 0.3.0-beta.10")
	sum := sha256.Sum256(beta)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/releases.atom":
			io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><feed xmlns="http://www.w3.org/2005/Atom">`+
				`<entry><link rel="alternate" type="text/html" href="https://github.com/tergride/poros/releases/tag/v0.2.0"/></entry>`+
				`<entry><link rel="alternate" type="text/html" href="https://github.com/tergride/poros/releases/tag/v0.3.0-beta.10"/></entry>`+
				`<entry><link href="/releases/tag/v0.3.0-beta.9"/></entry>`+
				`<entry><link href="/releases/tag/v0.4.0-alpha.1"/></entry>`+
				`<entry><link href="/releases/tag/nightly"/></entry>`+
				`</feed>`)
		case "/download/v0.3.0-beta.10/latest.json":
			json.NewEncoder(w).Encode(map[string]any{
				"version": "0.3.0-beta.10", "file": "Poros-0.3.0-beta.10-windows-amd64.zip", "size": len(beta), "sha256": hex.EncodeToString(sum[:]),
			})
		case "/download/v0.3.0-beta.10/Poros-0.3.0-beta.10-windows-amd64.zip":
			w.Write(beta)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(server.Close)

	program := tempDir(t)
	if err := os.WriteFile(filepath.Join(program, updaterName), []byte("updater"), 0o644); err != nil {
		t.Fatal(err)
	}
	open := func(betas bool) *Engine {
		e, err := Open(Config{DataDir: tempDir(t), Version: "0.1.0", UpdateFeed: stable.url, UpdateReleases: server.URL + "/releases.atom", ProgramDir: program})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.Close() })
		settings, _ := e.Settings()
		settings.UpdateBeta = betas
		if _, err = e.SetSettings(settings); err != nil {
			t.Fatal(err)
		}
		e.CheckUpdates()
		return e
	}
	if state := waitUpdates(t, open(false), settled); state.State != UpdateReady || state.Version != "0.2.0" {
		t.Errorf("without beta versions: %+v", state)
	}
	withBeta := open(true)
	if state := waitUpdates(t, withBeta, settled); state.State != UpdateReady || state.Version != "0.3.0-beta.10" {
		t.Errorf("with beta versions: %+v", state)
	}
	dir := withBeta.dataDir
	withBeta.Close()
	again := openUpdatesTest(t, dir, stable.url, "0.1.0", true)
	if got := again.UpdatesState(); got.State != UpdateReady || got.Version != "0.3.0-beta.10" {
		t.Fatalf("reopened with beta versions: %+v", got)
	}
	settings, err := again.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.UpdateBeta = false
	settings.UpdateCheck = false
	if _, err := again.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if got := again.UpdatesState(); got.State != UpdateIdle || got.Version != "" || got.Notes != nil || got.CheckedAt != 0 {
		t.Errorf("kept the old release after changing channels: %+v", got)
	}
	if _, err := again.InstallUpdate(UpdateChoice{Version: "0.3.0-beta.10"}); reason(err) != ReasonUpdateNotReady {
		t.Errorf("offered a beta after opting out: %v", err)
	}
	again.Close()
	regular := openUpdatesTest(t, dir, stable.url, "0.1.0", true)
	if got := regular.UpdatesState(); got.State != UpdateIdle {
		t.Errorf("restored a release from the old channel: %+v", got)
	}
	if _, err := regular.CheckUpdates(); err != nil {
		t.Fatal(err)
	}
	if got := waitUpdates(t, regular, settled); got.State != UpdateReady || got.Version != "0.2.0" {
		t.Errorf("did not find the regular release: %+v", got)
	}
	if url, _ := archiveURL(releaseFeed{Version: "0.3.0-beta.10", File: "Poros-0.3.0-beta.10-windows-amd64.zip"}, releasesGitHub+"download/v0.3.0-beta.10/latest.json"); url != fmt.Sprintf(releasesDownload, "0.3.0-beta.10", "Poros-0.3.0-beta.10-windows-amd64.zip") {
		t.Errorf("the archive of a GitHub release: %s", url)
	}
}

func TestUpdateChannelChangeWithoutUpdater(t *testing.T) {
	server := newReleaseServer(t, "0.2.0")
	dir := tempDir(t)
	first := openUpdatesTest(t, dir, server.url, "0.1.0", true)
	if _, err := first.CheckUpdates(); err != nil {
		t.Fatal(err)
	}
	if got := waitUpdates(t, first, settled); got.State != UpdateReady {
		t.Fatalf("no release: %+v", got)
	}
	first.Close()
	bare := openUpdatesTest(t, dir, server.url, "0.1.0", false)
	settings, err := bare.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.UpdateBeta = true
	if _, err := bare.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	bare.Close()
	next := openUpdatesTest(t, dir, server.url, "0.1.0", true)
	if got := next.UpdatesState(); got.State != UpdateIdle {
		t.Fatalf("the old offer survived a change in another build: %+v", got)
	}
	settings.UpdateBeta = false
	if _, err := next.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := next.CheckUpdates(); err != nil {
		t.Fatal(err)
	}
	if got := waitUpdates(t, next, settled); got.State != UpdateReady || got.Version != "0.2.0" {
		t.Fatalf("reconfirmed release: %+v", got)
	}
	if server.feeds.Load() != 2 || server.downloads.Load() != 1 {
		t.Errorf("a matching archive should be reused: %d checks, %d downloads", server.feeds.Load(), server.downloads.Load())
	}
}

func TestUpdateChannelChangeDuringCheck(t *testing.T) {
	stable := newReleaseServer(t, "0.2.0")
	started, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
			w.WriteHeader(http.StatusBadGateway)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	defer close(release)
	e := openUpdatesTest(t, tempDir(t), stable.url, "0.1.0", true)
	e.upd.releasesURL = server.URL + "/releases.atom"
	settings, err := e.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.UpdateBeta = true
	if _, err := e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CheckUpdates(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("beta check did not start")
	}
	settings.UpdateBeta = false
	if _, err := e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if got := e.UpdatesState(); got.State != UpdateIdle || got.Error != "" {
		t.Fatalf("did not retire the old check: %+v", got)
	}
	e.checkUpdatesIfDue()
	if got := waitUpdates(t, e, settled); got.State != UpdateReady || got.Version != "0.2.0" || got.Error != "" {
		t.Errorf("first check after switching: %+v", got)
	}
	if stable.feeds.Load() != 1 || stable.downloads.Load() != 1 {
		t.Error("expected a single stable check and download")
	}
}
