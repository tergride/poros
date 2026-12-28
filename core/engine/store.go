package engine

import (
	"encoding/json"
	"fmt"
)

var (
	bucketSettings = []byte("settings")
	bucketGroups   = []byte("groups")
	// bucketServers holds the servers of each group under its ID: a subscription's in the order the provider gave them.
	bucketServers = []byte("servers")
	// bucketPresets holds the user's copies of the built-in presets under their IDs.
	bucketPresets = []byte("presets")

	keySettings = []byte("settings")
)

// getJSON decodes the value over v, so fields missing in the stored value keep what v had. The secrets of servers,
// subscriptions, endpoints, codes of OTP and the settings come out open.
func getJSON(tx *profileTx, bucket, key []byte, v any) (bool, error) {
	found, err := decodeStoredJSON(tx, bucket, key, v)
	if !found || err != nil {
		return found, err
	}
	if box := tx.fields; box != nil {
		openValue(box, v)
	}
	return true, nil
}

func decodeStoredJSON(tx *profileTx, bucket, key []byte, v any) (bool, error) {
	data, err := tx.get(bucket, key)
	if err != nil || data == nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return true, fmt.Errorf("decode %s/%s: %w", bucket, key, err)
	}
	return true, nil
}

// putJSON prepares field-level protection on systems that use it. The
// transaction handles whole-record protection without changing the caller's value.
func putJSON(tx *profileTx, bucket, key []byte, v any) error {
	if box := tx.fields; box != nil {
		var err error
		if v, err = sealValue(box, v); err != nil {
			return fmt.Errorf("seal %s/%s: %w", bucket, key, err)
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return tx.put(bucket, key, data)
}

// Selection changes must preserve unknown fields and sealed credentials,
// including credentials that cannot be opened on this computer.
func storeSelection(tx *profileTx, before, after Settings) error {
	if before.Server == after.Server && before.Preset == after.Preset {
		return nil
	}
	fields := make(map[string]json.RawMessage)
	if _, err := decodeStoredJSON(tx, bucketSettings, keySettings, &fields); err != nil {
		return fmt.Errorf("read settings for selection: %w", err)
	}
	if fields == nil {
		return fmt.Errorf("missing settings for selection")
	}
	if before.Server != after.Server {
		fields["server"], _ = json.Marshal(after.Server)
	}
	if before.Preset != after.Preset {
		fields["preset"], _ = json.Marshal(after.Preset)
	}
	return putJSON(tx, bucketSettings, keySettings, fields)
}
