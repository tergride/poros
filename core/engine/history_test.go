package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/boxmain"
)

func TestHistoryRetriesEachHourOnceAfterStorageRecovers(t *testing.T) {
	dir := filepath.Join(tempDir(t), "offline")
	now := time.Date(2026, 9, 20, 10, 30, 0, 0, time.UTC)
	e := &Engine{dataDir: dir, now: func() time.Time { return now }}
	defer e.closeHistory()
	first := newHistoryTracker("a")
	for _, bytes := range []int64{12, 14} {
		first.pair(first.profiles, "a").download.Add(bytes)
		first.pair(first.apps, "x").download.Add(bytes)
		e.recordHistory(first)
	}

	now = now.Add(time.Hour)
	second := newHistoryTracker("b")
	second.pair(second.profiles, "b").upload.Add(7)
	second.pair(second.apps, "x").upload.Add(7)
	e.conn.history.Store(second)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, query := range []struct {
		hours int
		want  TrafficHistory
	}{
		{1, TrafficHistory{Profiles: []TrafficItem{{Key: "b", Upload: 7}}, Apps: []TrafficItem{{Key: "x", Upload: 7}}}},
		{2, TrafficHistory{Profiles: []TrafficItem{{Key: "a", Download: 26}, {Key: "b", Upload: 7}}, Apps: []TrafficItem{{Key: "x", Upload: 7, Download: 26}}}},
	} {
		for range 2 {
			got, err := e.TrafficHistory(TrafficQuery{Hours: query.hours})
			if err != nil || !reflect.DeepEqual(got, query.want) {
				t.Fatalf("%d hours after recovery: got %+v, %v, want %+v", query.hours, got, err, query.want)
			}
		}
	}
}

func TestClosedHistoryDoesNotReopen(t *testing.T) {
	dir := tempDir(t)
	e := &Engine{dataDir: dir, now: time.Now}
	defer e.closeHistory()
	if err := e.closeHistory(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.TrafficHistory(TrafficQuery{Hours: 1}); err == nil {
		t.Error("late history request succeeded after close")
	}
	if _, err := os.Stat(filepath.Join(dir, HistoryFile)); !os.IsNotExist(err) {
		t.Errorf("late request created a history file: %v", err)
	}
}

func TestStopWaitsForHistoryFlush(t *testing.T) {
	e := &Engine{dataDir: tempDir(t)}
	if _, err := e.history.open(e.dataDir); err != nil {
		t.Fatal(err)
	}
	defer e.closeHistory()
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		taken, resume := make(chan struct{}), make(chan struct{})
		e.now = func() time.Time {
			close(taken)
			<-resume
			return now
		}
		h := newHistoryTracker("a")
		h.pair(h.profiles, "a").download.Store(42)
		r := &runningConnection{}
		e.publishConnection(r, false, connectionTrackers{history: h})
		synctest.Wait()
		time.Sleep(historyFlush)
		<-taken
		stopped := make(chan struct{})
		go func() {
			r.stopTraffic()
			close(stopped)
		}()
		synctest.Wait()
		select {
		case <-stopped:
			t.Error("stop returned while the periodic writer still held the counters")
		default:
		}
		close(resume)
		<-stopped
	})
	e.now = func() time.Time { return now }
	history, err := e.TrafficHistory(TrafficQuery{Hours: 1})
	if err != nil || len(history.Profiles) != 1 || history.Profiles[0].Download != 42 {
		t.Fatalf("the final flush lost or duplicated traffic: %+v, %v", history, err)
	}
}

// The history counts the traffic of a connection by profile and by program, keeps it over a stop, and lets go of
// hours older than it keeps.
func TestTrafficHistory(t *testing.T) {
	e, states := openConnectionTest(t)
	page := webPage(t)
	port := freePort(t)
	server, cancel, err := boxmain.Create([]byte(fmt.Sprintf(`{"log":{"level":"warn"},`+
		`"inbounds":[{"type":"trojan","listen":"127.0.0.1","listen_port":%d,"users":[{"password":"secret"}]}],`+
		`"outbounds":[{"type":"direct","tag":"direct"}]}`, port)), nil)
	if err != nil {
		t.Fatalf("the test server: %v", err)
	}
	t.Cleanup(func() { cancel(); server.Close() })
	useServer(t, e, fmt.Sprintf("trojan://secret@127.0.0.1:%d?security=none#local", port))
	if _, err = e.TrafficHistory(TrafficQuery{Hours: 0}); reason(err) != ReasonInvalidValue {
		t.Errorf("no hours: %v", err)
	}
	connectAndFetch(t, e, states, page)
	settings, _ := e.Settings()
	history, err := e.TrafficHistory(TrafficQuery{Hours: 24})
	if err != nil || len(history.Profiles) != 1 || history.Profiles[0].Key != settings.Server || history.Profiles[0].Download == 0 || len(history.Apps) == 0 {
		t.Fatalf("the history while connected: %+v, %v", history, err)
	}
	e.StopConnection()
	if state := waitState(t, states); state.State != ConnectionIdle {
		t.Fatalf("stop: %+v", state)
	}
	if after, _ := e.TrafficHistory(TrafficQuery{Hours: 24}); after.Profiles[0].Download != history.Profiles[0].Download {
		t.Errorf("the history after the stop: %+v, before %+v", after.Profiles, history.Profiles)
	}
	if _, err = os.Stat(filepath.Join(e.dataDir, HistoryFile)); err != nil {
		t.Errorf("the history keeps a file of its own: %v", err)
	}
}

func TestHistoryDeletesAdjacentExpiredHours(t *testing.T) {
	now := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	e := &Engine{dataDir: tempDir(t), now: func() time.Time { return now }}
	defer e.closeHistory()
	h := newHistoryTracker("x")
	for range 4 {
		h.pair(h.apps, "old.exe").download.Add(1)
		e.recordHistory(h)
		now = now.Add(time.Hour)
	}
	firstRetained := hourKey(now)
	h.pair(h.apps, "kept.exe").download.Add(2)
	e.recordHistory(h)
	now = now.Add(historyKeep)
	h.pair(h.apps, "new.exe").download.Add(3)
	e.recordHistory(h)
	db, err := e.history.open(e.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx *bbolt.Tx) error {
		first, _ := tx.Bucket(bucketHours).Cursor().First()
		if string(first) != string(firstRetained) {
			t.Error("the oldest hour after cleanup is outside the retention boundary")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryRetriesPendingWritesAtClose(t *testing.T) {
	dir := filepath.Join(tempDir(t), "offline")
	e := &Engine{dataDir: dir, now: time.Now}
	h := newHistoryTracker("x")
	h.pair(h.profiles, "x").download.Add(12)
	e.recordHistory(h)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.closeHistory(); err != nil {
		t.Fatal(err)
	}
	again := &Engine{dataDir: dir, now: time.Now}
	defer again.closeHistory()
	got, err := again.TrafficHistory(TrafficQuery{Hours: 2})
	if err != nil || len(got.Profiles) != 1 || got.Profiles[0].Download != 12 {
		t.Fatalf("close lost pending history: %+v, %v", got, err)
	}
}
