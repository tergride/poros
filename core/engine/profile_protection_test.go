package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/secrets"
)

func profileTestFile(t *testing.T, dir string) *bbolt.DB {
	t.Helper()
	file, err := bbolt.Open(filepath.Join(dir, DataFile), 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	return file
}

func TestProfileProtection(t *testing.T) {
	dir := t.TempDir()
	file := profileTestFile(t, dir)
	const password = "test profile password"
	header, key, err := newProtection(profilePassword, password)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	db, err := header.initialize(file, key)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.initialize(dir); err != nil {
		t.Fatal(err)
	}
	if err = db.Update(func(tx *profileTx) error {
		return putJSON(tx, bucketSettings, keySettings, Settings{
			SettingsFields: SettingsFields{ProxyUsername: "test-profile-account"},
			ProxyPassword:  secrets.Prefix + "literal",
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}

	onDisk, err := os.ReadFile(filepath.Join(dir, DataFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{key, []byte(password), []byte("test-profile-account"), []byte(secrets.Prefix)} {
		if bytes.Contains(onDisk, data) {
			t.Fatal("the file contains an open credential or setting")
		}
	}
	file = profileTestFile(t, dir)
	p, err := readProtection(file)
	if err != nil || p.Mode != profilePassword {
		t.Fatal("missing password protection")
	}
	try := func(password string, session []byte, want error) {
		t.Helper()
		got, err := p.unlock(file, password, session)
		defer clear(got)
		if !errors.Is(err, want) || want == nil && !bytes.Equal(got, key) || want != nil && got != nil {
			t.Fatalf("unlock: %v, want %v", err, want)
		}
	}
	try("", nil, ErrProfileLocked)
	try("wrong", nil, ErrProfilePassword)
	try("", make([]byte, secrets.KeySize), ErrProfileLocked)
	try(password, nil, nil)
	try("", key, nil)
	if err = file.Update(func(tx *bbolt.Tx) error {
		p.Key.Memory++
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		return tx.Bucket(bucketMeta).Put(keyProtection, raw)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := readProtection(file); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal("an unsupported cost was accepted")
	}
	try("", key, ErrProfileLocked)
}

func TestProfileHeaderRejectsFallback(t *testing.T) {
	file := profileTestFile(t, t.TempDir())
	p, key, err := newProtection(profilePlain, "")
	if err != nil || key != nil {
		t.Fatal("the plain profile received a key")
	}
	if _, err := p.initialize(file, nil); err != nil {
		t.Fatal(err)
	}
	if header, err := readProtection(file); err != nil || header.Mode != profilePlain {
		t.Fatal("the plain profile was not recognized")
	}
	if _, _, err := newProtection(profilePassword, ""); err == nil {
		t.Fatal("missing password treated as consent to disable protection")
	}
	if _, _, err := newProtection(profilePlain, "unexpected"); err == nil {
		t.Fatal("password ignored in plain mode")
	}
	for _, raw := range []string{"", `{"version":1,"mode":"unknown"}`, `{"version":2,"mode":"plain"}`, `{"version":1,"mode":"password"}`} {
		if err := file.Update(func(tx *bbolt.Tx) error {
			meta := tx.Bucket(bucketMeta)
			if raw == "" {
				return meta.Delete(keyProtection)
			}
			return meta.Put(keyProtection, []byte(raw))
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := readProtection(file); !errors.Is(err, ErrKeyUnavailable) {
			t.Fatal("invalid header was accepted")
		}
	}
}
