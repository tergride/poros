package engine

import (
	"context"
	"testing"
)

func trafficServers(t *testing.T, e *Engine) (string, string) {
	t.Helper()
	added, err := e.AddServers(AddServers{NewGroup: "Mine", Text: trojanLink("a.example", "A") + "\n" + trojanLink("b.example", "B")})
	if err != nil || len(added.IDs) != 2 {
		t.Fatalf("need two servers: %v", err)
	}
	return added.IDs[0], added.IDs[1]
}

func TestResetActiveServerTraffic(t *testing.T) {
	dir := tempDir(t)
	e, _ := openTest(t, dir)
	id, other := trafficServers(t, e)
	e.addTraffic(id, 200, 300)
	counter := &trafficCounter{serverID: id}
	e.traffic.active = counter
	counter.upload.Store(50)
	counter.download.Store(100)
	reset := func(server string) {
		t.Helper()
		if err := e.ResetTraffic(ServersQuery{IDs: []string{server}}); err != nil {
			t.Fatal(err)
		}
	}
	reset(id)
	counter.upload.Add(3)
	counter.download.Add(10)
	e.traffic.collect(counter, false)
	if err := e.saveTraffic(); err != nil {
		t.Fatal(err)
	}
	if got := e.trafficOf(id); got != (trafficTotal{Upload: 3, Download: 10}) {
		t.Fatalf("after the periodic save: %+v", got)
	}
	counter.download.Add(100)
	reset(id)
	reset(id)
	counter.upload.Add(4)
	counter.download.Add(10)
	reset(other)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	e.reportTraffic(ctx, counter)
	if e.traffic.active != nil {
		t.Fatal("stopped session still active")
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, _ := openTest(t, dir)
	if got := reopened.trafficOf(id); got != (trafficTotal{Upload: 4, Download: 10}) {
		t.Fatalf("after stopping and reopening: %+v", got)
	}
}

func TestResetTrafficPreservesCountersOnWriteFailure(t *testing.T) {
	dir := tempDir(t)
	e, events := openTest(t, dir)
	first, second := trafficServers(t, e)
	e.addTraffic(first, 20, 40)
	if err := e.saveTraffic(); err != nil {
		t.Fatal(err)
	}

	// Deleting the second key as a value must fail after the first deletion.
	if err := e.db.Update(func(tx *profileTx) error {
		_, err := tx.raw.Bucket(bucketTraffic).CreateBucket([]byte(second))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.addTraffic(second, 2, 4)
	counter := &trafficCounter{serverID: first}
	e.traffic.active = counter
	counter.upload.Add(7)
	counter.download.Add(9)
	*events = nil
	if err := e.ResetTraffic(ServersQuery{IDs: []string{first, second}}); err == nil {
		t.Error("failed reset reported success")
	}
	if len(*events) != 0 || counter.saved != (trafficTotal{}) {
		t.Errorf("failed reset announced a change or discarded the active session: %v, %+v", *events, counter.saved)
	}
	if got := e.trafficOf(second); got != (trafficTotal{Upload: 2, Download: 4}) {
		t.Errorf("lost unsaved traffic: %+v", got)
	}
	if err := e.db.Update(func(tx *profileTx) error {
		var stored trafficTotal
		if ok, err := getJSON(tx, bucketTraffic, []byte(first), &stored); err != nil || !ok || stored != (trafficTotal{Upload: 20, Download: 40}) {
			t.Errorf("first server was not rolled back: %+v, %v", stored, err)
		}
		return tx.raw.Bucket(bucketTraffic).DeleteBucket([]byte(second))
	}); err != nil {
		t.Fatal(err)
	}
	e.traffic.collect(counter, true)
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, _ := openTest(t, dir)
	if a, b := reopened.trafficOf(first), reopened.trafficOf(second); a != (trafficTotal{Upload: 27, Download: 49}) || b != (trafficTotal{Upload: 2, Download: 4}) {
		t.Fatalf("traffic after recovery: %+v, %+v", a, b)
	}
}

func TestResetTrafficWhileSaving(t *testing.T) {
	dir := tempDir(t)
	e, events := openTest(t, dir)
	first, second := trafficServers(t, e)
	e.addTraffic(first, 1, 2)
	if err := e.saveTraffic(); err != nil {
		t.Fatal(err)
	}
	e.addTraffic(first, 7, 9)
	e.addTraffic(second, 20, 40)
	*events = nil
	saved := make(chan error, 1)
	go func() { saved <- e.saveTraffic() }()
	err := e.ResetTraffic(ServersQuery{IDs: []string{first, first, "absent"}})
	if saveErr := <-saved; err != nil || saveErr != nil {
		t.Fatalf("reset: %v, save: %v", err, saveErr)
	}
	if len(*events) != 1 || (*events)[0].method != EventServersChanged {
		t.Fatalf("reset should publish one group change: %v", *events)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, _ := openTest(t, dir)
	if a, b := reopened.trafficOf(first), reopened.trafficOf(second); a != (trafficTotal{}) || b != (trafficTotal{Upload: 20, Download: 40}) {
		t.Fatalf("selective reset after reopening: %+v, %+v", a, b)
	}
}

func TestSaveTrafficReportsFinalWriteFailure(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	e.addTraffic("a", 3, 5)
	if err := e.db.Update(func(tx *profileTx) error {
		return tx.raw.DeleteBucket(bucketTraffic)
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.saveTraffic(); err == nil {
		t.Fatal("periodic save reported success")
	}
	if err := e.Close(); err == nil {
		t.Error("shutdown reported success after losing unsaved counters")
	}
}
