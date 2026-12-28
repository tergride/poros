package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sagernet/bbolt"
)

func openTestProfileRecords(t *testing.T) (*profileDB, string) {
	t.Helper()
	dir := t.TempDir()
	name := filepath.Join(dir, DataFile)
	file := profileTestFile(t, dir)
	box, header := legacyTestBox(t, 3), []byte("test header")
	if err := file.Update(func(tx *bbolt.Tx) error {
		meta, err := tx.CreateBucket(bucketMeta)
		if err != nil {
			return err
		}
		if err := meta.Put(keyProtection, header); err != nil {
			return err
		}
		return newProfileRecords(tx, box, header)
	}); err != nil {
		t.Fatal(err)
	}
	db := &profileDB{file: file, records: box}
	t.Cleanup(func() { db.Close() })
	return db, name
}

func TestProfileRecordsCommitAndRollback(t *testing.T) {
	db, name := openTestProfileRecords(t)
	first, last := []byte("imported-id-a"), []byte("imported-id-z")
	group, server := []byte("stored group"), []byte("stored server")
	updated, added := []byte("updated server"), []byte("added server")
	if err := db.Update(func(tx *profileTx) error {
		return errors.Join(tx.put(bucketGroups, last, []byte{}), tx.put(bucketGroups, first, group),
			tx.put(bucketServers, first, server), tx.mark(first, true))
	}); err != nil {
		t.Fatal(err)
	}
	change := func(tx *profileTx) error {
		return errors.Join(tx.put(bucketServers, last, added), tx.put(bucketServers, first, updated),
			clearBucket(tx, bucketGroups), tx.mark(first, false))
	}
	rollback := errors.New("roll back")
	if err := db.Update(func(tx *profileTx) error {
		if err := change(tx); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatalf("rollback: %v", err)
	}
	check := func(tx *profileTx, bucket, key, want []byte) {
		t.Helper()
		got, err := tx.get(bucket, key)
		if err != nil || (got == nil) != (want == nil) || !bytes.Equal(got, want) {
			t.Errorf("unexpected record in %s", bucket)
		}
	}
	if err := db.View(func(tx *profileTx) error {
		if !slices.EqualFunc(slices.Collect(tx.keys(bucketGroups)), [][]byte{first, last}, bytes.Equal) {
			t.Error("group keys were lost or returned out of order")
		}
		check(tx, bucketGroups, first, group)
		check(tx, bucketGroups, last, []byte{})
		check(tx, bucketServers, first, server)
		check(tx, bucketServers, last, nil)
		if !tx.flag(first) {
			t.Error("rollback lost the flag")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(change); err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx *profileTx) error {
		if len(slices.Collect(tx.keys(bucketGroups))) != 0 {
			t.Error("the cleared bucket still lists keys")
		}
		check(tx, bucketGroups, first, nil)
		check(tx, bucketServers, first, updated)
		check(tx, bucketServers, last, added)
		if tx.flag(first) {
			t.Error("the removed flag survived the commit")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range [][]byte{first, last, group, server, updated, added} {
		if bytes.Contains(data, marker) {
			t.Fatal("the profile file exposed a record key or value")
		}
	}
}

func TestProfileRecordsRejectMissingSlot(t *testing.T) {
	db, _ := openTestProfileRecords(t)
	key := []byte("group")
	var slot []byte
	if err := db.Update(func(tx *profileTx) error {
		if err := tx.put(bucketGroups, key, []byte("value")); err != nil {
			return err
		}
		slot = recordSlot(tx.records.index[string(bucketGroups)][string(key)])
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.file.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket(bucketProtected).Delete(slot)
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx *profileTx) error {
		_, err := tx.get(bucketGroups, key)
		return err
	}); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal("a missing record was treated as an absent key")
	}
}

func TestProfileRecordsRejectChangedHeader(t *testing.T) {
	db, _ := openTestProfileRecords(t)
	if err := db.file.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket(bucketMeta).Put(keyProtection, []byte("changed header"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(*profileTx) error { return nil }); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal("a changed profile header was accepted")
	}
}
