package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sagernet/bbolt"
	"golang.org/x/sys/windows"
)

func openRecoveryProfile(t *testing.T, dir string) *profileDB {
	t.Helper()
	db, session, err := openPortableDB(dir, ProfileAccess{})
	defer clear(session)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if db.records != nil || db.fields != nil || len(session) != 0 {
		t.Fatal("expected the original plain profile")
	}
	return db
}

const recoveryMarker = "test-credential-before-replacement"

func newRecoveryProfile(t *testing.T, dir string) *profileDB {
	t.Helper()
	source := openRecoveryProfile(t, dir)
	if err := source.Update(func(tx *profileTx) error {
		return putJSON(tx, bucketSettings, keySettings, Settings{ProxyPassword: recoveryMarker})
	}); err != nil {
		t.Fatal(err)
	}
	return source
}

func checkRecoveryProfile(t *testing.T, dir string) {
	t.Helper()
	reopened := openRecoveryProfile(t, dir)
	var settings Settings
	if err := reopened.View(func(tx *profileTx) error {
		_, err := getJSON(tx, bucketSettings, keySettings, &settings)
		return err
	}); err != nil || settings.ProxyPassword != recoveryMarker {
		t.Fatal("the original credential did not survive the failed replacement")
	}
}

func TestPortableFailedPublication(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, DataFile)
	if err := newRecoveryProfile(t, dir).Close(); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	db, key, err := openPortableDB(dir, ProfileAccess{Action: "change", Mode: profilePassword, Password: "test"})
	defer clear(key)
	if db != nil {
		db.Close()
	}
	if closeErr := held.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	blocked := errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
	if db != nil || len(key) != 0 || !blocked {
		t.Fatalf("expected Windows to refuse the replacement: %v", err)
	}
	if data, err := os.ReadFile(name); err != nil || !bytes.Equal(original, data) {
		t.Fatal("failed publication changed the original file")
	}
	if files, err := filepath.Glob(filepath.Join(dir, pendingPrefix+"*.pending")); err != nil || len(files) != 0 {
		t.Fatal("failed publication left a pending file")
	}
	checkRecoveryProfile(t, dir)
}

func TestPortableInterruptedReplacement(t *testing.T) {
	dir := t.TempDir()
	source := newRecoveryProfile(t, dir)
	header, key, err := newProtection(profilePassword, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	tmp, err := os.CreateTemp(dir, pendingPrefix+"*.pending")
	if err != nil {
		t.Fatal(err)
	}
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := bbolt.Open(tmp.Name(), 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(writeReplacement(next, source, header, key), next.Close(), source.Close()); err != nil {
		t.Fatal(err)
	}
	// A valid database with a matching filename but no pending marker belongs to someone else.
	other := filepath.Join(dir, pendingPrefix+"12345678901.pending")
	original, err := os.ReadFile(filepath.Join(dir, DataFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, original, 0o600); err != nil {
		t.Fatal(err)
	}
	checkRecoveryProfile(t, dir)
	if _, err := os.Stat(tmp.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the interrupted replacement was not discarded")
	}
	if data, err := os.ReadFile(other); err != nil || !bytes.Equal(original, data) {
		t.Fatal("recovery touched an unrelated database")
	}
}

func TestPortableRejectsMissingRecordOnOpen(t *testing.T) {
	dir := t.TempDir()
	if err := newRecoveryProfile(t, dir).Close(); err != nil {
		t.Fatal("could not initialize the test profile")
	}
	db, session, err := openPortableDB(dir, ProfileAccess{Action: "change", Mode: profilePassword, Password: "test"})
	defer clear(session)
	if err != nil || db == nil {
		t.Fatal("could not protect the test profile")
	}
	t.Cleanup(func() { db.Close() })
	if db.records == nil || len(session) == 0 {
		t.Fatal("expected a password-protected test profile")
	}
	var slot []byte
	if err := db.Update(func(tx *profileTx) error {
		group := groupRecord{ID: newID(), Kind: GroupManual, Name: "Test"}
		if err := storeGroup(tx, &group, []serverRecord{}); err != nil {
			return err
		}
		slot = recordSlot(tx.records.index[string(bucketServers)][group.ID])
		return nil
	}); err != nil {
		t.Fatal("could not store the test group")
	}
	err = db.file.Update(func(tx *bbolt.Tx) error {
		records := tx.Bucket(bucketProtected)
		if records.Get(slot) == nil {
			return errors.New("missing test record")
		}
		return records.Delete(slot)
	})
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal("could not remove the test record")
	}
	name := filepath.Join(dir, DataFile)
	original, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	for method, access := range map[string]ProfileAccess{
		"password": {Action: "unlock", Password: "test"},
		"session":  {Session: session},
	} {
		t.Run(method, func(t *testing.T) {
			opened, key, err := openPortableDB(dir, access)
			defer clear(key)
			if opened != nil {
				opened.Close()
			}
			if !errors.Is(err, ErrKeyUnavailable) || opened != nil || len(key) != 0 {
				t.Error("expected a missing record to prevent opening the profile")
			}
			if data, err := os.ReadFile(name); err != nil || !bytes.Equal(original, data) {
				t.Error("opening a damaged profile changed its contents")
			}
		})
	}
}
