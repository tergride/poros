package engine

import (
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/secrets"
)

// DataFile holds the settings, subscriptions and presets in the data folder.
const DataFile = "poros.db"

// ErrDataDamaged is a data file Poros cannot read, as a power cut may leave it: starting again changes nothing, so the
// shell asks the user whether to start with clean data instead.
var ErrDataDamaged = errors.New("the data file is damaged")

func damaged(err error) bool {
	return errors.Is(err, bbolt.ErrInvalid) || errors.Is(err, bbolt.ErrChecksum) ||
		errors.Is(err, bbolt.ErrVersionMismatch) || strings.Contains(err.Error(), "file size too small")
}

// A profile owns its field key for the lifetime of the open file. Every
// transaction uses the same key, including migrations and partial updates.
type profileDB struct {
	file      *bbolt.DB
	lock      *os.File
	closeOnce sync.Once
	closeErr  error
	fields    *secrets.Box
	records   *secrets.Box
}

type profileTx struct {
	raw     *bbolt.Tx
	fields  *secrets.Box
	records *profileRecords
}

func openSystemProfile(cfg Config, access ProfileAccess) (*profileDB, []byte, error) {
	if !access.automatic() {
		return nil, nil, ErrProfileChanged
	}
	db, err := openProfileDB(cfg)
	return db, nil, err
}

func openProfileDB(cfg Config) (*profileDB, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	// A second core on the same folder would wait here; a second of that means another Poros holds the data.
	db, err := bbolt.Open(filepath.Join(cfg.DataDir, DataFile), 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		if damaged(err) {
			err = fmt.Errorf("%w: %w", ErrDataDamaged, err)
		}
		return nil, fmt.Errorf("open %s: %w", DataFile, err)
	}
	ring := cfg.Keyring
	if ring == nil {
		ring = profileKeys
	}
	box, err := keyringDataKey(db, ring)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("the data key: %w", err)
	}
	if secrets.Desktop || cfg.Keyring != nil {
		db, err = compactProfile(db)
		if err != nil {
			db.Close()
			return nil, err
		}
	}
	profile := &profileDB{file: db, fields: box}
	if err = profile.initialize(cfg.DataDir); err != nil {
		profile.Close()
		return nil, err
	}
	return profile, nil
}

func (db *profileDB) initialize(dataDir string) error {
	return db.Update(func(tx *profileTx) error {
		if err := tx.ensureBuckets(); err != nil {
			return err
		}
		if filepath.Base(db.file.Path()) == DataFile {
			meta := tx.raw.Bucket(bucketMeta)
			if meta.Get(keyProtection) != nil && meta.Get(keyPending) != nil {
				if err := meta.Delete(keyPending); err != nil {
					return err
				}
			}
		}
		return migrateSettings(tx, dataDir)
	})
}

func (tx *profileTx) ensureBuckets() error {
	if tx.records != nil {
		return nil
	}
	for _, name := range [][]byte{bucketMeta, bucketSettings, bucketGroups, bucketServers, bucketPresets, bucketTraffic, bucketOTP, bucketEndpoints} {
		if _, err := tx.raw.CreateBucketIfNotExists(name); err != nil {
			return fmt.Errorf("create bucket %s: %w", name, err)
		}
	}
	return nil
}

func (db *profileDB) View(fn func(*profileTx) error) error {
	return db.file.View(func(tx *bbolt.Tx) error {
		return db.transact(tx, fn)
	})
}

func (db *profileDB) Update(fn func(*profileTx) error) error {
	return db.file.Update(func(tx *bbolt.Tx) error {
		return db.transact(tx, fn)
	})
}

func (db *profileDB) transact(raw *bbolt.Tx, fn func(*profileTx) error) error {
	tx := &profileTx{raw: raw, fields: db.fields}
	if db.records == nil {
		return fn(tx)
	}
	records, err := readProfileRecords(raw, db.records)
	if err != nil {
		return err
	}
	tx.records = records
	if err := fn(tx); err != nil {
		return err
	}
	return records.flush()
}

func (db *profileDB) Close() error {
	db.closeOnce.Do(func() {
		db.closeErr = db.file.Close()
		if db.lock != nil {
			db.closeErr = errors.Join(db.closeErr, db.lock.Close())
		}
		db.fields, db.records = nil, nil
	})
	return db.closeErr
}

func (tx *profileTx) get(bucket, key []byte) ([]byte, error) {
	if tx.records != nil {
		return tx.records.get(bucket, key)
	}
	b := tx.raw.Bucket(bucket)
	if b == nil {
		return nil, bbolt.ErrBucketNotFound
	}
	return b.Get(key), nil
}

func (tx *profileTx) put(bucket, key, value []byte) error {
	if tx.records != nil {
		return tx.records.put(bucket, key, value)
	}
	b := tx.raw.Bucket(bucket)
	if b == nil {
		return bbolt.ErrBucketNotFound
	}
	return b.Put(key, value)
}

func (tx *profileTx) remove(bucket, key []byte) error {
	if tx.records != nil {
		return tx.records.remove(bucket, key)
	}
	b := tx.raw.Bucket(bucket)
	if b == nil {
		return bbolt.ErrBucketNotFound
	}
	return b.Delete(key)
}

func (tx *profileTx) keys(bucket []byte) iter.Seq[[]byte] {
	if tx.records != nil {
		return tx.records.keys(bucket)
	}
	return func(yield func([]byte) bool) {
		cursor := tx.raw.Bucket(bucket).Cursor()
		for key, _ := cursor.First(); key != nil; key, _ = cursor.Next() {
			if !yield(key) {
				return
			}
		}
	}
}

func (tx *profileTx) flag(key []byte) bool {
	if tx.records != nil {
		_, found := tx.records.index[string(bucketMeta)][string(key)]
		return found
	}
	bucket := tx.raw.Bucket(bucketMeta)
	return bucket != nil && bucket.Get(key) != nil
}

func (tx *profileTx) mark(key []byte, enabled bool) error {
	if !enabled {
		return tx.remove(bucketMeta, key)
	}
	return tx.put(bucketMeta, key, []byte{1})
}

func clearBucket(tx *profileTx, name []byte) error {
	if tx.records != nil {
		for key := range tx.keys(name) {
			if err := tx.remove(name, key); err != nil {
				return err
			}
		}
		return nil
	}
	if err := tx.raw.DeleteBucket(name); err != nil && !errors.Is(err, bbolt.ErrBucketNotFound) {
		return err
	}
	_, err := tx.raw.CreateBucket(name)
	return err
}
