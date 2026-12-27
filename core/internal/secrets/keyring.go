package secrets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"runtime"
)

const (
	Desktop              = runtime.GOOS == "linux" || runtime.GOOS == "darwin"
	RequiresKeyring      = Desktop || runtime.GOOS == "android"
	schemeKeyring   byte = 2
)

var errKeyring = errors.New("profile key unavailable in the system key store")

// A random data key is identified by its fingerprint so a retry can reuse a
// previously saved item. The fingerprint also detects a wrong key on retrieval.
type Keyring interface {
	Put(id string, key []byte) error
	Get(id string) ([]byte, error)
}

func KeyringReference(blob []byte) bool { return len(blob) > 0 && blob[0] == schemeKeyring }

func LegacyKey(blob []byte) bool {
	return len(blob) == KeySize+1 && blob[0] == schemeNone
}

func StoreKey(ring Keyring, key []byte) ([]byte, error) {
	if ring == nil || len(key) != KeySize {
		return nil, errKeyring
	}
	sum := sha256.Sum256(key)
	ref := append([]byte{schemeKeyring}, sum[:]...)
	if err := ring.Put(hex.EncodeToString(sum[:]), key); err != nil {
		return nil, errKeyring
	}
	check, err := LoadKey(ring, ref)
	clear(check)
	if err != nil {
		return nil, err
	}
	return ref, nil
}

func LoadKey(ring Keyring, ref []byte) ([]byte, error) {
	if ring == nil || len(ref) != sha256.Size+1 || ref[0] != schemeKeyring {
		return nil, errKeyring
	}
	key, err := ring.Get(hex.EncodeToString(ref[1:]))
	sum := sha256.Sum256(key)
	if err != nil || len(key) != KeySize || !bytes.Equal(sum[:], ref[1:]) {
		clear(key)
		return nil, errKeyring
	}
	return key, nil
}
