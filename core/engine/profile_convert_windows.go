package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sagernet/bbolt"
	"golang.org/x/sys/windows"
)

const pendingPrefix = ".poros-profile-"

// Never rewrite sensitive data in place: bbolt may keep unreferenced pages
// with plaintext. Commit only after every live record survives a second read.
func replaceProfile(name string, source *profileDB, mode, password string) ([]byte, error) {
	header, key, err := newProtection(mode, password)
	if err != nil {
		return nil, err
	}
	err = stageAndPublish(name, source, header, key)
	if err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}

func stageAndPublish(name string, source *profileDB, header profileProtection, key []byte) error {
	file, err := os.CreateTemp(filepath.Dir(name), pendingPrefix+"*.pending")
	if err != nil {
		return err
	}
	path := file.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(path)
		}
	}()
	if err := file.Close(); err != nil {
		return err
	}
	next, err := bbolt.Open(path, 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		return err
	}
	err = writeReplacement(next, source, header, key)
	if err = errors.Join(err, next.Close()); err != nil {
		return err
	}
	if source != nil {
		if err = source.Close(); err != nil {
			return err
		}
	}
	from, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if source != nil {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	if err = windows.MoveFileEx(from, to, flags); err != nil {
		return err
	}
	committed = true
	return nil
}

func writeReplacement(file *bbolt.DB, source *profileDB, header profileProtection, key []byte) error {
	next, err := header.initialize(file, key)
	if err != nil {
		return err
	}
	dir := filepath.Dir(file.Path())
	if err := next.Update(func(tx *profileTx) error {
		if err := tx.ensureBuckets(); err != nil {
			return err
		}
		return tx.raw.Bucket(bucketMeta).Put(keyPending, []byte(filepath.Base(file.Path())))
	}); err != nil {
		return err
	}
	if source != nil {
		if err := source.View(func(src *profileTx) error {
			return src.copyAndVerify(next)
		}); err != nil {
			return err
		}
		if err := next.initialize(dir); err != nil {
			return err
		}
	}
	check, err := readProtection(file)
	if err != nil || check.Mode != header.Mode {
		return ErrKeyUnavailable
	}
	return file.Sync()
}

func (tx *profileTx) copyAndVerify(next *profileDB) error {
	if err := next.Update(func(dst *profileTx) error {
		return tx.eachRecord(func(bucket, key, value []byte) error {
			if dst.records == nil && dst.raw.Bucket(bucket) == nil {
				if _, err := dst.raw.CreateBucket(bucket); err != nil {
					return err
				}
			}
			return dst.put(bucket, key, value)
		})
	}); err != nil {
		return err
	}
	return next.View(func(dst *profileTx) error {
		return tx.eachRecord(func(bucket, key, value []byte) error {
			got, err := dst.get(bucket, key)
			if err != nil || got == nil || !bytes.Equal(value, got) {
				return ErrKeyUnavailable
			}
			return nil
		})
	})
}

func (tx *profileTx) eachRecord(fn func(bucket, key, data []byte) error) error {
	if tx.records != nil {
		for name := range tx.records.index {
			bucket := []byte(name)
			for key := range tx.keys(bucket) {
				value, err := tx.get(bucket, key)
				if err != nil {
					return err
				}
				if err := fn(bucket, key, value); err != nil {
					return err
				}
			}
		}
		return nil
	}

	return tx.raw.ForEach(func(name []byte, bucket *bbolt.Bucket) error {
		return bucket.ForEach(func(key, value []byte) error {
			if value == nil {
				return ErrKeyUnavailable
			}
			if bytes.Equal(name, bucketMeta) && (bytes.Equal(key, keyDataKey) ||
				bytes.Equal(key, keyProtection) || bytes.Equal(key, keyPending)) {
				return nil
			}
			if tx.fields != nil {
				var err error
				value, _, err = legacyRecord(name, key, value, tx.fields)
				if err != nil {
					return err
				}
			}
			return fn(name, key, value)
		})
	})
}

// A pending file is never authoritative. Remove only a recognized staging
// file while holding the folder lock, without following a link.
func discardPending(name string) error {
	dir := filepath.Dir(name)
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range files {
		base := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasPrefix(base, pendingPrefix) || !strings.HasSuffix(base, ".pending") {
			continue
		}
		if _, err := strconv.ParseUint(strings.TrimSuffix(base[len(pendingPrefix):], ".pending"), 10, 64); err != nil {
			continue
		}
		path := filepath.Join(dir, base)
		file, err := readProfileFile(path)
		if err != nil {
			continue
		}
		var ours bool
		err = file.View(func(tx *bbolt.Tx) error {
			meta := tx.Bucket(bucketMeta)
			ours = meta != nil && bytes.Equal(meta.Get(keyPending), []byte(base))
			return nil
		})
		if err = errors.Join(err, file.Close()); err != nil {
			return err
		}
		if ours {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	return nil
}
