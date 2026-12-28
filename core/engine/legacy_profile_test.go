package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"PorosCore/internal/secrets"
)

func legacyTestBox(t *testing.T, seed byte) *secrets.Box {
	t.Helper()
	box, err := secrets.New(bytes.Repeat([]byte{seed}, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func TestLegacyRecord(t *testing.T) {
	box := legacyTestBox(t, 1)
	label := jsonText(t, box.Seal("display name"))
	const custom = `{"type":"direct","future":9007199254740993}`
	seal := strings.NewReplacer(
		`"protected"`, jsonText(t, box.Seal("protected")),
		custom, jsonText(t, box.Seal(custom)),
	)
	group := []byte("g")
	for _, tc := range []struct {
		bucket, key []byte
		plain       string
	}{
		{bucketGroups, group, `{"id":"g","name":` + label + `,"url":"protected","future":{"url":` + label + `}}`},
		{bucketOTP, keyOTP, `[{"secret":"plain"},{"secret":"protected","counter":9007199254740993}]`},
		{bucketSettings, keySettings, `{"proxyPassword":"protected","warpWireGuard":{"privateKey":"plain"},"warpMasque":{"privateKey":"protected"}}`},
		{bucketServers, group, `[
			{"profile":{"type":"trojan","name":` + label + `,"trojan":{"password":"protected","future":true}}},
			{"profile":{"type":"custom","custom":{"json":` + custom + `}}}
		]`},
		{bucketEndpoints, keyEndpoints, `[{"profile":{"type":"wireguard","wireguard":{"private_key":"protected","pre_shared_key":"plain"}}}]`},
	} {
		t.Run(string(tc.bucket), func(t *testing.T) {
			stored := seal.Replace(tc.plain)
			scanned, found, err := legacyRecord(tc.bucket, tc.key, []byte(stored), nil)
			if err != nil || !found || string(scanned) != stored {
				t.Fatal("the scan missed credentials or changed the record")
			}
			opened, found, err := legacyRecord(tc.bucket, tc.key, scanned, box)
			if err != nil || !found {
				t.Fatal("could not open the legacy credentials")
			}
			decode := func(data []byte) any {
				t.Helper()
				var value any
				dec := json.NewDecoder(bytes.NewReader(data))
				dec.UseNumber()
				if !json.Valid(data) || dec.Decode(&value) != nil {
					t.Fatal("invalid record JSON")
				}
				return value
			}
			if !reflect.DeepEqual(decode(opened), decode([]byte(tc.plain))) {
				t.Fatal("opening the record changed its contents")
			}
			if _, found, err := legacyRecord(tc.bucket, tc.key, opened, nil); err != nil || found {
				t.Fatal("the scan treated unrelated fields as protected credentials")
			}
		})
	}
}

func TestLegacyRecordRejectsMixedKeys(t *testing.T) {
	box, other := legacyTestBox(t, 1), legacyTestBox(t, 2)
	data := []byte(jsonText(t, Settings{
		ProxyPassword: box.Seal("local"),
		WARPWireGuard: WARPDevice{PrivateKey: other.Seal("foreign")},
	}))
	opened, found, err := legacyRecord(bucketSettings, keySettings, data, box)
	if !found || !errors.Is(err, ErrKeyUnavailable) || len(opened) != 0 {
		t.Fatal("a foreign credential must reject the entire record")
	}
}
