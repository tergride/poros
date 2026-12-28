package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"PorosCore/internal/secrets"
)

func TestPortableProtectionCycle(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Исходный профиль [1]")
	move := func(name string) {
		t.Helper()
		next := filepath.Join(root, name)
		if err := os.Rename(dir, next); err != nil {
			t.Fatal(err)
		}
		dir = next
	}
	data := []struct{ bucket, key, value []byte }{
		{bucketSettings, keySettings, []byte(`{"server":"chosen-id","proxyPassword":"poros:sec:1:literal","unknown":1234567890123456789}`)},
		{bucketSettings, keyDeviceID, []byte("portable-device-id")},
		{bucketGroups, []byte("imported-group-name"), []byte(`{"url":"https://provider.invalid/token"}`)},
		{bucketServers, []byte("imported-group-name"), []byte(`[{"profile":{"name":"portable-profile","server":"address.invalid"}}]`)},
		{bucketEndpoints, keyEndpoints, []byte(`[{"id":"portable-endpoint"}]`)},
		{bucketPresets, []byte("private-preset"), []byte(`{"name":"private-rule"}`)},
		{bucketOTP, keyOTP, []byte(`[{"secret":"otp-data","counter":9007199254740993}]`)},
		{bucketTraffic, []byte("chosen-id"), []byte(`{"sent":2303467}`)},
		{bucketMeta, keyResumeServer, []byte("chosen-id")},
	}
	read := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, DataFile))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	open := func(access ProfileAccess, protected bool) (*profileDB, []byte) {
		t.Helper()
		db, session, err := openPortableDB(dir, access)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			clear(session)
			db.Close()
		})
		if db.fields != nil || (db.records != nil) != protected || (len(session) == secrets.KeySize) != protected {
			t.Fatal("wrong protection mode")
		}
		return db, session
	}
	check := func(access ProfileAccess, protected bool) []byte {
		t.Helper()
		db, session := open(access, protected)
		if err := db.View(func(tx *profileTx) error {
			for _, row := range data {
				got, err := tx.get(row.bucket, row.key)
				if err != nil || !bytes.Equal(got, row.value) {
					t.Fatalf("changed record in %s", row.bucket)
				}
			}
			if !tx.flag(keyKillSwitchNotice) {
				t.Fatal("missing migration notice")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		raw := read()
		for _, marker := range []string{"chosen-id", "portable-device-id", "provider.invalid", "imported-group-name",
			"portable-profile", "address.invalid", "portable-endpoint", "private-preset", "private-rule", "otp-data", "poros:sec:1:literal"} {
			if bytes.Contains(raw, []byte(marker)) == protected {
				t.Fatal("the current file still contains data from its previous mode")
			}
		}
		return session
	}
	reject := func(access ProfileAccess, want error) {
		t.Helper()
		before := read()
		db, session, err := openPortableDB(dir, access)
		if db != nil {
			db.Close()
		}
		if !errors.Is(err, want) || db != nil || len(session) != 0 || !bytes.Equal(before, read()) {
			t.Fatalf("rejected open changed the file or returned the wrong error: %v", err)
		}
	}

	db, _ := open(ProfileAccess{}, false)
	if other, _, err := openPortableDB(dir, ProfileAccess{}); err == nil {
		other.Close()
		t.Fatal("another core could use the folder")
	}
	if err := db.Update(func(tx *profileTx) error {
		for _, row := range data {
			if err := tx.put(row.bucket, row.key, row.value); err != nil {
				return err
			}
		}
		return tx.mark(keyKillSwitchNotice, true)
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	move("Открытый профиль [2]")
	check(ProfileAccess{}, false)
	reject(ProfileAccess{Action: "migrate", Mode: profilePassword, Password: "different"}, ErrProfileChanged)
	first := check(ProfileAccess{Action: "change", Mode: profilePassword, Password: "first"}, true)
	move("Защищённый профиль [3]")
	reject(ProfileAccess{}, ErrProfileLocked)
	reject(ProfileAccess{Action: "unlock", Password: "wrong"}, ErrProfilePassword)
	reject(ProfileAccess{Action: "change", Mode: profilePlain}, ErrProfileLocked)
	check(ProfileAccess{Session: first}, true)
	check(ProfileAccess{Action: "unlock", Password: "first"}, true)
	second := check(ProfileAccess{Action: "change", Session: first, Mode: profilePassword, Password: "second"}, true)
	reject(ProfileAccess{Session: first}, ErrProfileLocked)
	reject(ProfileAccess{Action: "unlock", Password: "first"}, ErrProfilePassword)
	check(ProfileAccess{Action: "unlock", Password: "second"}, true)
	check(ProfileAccess{Action: "change", Session: second, Mode: profilePlain}, false)
	reject(ProfileAccess{Session: second}, ErrProfileChanged)
	check(ProfileAccess{}, false)
}
