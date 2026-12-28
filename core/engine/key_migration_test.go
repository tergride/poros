//go:build (linux && !android) || (darwin && !ios)

package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/secrets"
)

// Unit tests must never use the developer's desktop keyring.
func init() { profileKeys = &testRing{} }

type testRing struct {
	values sync.Map
	locked bool
	wrong  bool
}

func (r *testRing) Put(id string, key []byte) error {
	if r.locked {
		return ErrKeyUnavailable
	}
	r.values.Store(id, bytes.Clone(key))
	return nil
}

func (r *testRing) Get(id string) ([]byte, error) {
	if r.locked {
		return nil, ErrKeyUnavailable
	}
	if r.wrong {
		return make([]byte, secrets.KeySize), nil
	}
	value, ok := r.values.Load(id)
	if !ok {
		return nil, ErrKeyUnavailable
	}
	return bytes.Clone(value.([]byte)), nil
}

func TestDesktopKeyMigration(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, DataFile)
	key, err := secrets.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	initial, err := secrets.New(key)
	if err != nil {
		t.Fatal(err)
	}
	sealed := initial.Seal("migration-test")
	db, err := bbolt.Open(name, 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	err = db.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucket(bucketMeta)
		if err != nil {
			return err
		}
		if err = b.Put([]byte("keep"), []byte("profile")); err != nil {
			return err
		}
		return b.Put(keyDataKey, append([]byte{0}, key...))
	})
	if err != nil {
		t.Fatal(err)
	}
	orig := profileKeys
	ring := &testRing{locked: true}
	profileKeys = ring
	defer func() { profileKeys = orig }()
	check := func(legacy bool) {
		t.Helper()
		err := db.View(func(tx *bbolt.Tx) error {
			b := tx.Bucket(bucketMeta)
			if string(b.Get([]byte("keep"))) != "profile" || secrets.LegacyKey(b.Get(keyDataKey)) != legacy {
				return errors.New("profile changed unexpectedly")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = keyringDataKey(db, profileKeys); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal("locked store accepted")
	}
	check(true)
	ring.locked = false
	ring.wrong = true
	if _, err = keyringDataKey(db, profileKeys); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal("wrong key accepted")
	}
	check(true)
	ring.wrong = false
	if _, err = keyringDataKey(db, profileKeys); err != nil {
		t.Fatal(err)
	}
	check(false)
	// Simulate interruption between the key transaction and compaction.
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = bbolt.Open(name, 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	ring.locked = true
	if _, err = keyringDataKey(db, profileKeys); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal("locked key was replaced")
	}
	check(false)
	ring.locked = false
	box, err := keyringDataKey(db, profileKeys)
	if err != nil {
		t.Fatal(err)
	}
	db, err = compactProfile(db)
	if err != nil {
		t.Fatal(err)
	}
	check(false)
	raw, err := os.ReadFile(name)
	if err != nil || bytes.Contains(raw, key) {
		t.Fatal("old data key remains in migrated file")
	}
	if text, err := box.Open(sealed); err != nil || text != "migration-test" {
		t.Fatal("cannot read original secret")
	}
}
