package secrets

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
)

var errRecord = errors.New("secrets: cannot open profile record")

// The bucket length keeps the address unambiguous even for arbitrary keys.
func recordAddress(bucket, key []byte) []byte {
	address := binary.BigEndian.AppendUint64([]byte("poros profile record v1"), uint64(len(bucket)))
	address = append(address, bucket...)
	return append(address, key...)
}

// SealRecord protects the entire value, including empty data and strings
// that look like the legacy field format.
func (b *Box) SealRecord(bucket, key, plain []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, plain, recordAddress(bucket, key)), nil
}

// OpenRecord rejects a record copied to another address.
func (b *Box) OpenRecord(bucket, key, sealed []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n+b.aead.Overhead() {
		return nil, errRecord
	}
	plain, err := b.aead.Open(nil, sealed[:n], sealed[n:], recordAddress(bucket, key))
	if err != nil {
		return nil, errRecord
	}
	return plain, nil
}
