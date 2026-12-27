package engine

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/secrets"
)

var profileKeys = secrets.SystemKeyring()
var compactKey = []byte("compactAfterKeyMigration")

// A legacy key is replaced only after reading it back from the system store.
// If compaction fails or the process exits, the marker makes the next open retry it.
func keyringDataKey(db *bbolt.DB, ring secrets.Keyring) (*secrets.Box, error) {
	// A system authorization dialog must never hold a transaction open.
	var stored []byte
	err := db.View(func(tx *bbolt.Tx) error {
		if bucket := tx.Bucket(bucketMeta); bucket != nil {
			stored = bytes.Clone(bucket.Get(keyDataKey))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	defer clear(stored)
	if stored != nil && !secrets.LegacyKey(stored) {
		key, err := secrets.LoadKey(ring, stored)
		if err != nil {
			return nil, ErrKeyUnavailable
		}
		defer clear(key)
		return secrets.New(key)
	}
	var key []byte
	if stored == nil {
		key, err = secrets.NewKey()
	} else {
		key, err = secrets.Unprotect(stored)
	}
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	defer clear(key)
	ref, err := secrets.StoreKey(ring, key)
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	err = db.Update(func(tx *bbolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists(bucketMeta)
		if err != nil {
			return err
		}
		current := bucket.Get(keyDataKey)
		if (current == nil) != (stored == nil) || !bytes.Equal(current, stored) {
			return ErrKeyUnavailable
		}
		if err = bucket.Put(keyDataKey, ref); err != nil {
			return err
		}
		if stored != nil {
			return bucket.Put(compactKey, []byte{1})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return secrets.New(key)
}

// bbolt keeps old pages after a write. Compact only the live records, then
// replace the file atomically with both files still locked. Until the rename,
// the original remains usable with the verified key and the retry marker.
func compactProfile(db *bbolt.DB) (*bbolt.DB, error) {
	var pending bool
	err := db.View(func(tx *bbolt.Tx) error {
		pending = tx.Bucket(bucketMeta).Get(compactKey) != nil
		return nil
	})
	if err != nil || !pending {
		return db, err
	}
	name := db.Path()
	file, err := os.CreateTemp(filepath.Dir(name), ".poros-compact-*")
	if err != nil {
		return db, err
	}
	tmp := file.Name()
	if err = file.Close(); err != nil {
		_ = os.Remove(tmp)
		return db, err
	}
	defer os.Remove(tmp)
	next, err := bbolt.Open(tmp, 0600, nil)
	if err != nil {
		return db, err
	}
	if err = bbolt.Compact(next, db, 8<<20); err == nil {
		err = next.Update(func(tx *bbolt.Tx) error {
			return tx.Bucket(bucketMeta).Delete(compactKey)
		})
	}
	if err == nil {
		err = next.Sync()
	}
	if err == nil {
		err = os.Rename(tmp, name)
	}
	if err != nil {
		_ = next.Close()
		return db, fmt.Errorf("compact profile after key migration: %w", err)
	}
	_ = db.Close()
	return next, nil
}
