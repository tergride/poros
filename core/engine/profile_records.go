package engine

import (
	"encoding/binary"
	"encoding/json"
	"iter"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/secrets"
)

var (
	bucketProtected = []byte("protected")
	keyDirectory    = []byte("directory")
)

// IDs can come from an imported backup. Keep them inside an authenticated
// directory and use unrelated numeric slots as the only visible record keys.
type profileDirectory map[string]map[string]uint64

type profileRecords struct {
	contents *bbolt.Bucket
	box      *secrets.Box
	header   []byte
	index    profileDirectory
	dirty    bool
}

func newProfileRecords(tx *bbolt.Tx, box *secrets.Box, header []byte) error {
	b, err := tx.CreateBucket(bucketProtected)
	if err != nil {
		return err
	}
	records := profileRecords{contents: b, box: box, header: header, index: make(profileDirectory), dirty: true}
	return records.flush()
}

func readProfileRecords(tx *bbolt.Tx, box *secrets.Box) (*profileRecords, error) {
	b, meta := tx.Bucket(bucketProtected), tx.Bucket(bucketMeta)
	if b == nil || meta == nil {
		return nil, ErrKeyUnavailable
	}
	header := meta.Get(keyProtection)
	plain, err := box.OpenRecord(bucketProtected, header, b.Get(keyDirectory))
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	defer clear(plain)
	var index profileDirectory
	if json.Unmarshal(plain, &index) != nil || index == nil {
		return nil, ErrKeyUnavailable
	}
	return &profileRecords{contents: b, box: box, header: header, index: index}, nil
}

// The directory and the values it addresses commit in the same transaction.
func (r *profileRecords) flush() error {
	if !r.dirty {
		return nil
	}
	plain, err := json.Marshal(r.index)
	if err != nil {
		return err
	}
	defer clear(plain)
	sealed, err := r.box.SealRecord(bucketProtected, r.header, plain)
	if err != nil {
		return err
	}
	return r.contents.Put(keyDirectory, sealed)
}

func recordSlot(id uint64) []byte {
	return binary.BigEndian.AppendUint64(nil, id)
}

func (r *profileRecords) get(bucket, key []byte) ([]byte, error) {
	id, ok := r.index[string(bucket)][string(key)]
	if !ok {
		return nil, nil
	}
	value, err := r.box.OpenRecord(bucket, key, r.contents.Get(recordSlot(id)))
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	if value == nil {
		value = []byte{}
	}
	return value, nil
}

func (r *profileRecords) put(bucket, key, value []byte) error {
	if len(key) == 0 || !utf8.Valid(key) || !utf8.Valid(bucket) {
		return ErrKeyUnavailable
	}
	sealed, err := r.box.SealRecord(bucket, key, value)
	if err != nil {
		return err
	}
	table := r.index[string(bucket)]
	if table == nil {
		table = make(map[string]uint64)
		r.index[string(bucket)] = table
	}
	id, ok := table[string(key)]
	if !ok {
		id, err = r.contents.NextSequence()
		if err != nil {
			return err
		}
		if id == 0 || r.contents.Get(recordSlot(id)) != nil {
			return ErrKeyUnavailable
		}
		table[string(key)] = id
		r.dirty = true
	}
	return r.contents.Put(recordSlot(id), sealed)
}

func (r *profileRecords) remove(bucket, key []byte) error {
	table := r.index[string(bucket)]
	id, ok := table[string(key)]
	if !ok {
		return nil
	}
	if err := r.contents.Delete(recordSlot(id)); err != nil {
		return err
	}
	delete(table, string(key))
	r.dirty = true
	return nil
}

func (r *profileRecords) keys(bucket []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		for _, key := range slices.Sorted(maps.Keys(r.index[string(bucket)])) {
			if !yield([]byte(key)) {
				return
			}
		}
	}
}
