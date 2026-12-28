package engine

import (
	"bytes"
	"errors"
	"testing"

	"PorosCore/internal/secrets"
)

func TestLegacyFieldsDependOnCredentials(t *testing.T) {
	dir := t.TempDir()
	db := &profileDB{file: profileTestFile(t, dir)}
	if err := db.initialize(dir); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	wrapped, err := secrets.Protect(key)
	if err != nil {
		t.Fatal(err)
	}
	box, err := secrets.New(key)
	if err != nil {
		t.Fatal(err)
	}
	test := func(stored []byte, password string, protected, unavailable bool) {
		t.Helper()
		record := []byte(jsonText(t, Settings{ProxyPassword: password}))
		if err := db.Update(func(tx *profileTx) error {
			if err := tx.put(bucketSettings, keySettings, record); err != nil {
				return err
			}
			if stored == nil {
				return tx.remove(bucketMeta, keyDataKey)
			}
			return tx.put(bucketMeta, keyDataKey, stored)
		}); err != nil {
			t.Fatal(err)
		}
		fields, err := legacyFields(db.file)
		if errors.Is(err, ErrKeyUnavailable) != unavailable || err != nil && !unavailable || (fields != nil) != protected {
			t.Fatal("wrong legacy profile state")
		}
		if fields != nil {
			if got, err := fields.Open(password); err != nil || got != "local" {
				t.Fatal("could not open a credential with the original DPAPI key")
			}
		}
		if err := db.View(func(tx *profileTx) error {
			if !bytes.Equal(tx.raw.Bucket(bucketMeta).Get(keyDataKey), stored) ||
				!bytes.Equal(tx.raw.Bucket(bucketSettings).Get(keySettings), record) {
				t.Error("inspecting a legacy file changed it")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	foreign := bytes.Clone(wrapped)
	foreign[len(foreign)-1] ^= 1
	test(nil, "", false, false)
	test(wrapped, "", false, false)
	test(foreign, "plain", false, false)
	test(wrapped, box.Seal("local"), true, false)
	test(foreign, box.Seal("local"), false, true)
	test(nil, box.Seal("local"), false, true)
}
