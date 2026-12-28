package engine

import (
	"context"
	"testing"
	"testing/synctest"
)

func TestDataChangeWaitsForLatestIdleStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := &Engine{}
		first, last := make(chan struct{}), make(chan struct{})
		e.conn.state.State = ConnectionIdle
		e.conn.stopDone = first
		result := make(chan error, 1)
		go func() { result <- e.stopForDataChange(false) }()
		synctest.Wait()
		e.conn.mu.Lock()
		e.conn.stopDone = last
		close(first)
		e.conn.mu.Unlock()
		synctest.Wait()
		select {
		case <-result:
			t.Fatal("data change completed before the second Stop")
		default:
		}
		e.conn.mu.Lock()
		e.conn.state.ProxyReleaseFailed = true
		e.conn.stopDone = nil
		close(last)
		e.conn.mu.Unlock()
		if err := <-result; reason(err) != ReasonSystemProxyReleaseFailed {
			t.Fatalf("missed the second Stop result: %v", err)
		}
	})
}

func TestRestoreReservesConnectionUntilLastNotification(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	file, err := e.CreateBackup(BackupParts{Parts: []string{BackupSettings}})
	if err != nil {
		t.Fatal(err)
	}
	restore := BackupRestore{Text: file.Text}
	called := false
	e.notify = func(method string, _ any) {
		if method != EventServersChanged || called {
			return
		}
		called = true
		if _, err := e.StartConnection(); reason(err) != ReasonRestoreInProgress {
			t.Errorf("a start during restore was not rejected: %v", err)
			return
		}
		if err := e.reserveInstall(); reason(err) != ReasonRestoreInProgress {
			t.Errorf("an install during restore was not rejected: %v", err)
		}
		if _, err := e.RestoreBackup(restore); reason(err) != ReasonRestoreInProgress {
			t.Errorf("a second restore was not rejected: %v", err)
		}
	}
	if _, err := e.RestoreBackup(restore); err != nil {
		t.Fatal(err)
	}
	if !called || e.ConnectionState().State != ConnectionIdle {
		t.Fatal("expected an idle connection and a catalog announcement")
	}
	if err := e.reserveInstall(); err != nil {
		t.Fatal(err)
	}
	defer e.cancelInstall()
	if _, err := e.RestoreBackup(restore); reason(err) != ReasonUpdateInstalling {
		t.Fatalf("restore during an install: %v", err)
	}
}

func TestRestoreRejectsUnconfirmedStop(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	file, err := e.CreateBackup(BackupParts{Parts: []string{BackupProfiles}})
	if err != nil {
		t.Fatal(err)
	}
	for _, failure := range []string{ReasonStopTimeout, ReasonStopFailed, ReasonKillSwitchReleaseFailed, ReasonSystemProxyReleaseFailed} {
		e.conn.mu.Lock()
		e.conn.state.Error = failure
		e.conn.mu.Unlock()
		if _, err := e.RestoreBackup(BackupRestore{Text: file.Text}); reason(err) != failure {
			t.Fatalf("restore after %s: %v", failure, err)
		}
		if e.profileGeneration.Load() != 0 {
			t.Fatal("a failed stop allowed a catalog replacement")
		}
	}
	e.conn.mu.Lock()
	e.conn.state.Error = ""
	e.conn.mu.Unlock()
	if _, err := e.RestoreBackup(BackupRestore{Text: file.Text}); err != nil {
		t.Fatalf("retry after a confirmed stop: %v", err)
	}
}

func TestRestoreInvalidatesPendingSelectionAtIdle(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	file, err := e.CreateBackup(BackupParts{Parts: []string{BackupProfiles}})
	if err != nil {
		t.Fatal(err)
	}
	// A canceled login may have reached idle before the UI resumes a saved choice.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e.conn.mu.Lock()
	e.conn.serial = 5
	e.conn.state.RequestID = 5
	e.conn.cancelStart = cancel
	e.conn.mu.Unlock()
	if _, err := e.RestoreBackup(BackupRestore{Text: file.Text}); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || e.ConnectionState().RequestID == 5 {
		t.Fatal("the previous selection can still resume after restore")
	}
}
