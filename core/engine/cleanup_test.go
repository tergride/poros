package engine

import (
	"errors"
	"slices"
	"testing"
)

// fakeTrace is a trace of a test: count of it are there until remove takes them, or fails with err.
type fakeTrace struct {
	kind            string
	rights, profile bool
	count           int
	findErr, err    error
	removed         bool
}

func (f *fakeTrace) trace() trace {
	return trace{
		kind:    f.kind,
		rights:  f.rights,
		profile: f.profile,
		find:    func() (int, error) { return f.count, f.findErr },
		remove: func() error {
			if f.err != nil {
				return f.err
			}
			f.removed, f.count = true, 0
			return nil
		},
	}
}

func tracesOf(fakes ...*fakeTrace) func() []trace {
	return func() []trace {
		var traces []trace
		for _, f := range fakes {
			traces = append(traces, f.trace())
		}
		return traces
	}
}

func TestCleanupKnowsTheNetworkOfTheTun(t *testing.T) {
	for name, ours := range map[string]bool{"poros-net": true, "Poros-Net 2": true, "poros-net 12": true, "poros-net2": false, "throne-tun": false, "Сеть 2": false, "poros-netx": false} {
		if got := tunNetwork(name, "poros-net"); got != ours {
			t.Errorf("%q is the network of the TUN: %v", name, got)
		}
	}
}

func TestCleanupScanAddsUpKindsAndHidesTheProfileOfAnotherAccount(t *testing.T) {
	shortcuts := &fakeTrace{kind: CleanupShortcuts, profile: true, count: 2}
	temp := &fakeTrace{kind: CleanupTempFiles, profile: true, count: 1}
	systemTemp := &fakeTrace{kind: CleanupTempFiles, rights: true, count: 2}
	firewall := &fakeTrace{kind: CleanupFirewall, rights: true, count: 3}
	nothing := &fakeTrace{kind: CleanupTunDevice, rights: true}
	unknown := &fakeTrace{kind: CleanupNetworks, rights: true, count: 1, findErr: errors.New("no list")}
	traces := tracesOf(shortcuts, temp, systemTemp, firewall, nothing, unknown)

	got := scanTraces(traces(), false)
	want := []CleanupItem{
		{Kind: CleanupShortcuts, Count: 2},
		{Kind: CleanupTempFiles, Count: 3, Rights: true},
		{Kind: CleanupFirewall, Count: 3, Rights: true},
		{Kind: CleanupNetworks, Error: "scan incomplete"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("the scan found %+v", got)
	}

	got = scanTraces(traces(), true)
	want = []CleanupItem{
		{Kind: CleanupTempFiles, Count: 2, Rights: true},
		{Kind: CleanupFirewall, Count: 3, Rights: true},
		{Kind: CleanupNetworks, Error: "scan incomplete"},
		{Kind: CleanupProfile},
	}
	if !slices.Equal(got, want) {
		t.Errorf("a core of another account found %+v", got)
	}
	if got := scanTraces(tracesOf(nothing)(), false); got == nil || len(got) != 0 {
		t.Errorf("nothing to remove is an empty list, not %#v", got)
	}
}

func TestCleanupScanReportsUnreadableTracesWithoutDetails(t *testing.T) {
	failed := &fakeTrace{kind: CleanupTempFiles, rights: true, findErr: errors.New("private path")}
	want := CleanupItem{Kind: CleanupTempFiles, Error: "scan incomplete"}
	got := scanTraces(tracesOf(failed)(), false)
	if !slices.Equal(got, []CleanupItem{want}) {
		t.Fatalf("incomplete scan: %+v", got)
	}
	found := &fakeTrace{kind: CleanupTempFiles, count: 2}
	want.Count = 2
	for _, traces := range []func() []trace{tracesOf(failed, found), tracesOf(found, failed)} {
		if got := scanTraces(traces(), false); !slices.Equal(got, []CleanupItem{want}) {
			t.Fatalf("partial results: %+v", got)
		}
	}
}

func TestCleanupRemovesWhatItMay(t *testing.T) {
	shortcuts := &fakeTrace{kind: CleanupShortcuts, profile: true, count: 2}
	firewall := &fakeTrace{kind: CleanupFirewall, rights: true, count: 3}
	stuck := &fakeTrace{kind: CleanupProxyRecovery, profile: true, count: 1, err: errors.New("access denied")}
	unknown := &fakeTrace{kind: CleanupNetworks, rights: true, findErr: errors.New("no list")}
	traces := tracesOf(shortcuts, firewall, stuck, unknown)

	got := removeTraces(traces(), false, false)
	want := []CleanupItem{
		{Kind: CleanupFirewall, Count: 3, Rights: true},
		{Kind: CleanupProxyRecovery, Count: 1, Error: "access denied"},
		{Kind: CleanupNetworks, Rights: true, Error: "no list"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("without rights stay %+v", got)
	}
	if !shortcuts.removed || firewall.removed {
		t.Errorf("without rights only the shortcuts go: %v, %v", shortcuts.removed, firewall.removed)
	}

	shortcuts.count = 1
	got = removeTraces(tracesOf(shortcuts, firewall)(), true, true)
	if want := []CleanupItem{{Kind: CleanupProfile}}; !slices.Equal(got, want) {
		t.Errorf("a core of another account leaves %+v", got)
	}
	if !firewall.removed || shortcuts.count != 1 {
		t.Error("a core of another account removes what takes rights and leaves the user's profile")
	}
}

func TestCleanupWaitsForConfirmedRelease(t *testing.T) {
	g := &fakeGuard{rights: true}
	k := openKillSwitchTest(t, g, tempDir(t), KillSwitchConnected)
	shortcuts := &fakeTrace{kind: CleanupShortcuts, count: 1}
	k.traces = tracesOf(shortcuts)
	setSettings(t, k.Engine, func(s *Settings) { s.Autostart = true })
	k.conn.lifecycle.Lock()
	err := k.armBlock()
	k.sysProxy = &pendingStopProxy{}
	k.conn.lifecycle.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	g.failDisarm.Store(true)
	if _, err := k.RunCleanup(); reason(err) != ReasonKillSwitchReleaseFailed {
		t.Errorf("cleanup after an unconfirmed release: %v", err)
	}
	if settings, err := k.Settings(); err != nil || !settings.Autostart || shortcuts.removed || !g.on() {
		t.Errorf("failed cleanup changed the profile or traces: %v", err)
	}
	if state := k.ConnectionState(); !state.ProxyReleaseFailed {
		t.Errorf("the proxy failure was lost: %+v", state)
	}
	g.failDisarm.Store(false)
	if _, err := k.RunCleanup(); err != nil {
		t.Fatal(err)
	}
	if settings, err := k.Settings(); err != nil || settings.Autostart || !shortcuts.removed || g.on() || k.sysProxy.Active() {
		t.Errorf("cleanup did not finish on retry: %v", err)
	}
}

func TestCleanupKeepsProxyRecoveryUntilRetry(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	item := &fakeTrace{kind: CleanupProxyRecovery, count: 1}
	e.traces = tracesOf(item)
	e.sysProxy = &pendingStopProxy{}
	if _, err := e.RunCleanup(); reason(err) != ReasonSystemProxyReleaseFailed || item.removed {
		t.Fatalf("cleanup with proxy recovery pending: %v, removed=%v", err, item.removed)
	}
	if _, err := e.RunCleanup(); err != nil || !item.removed || e.sysProxy.Active() {
		t.Fatalf("cleanup after proxy recovery: %v, removed=%v", err, item.removed)
	}
}

func TestCleanupRejectsIncompleteShutdown(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	item := &fakeTrace{kind: CleanupShortcuts, count: 1}
	e.traces = tracesOf(item)
	for _, failure := range []string{ReasonStopTimeout, ReasonStopFailed} {
		e.conn.mu.Lock()
		e.conn.state.Error = failure
		e.conn.mu.Unlock()
		if _, err := e.RunCleanup(); reason(err) != failure || item.removed {
			t.Fatalf("cleanup after %s: %v, removed=%v", failure, err, item.removed)
		}
	}
}

func TestCleanupReservesSession(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	item := &fakeTrace{kind: CleanupShortcuts, count: 1}
	e.traces = tracesOf(item)
	if err := e.reserveInstall(); err != nil {
		t.Fatal(err)
	}
	_, err := e.RunCleanup()
	e.cancelInstall()
	if reason(err) != ReasonUpdateInstalling || item.removed {
		t.Fatalf("cleanup during installation: %v, removed=%v", err, item.removed)
	}
	e.traces = func() []trace {
		tr := item.trace()
		tr.remove = func() error {
			if _, err := e.StartConnection(); reason(err) != ReasonCleanupInProgress {
				t.Errorf("start during cleanup: %v", err)
			}
			if err := e.reserveInstall(); reason(err) != ReasonCleanupInProgress {
				t.Errorf("install during cleanup: %v", err)
			}
			return item.trace().remove()
		}
		return []trace{tr}
	}
	if _, err := e.RunCleanup(); err != nil || !item.removed {
		t.Fatalf("reserved cleanup: %v", err)
	}
	if err := e.reserveInstall(); err != nil {
		t.Fatalf("cleanup kept the session reserved: %v", err)
	}
	e.cancelInstall()
}

func TestCleanupTurnsOffTheStartAndStopsTheKillSwitch(t *testing.T) {
	dir := tempDir(t)
	k := openKillSwitchTest(t, &fakeGuard{}, dir, KillSwitchConnected)
	shortcuts := &fakeTrace{kind: CleanupShortcuts, profile: true, count: 1}
	k.traces = tracesOf(shortcuts)
	settings, _ := k.Settings()
	settings.Autostart = true
	if err := k.db.Update(func(tx *profileTx) error { return putJSON(tx, bucketSettings, keySettings, settings) }); err != nil {
		t.Fatal(err)
	}
	restoreHeldConnection(t, k.Engine)

	report, err := k.RunCleanup()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Items) != 0 || !shortcuts.removed {
		t.Errorf("the cleanup leaves %+v", report.Items)
	}
	if refusing(k.Engine) || k.KillSwitchState().On || k.ConnectionState().State != ConnectionIdle {
		t.Errorf("the cleanup stops the refusal: %+v, %+v", k.KillSwitchState(), k.ConnectionState())
	}
	got, _ := k.Settings()
	if got.Autostart {
		t.Errorf("the start with Windows stays on: %+v", got)
	}
	if got.KillSwitch != KillSwitchConnected {
		t.Error("the cleanup changes only the start with Windows")
	}
}

// Windows remembers the network of a TUN that ran, and a core without rights cannot see it: the mark tells it so.
func TestCleanupMarksATunThatRan(t *testing.T) {
	dir := tempDir(t)
	e, _ := openTest(t, dir)
	if e.tunRan() {
		t.Fatal("a new data folder has seen no TUN")
	}
	e.noteTun()
	e.Close()
	e, _ = openTest(t, dir)
	if !e.tunRan() {
		t.Fatal("the mark of a TUN that ran must survive a restart")
	}
	e.forgetTun()
	if e.tunRan() {
		t.Fatal("the removal of the traces forgets the mark")
	}
	e.noteTun()
	if !e.tunRan() {
		t.Fatal("a TUN after the removal marks again")
	}
}
