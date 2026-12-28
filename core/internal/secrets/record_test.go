package secrets

import (
	"bytes"
	"testing"
)

func TestBoxRecordRoundTrip(t *testing.T) {
	box := newBox(t)
	bucket, key := []byte("groups"), []byte("first")
	for name, plain := range map[string][]byte{
		"empty":   {},
		"binary":  {0, 0xff, 0x80, 1, 0},
		"literal": []byte(Prefix + "literal"),
	} {
		sealed, err := box.SealRecord(bucket, key, plain)
		if err != nil {
			t.Fatalf("%s: seal: %v", name, err)
		}
		if again, err := box.SealRecord(bucket, key, plain); err != nil || bytes.Equal(again, sealed) {
			t.Errorf("%s: sealing the same record twice did not produce distinct values", name)
		}
		if opened, err := box.OpenRecord(bucket, key, sealed); err != nil || !bytes.Equal(opened, plain) {
			t.Errorf("%s: the record did not round-trip", name)
		}
	}
}

func TestBoxRejectsInvalidRecord(t *testing.T) {
	box := newBox(t)
	bucket, key := []byte("groups"), []byte("first")
	sealed, err := box.SealRecord(bucket, key, []byte("test record"))
	if err != nil || len(sealed) == 0 {
		t.Fatal("could not seal the test record")
	}
	changed := bytes.Clone(sealed)
	changed[len(changed)/2] ^= 1
	for _, tc := range []struct {
		name                string
		box                 *Box
		bucket, key, record []byte
	}{
		{"another bucket", box, []byte("servers"), key, sealed},
		{"another record", box, bucket, []byte("second"), sealed},
		{"changed data", box, bucket, key, changed},
		{"truncated", box, bucket, key, sealed[:len(sealed)-1]},
		{"empty input", box, bucket, key, nil},
		{"another data key", newBox(t), bucket, key, sealed},
	} {
		if opened, err := tc.box.OpenRecord(tc.bucket, tc.key, tc.record); err == nil || len(opened) != 0 {
			t.Errorf("%s: expected an error and no plaintext", tc.name)
		}
	}
}
