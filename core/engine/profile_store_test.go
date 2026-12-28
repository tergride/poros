package engine

import (
	"bytes"
	"slices"
	"testing"
)

type profileTestKeyring map[string][]byte

func (r profileTestKeyring) Put(id string, key []byte) error {
	r[id] = bytes.Clone(key)
	return nil
}

func (r profileTestKeyring) Get(id string) ([]byte, error) {
	if key, ok := r[id]; ok {
		return bytes.Clone(key), nil
	}
	return nil, ErrKeyUnavailable
}

func TestProfileKeyLifetime(t *testing.T) {
	ring := profileTestKeyring{}
	open := func() *profileDB {
		t.Helper()
		db, err := openProfileDB(Config{DataDir: t.TempDir(), Keyring: ring})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	first, second := open(), open()
	group := groupRecord{ID: "shared", Kind: GroupSubscription, URL: "https://provider.invalid/sub"}
	key := []byte(group.ID)
	write := func(tx *profileTx) error { return putJSON(tx, bucketGroups, key, group) }
	read := func(db *profileDB) groupRecord {
		t.Helper()
		var got groupRecord
		if err := db.View(func(tx *profileTx) error {
			_, err := getJSON(tx, bucketGroups, key, &got)
			return err
		}); err != nil || got.ID != group.ID {
			t.Fatal("could not read the stored group")
		}
		return got
	}
	if err := first.Update(write); err != nil || read(first).URL != group.URL {
		t.Fatal("the first profile could not read its own subscription")
	}
	if err := first.View(func(tx *profileTx) error {
		raw, err := tx.get(bucketGroups, key)
		if err != nil {
			return err
		}
		return second.Update(func(dst *profileTx) error { return dst.put(bucketGroups, key, raw) })
	}); err != nil {
		t.Fatal("could not copy the sealed group")
	}
	if got := read(second); got.URL != "" || !slices.Equal(got.Lost, []string{"url"}) {
		t.Fatal("the second profile did not mark the foreign subscription URL as unavailable")
	}
	if err := second.Update(write); err != nil {
		t.Fatal("could not store the second profile's subscription")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := first.View(func(*profileTx) error { return nil }); err == nil {
		t.Fatal("the closed profile accepted a read")
	}
	if read(second).URL != group.URL {
		t.Fatal("closing the first profile affected the second profile's key")
	}
}
