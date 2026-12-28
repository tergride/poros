package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"PorosCore/internal/secrets"
)

type portableLegacySettings struct {
	Server        string     `json:"server"`
	ProxyPassword string     `json:"proxyPassword"`
	WARPWireGuard WARPDevice `json:"warpWireGuard"`
	WARPMASQUE    WARPDevice `json:"warpMasque"`
	FutureOption  uint64     `json:"futureOption"`
}

func writePortableLegacyProfile(t *testing.T, dir string, unused, foreign bool) portableLegacySettings {
	t.Helper()
	file := profileTestFile(t, dir)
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
	db := &profileDB{file: file, fields: box}
	if err := db.initialize(dir); err != nil {
		t.Fatal(err)
	}
	want := portableLegacySettings{Server: "selected-test-server", FutureOption: 9007199254740993}
	if !unused {
		want.ProxyPassword = "test-proxy-password"
		want.WARPWireGuard.PrivateKey = "test-device-key"
		want.WARPMASQUE.PrivateKey = "test-unsealed-key"
	}
	stored := want
	stored.ProxyPassword = box.Seal(want.ProxyPassword)
	if foreign {
		box = legacyTestBox(t, 4)
	}
	stored.WARPWireGuard.PrivateKey = box.Seal(want.WARPWireGuard.PrivateKey)
	data := []byte(jsonText(t, stored))
	if err := db.Update(func(tx *profileTx) error {
		if err := tx.put(bucketMeta, keyDataKey, wrapped); err != nil {
			return err
		}
		return tx.put(bucketSettings, keySettings, data)
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return want
}

func TestPortableLegacyMigration(t *testing.T) {
	plain := ProfileAccess{Action: "migrate", Mode: profilePlain}
	for _, tc := range []struct {
		name            string
		access          ProfileAccess
		unused, foreign bool
	}{
		{name: "plain", access: plain},
		{name: "password", access: ProfileAccess{Action: "migrate", Mode: profilePassword, Password: "test"}},
		{name: "foreign field", access: plain, foreign: true},
		{name: "unused data key", unused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			want := writePortableLegacyProfile(t, dir, tc.unused, tc.foreign)
			onDisk := func() []byte {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(dir, DataFile))
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			original := onDisk()
			stopped := func(access ProfileAccess, reason error) {
				t.Helper()
				db, session, err := openPortableDB(dir, access)
				defer clear(session)
				if db != nil {
					db.Close()
				}
				if !errors.Is(err, reason) || db != nil || len(session) != 0 || !bytes.Equal(original, onDisk()) {
					t.Fatalf("migration must stop with %v and leave the original intact", reason)
				}
			}
			if !tc.unused {
				stopped(ProfileAccess{}, ErrProfileChoice)
			}
			if tc.foreign {
				stopped(tc.access, ErrKeyUnavailable)
				return
			}

			db, session, err := openPortableDB(dir, tc.access)
			defer clear(session)
			if err != nil || db == nil {
				t.Fatalf("migration did not open the profile: %v", err)
			}
			defer db.Close()
			mode, size := profilePlain, 0
			if tc.access.Mode == profilePassword {
				mode, size = profilePassword, secrets.KeySize
			}
			header, err := readProtection(db.file)
			if err != nil || header.Mode != mode || db.fields != nil || (db.records != nil) != (size != 0) || len(session) != size {
				t.Fatal("the migrated profile has the wrong protection or session")
			}
			var got portableLegacySettings
			if err := db.View(func(tx *profileTx) error {
				_, err := getJSON(tx, bucketSettings, keySettings, &got)
				return err
			}); err != nil || got != want {
				t.Fatal("migration changed the selection, credentials or unknown settings")
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if mode == profilePassword {
				data := onDisk()
				for _, marker := range []string{want.Server, want.ProxyPassword, want.WARPWireGuard.PrivateKey,
					want.WARPMASQUE.PrivateKey, "futureOption", secrets.Prefix} {
					if bytes.Contains(data, []byte(marker)) {
						t.Fatal("the protected file contains readable legacy data")
					}
				}
			}
		})
	}
}
