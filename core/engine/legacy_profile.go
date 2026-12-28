package engine

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/secrets"
	"PorosCore/profile"
)

// Old versions created a data key even in an empty profile. Only actual
// sealed credentials require a migration decision.
func legacyFields(db *bbolt.DB) (*secrets.Box, error) {
	var stored []byte
	var protected bool
	err := db.View(func(tx *bbolt.Tx) error {
		if meta := tx.Bucket(bucketMeta); meta != nil {
			if secrets.KeyringReference(meta.Get(keyDataKey)) {
				return ErrKeyUnavailable
			}
			stored = bytes.Clone(meta.Get(keyDataKey))
		}
		return tx.ForEach(func(name []byte, bucket *bbolt.Bucket) error {
			if protected {
				return nil
			}
			cursor := bucket.Cursor()
			for key, data := cursor.First(); key != nil; key, data = cursor.Next() {
				_, sealed, err := legacyRecord(name, key, data, nil)
				if err != nil || sealed {
					protected = sealed
					return err
				}
			}
			return nil
		})
	})
	defer clear(stored)
	if err != nil || !protected {
		return nil, err
	}
	key, err := secrets.Unprotect(stored)
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	defer clear(key)
	box, err := secrets.New(key)
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	return box, nil
}

// With no box this is a read-only probe. Opening all fields is required for
// conversion: the usual partial read with Lost flags would discard credentials.
func legacyRecord(bucket, key, data []byte, box *secrets.Box) ([]byte, bool, error) {
	var paths []string
	var list, profiles bool
	switch {
	case bytes.Equal(bucket, bucketSettings) && bytes.Equal(key, keySettings):
		paths = []string{"proxyPassword", "warpWireGuard.privateKey", "warpMasque.privateKey"}
	case bytes.Equal(bucket, bucketGroups):
		paths = []string{"url"}
	case bytes.Equal(bucket, bucketOTP) && bytes.Equal(key, keyOTP):
		paths, list = []string{"secret"}, true
	case bytes.Equal(bucket, bucketServers), bytes.Equal(bucket, bucketEndpoints) && bytes.Equal(key, keyEndpoints):
		profiles, list = true, true
	default:
		return data, false, nil
	}

	var rows []legacyObject
	if list {
		if err := json.Unmarshal(data, &rows); err != nil {
			return nil, false, ErrKeyUnavailable
		}
	} else {
		rows = make([]legacyObject, 1)
		if err := json.Unmarshal(data, &rows[0]); err != nil {
			return nil, false, ErrKeyUnavailable
		}
	}
	found := false
	for _, row := range rows {
		if profiles {
			var p profile.Profile
			if err := json.Unmarshal(row["profile"], &p); err != nil {
				return nil, false, ErrKeyUnavailable
			}
			paths = paths[:0]
			for _, secret := range p.Secrets() {
				if secrets.Sealed(*secret.Value) {
					paths = append(paths, "profile."+secret.Name)
				}
			}
			if p.Custom != nil && sealedRaw(p.Custom.JSON) {
				paths = append(paths, "profile."+customSecret)
			}
		}
		for _, path := range paths {
			sealed, err := row.openField(path, box)
			if err != nil || profiles && !sealed {
				return nil, found || sealed || profiles, ErrKeyUnavailable
			}
			found = found || sealed
		}
	}
	if !found || box == nil {
		return data, found, nil
	}
	var err error
	if list {
		data, err = json.Marshal(rows)
	} else {
		data, err = json.Marshal(rows[0])
	}
	return data, true, err
}

// Only replace a declared credential. Unknown fields, including integers
// beyond float64 precision, must survive a conversion to either mode.
type legacyObject map[string]json.RawMessage

func (row legacyObject) openField(path string, box *secrets.Box) (bool, error) {
	name, rest, nested := strings.Cut(path, ".")
	raw := row[name]
	if raw == nil {
		return false, nil
	}
	if nested {
		var child legacyObject
		if err := json.Unmarshal(raw, &child); err != nil {
			return false, err
		}
		found, err := child.openField(rest, box)
		if err == nil && found && box != nil {
			row[name], err = json.Marshal(child)
		}
		return found, err
	}

	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, err
	}
	if !secrets.Sealed(value) {
		return false, nil
	}
	if box == nil {
		return true, nil
	}
	plain, err := box.Open(value)
	if err != nil {
		return true, err
	}
	if name == "json" {
		if !json.Valid([]byte(plain)) {
			return true, ErrKeyUnavailable
		}
		row[name] = json.RawMessage(plain)
	} else {
		row[name], err = json.Marshal(plain)
	}
	return true, err
}
