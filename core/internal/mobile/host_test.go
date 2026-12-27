package mobile

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"PorosCore/engine"
)

type testKeys struct {
	id     string
	key    []byte
	locked bool
	writes int
}

func (k *testKeys) Put(id string, key []byte) error {
	if k.locked {
		return engine.ErrKeyUnavailable
	}
	k.id, k.key = id, bytes.Clone(key)
	k.writes++
	return nil
}

func (k *testKeys) Get(id string) ([]byte, error) {
	if k.locked || id != k.id {
		return nil, engine.ErrKeyUnavailable
	}
	return bytes.Clone(k.key), nil
}

func TestSharedProfile(t *testing.T) {
	dir := t.TempDir()
	var host Host
	defer host.Close()
	keys := new(testKeys)
	check := func() {
		result, err := host.Info(dir, keys)
		if err != nil {
			t.Error(err)
			return
		}
		var info engine.AppInfo
		if err := json.Unmarshal(result, &info); err != nil || info.SingBox == "" || info.Xray == "" || info.DataDir != dir {
			t.Error("invalid app.info response", err)
		}
	}
	var calls sync.WaitGroup
	for range 6 {
		calls.Go(check)
	}
	calls.Wait()
	if _, err := host.Info(t.TempDir(), keys); err == nil {
		t.Fatal("opened a second profile while active")
	}
	for range 2 {
		if err := host.Close(); err != nil {
			t.Fatal(err)
		}
	}
	check()
	if keys.writes != 1 {
		t.Fatal("expected a single profile key")
	}
}

func TestKeyFailureDoesNotReplaceProfile(t *testing.T) {
	dir := t.TempDir()
	var host Host
	defer host.Close()
	keys := &testKeys{locked: true}
	if _, err := host.Info(dir, keys); !errors.Is(err, engine.ErrKeyUnavailable) {
		t.Fatalf("first write: %v", err)
	}
	keys.locked = false
	if _, err := host.Info(dir, keys); err != nil {
		t.Fatal(err)
	}
	if err := host.Close(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []*testKeys{{locked: true}, {}, {id: keys.id, key: make([]byte, len(keys.key))}} {
		if _, err := host.Info(dir, bad); !errors.Is(err, engine.ErrKeyUnavailable) || bad.writes != 0 {
			t.Fatalf("failed to protect existing profile: %v", err)
		}
	}
	if _, err := host.Info(dir, keys); err != nil || keys.writes != 1 {
		t.Fatalf("could not reopen original profile: %v", err)
	}
}
