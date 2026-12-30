//go:build (linux && !android) || (darwin && !ios)

package engine

import (
	"bytes"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/sysproxy"
)

func TestTunSubnetConflict(t *testing.T) {
	v4 := netip.MustParsePrefix("172.19.1.1/24")
	v6 := netip.MustParsePrefix("fdfe:dcba:9877::1/96")
	for _, tc := range []struct {
		assigned string
		conflict bool
	}{
		{"172.19.0.2/16", true},
		{"172.19.1.99/32", true},
		{"172.19.2.1/24", false},
		{"fdfe:dcba:9877::2/128", true},
		{"fdfe:dcba:9877::1:0:0/96", false},
	} {
		ip, network, err := net.ParseCIDR(tc.assigned)
		if err != nil {
			t.Fatal(err)
		}
		network.IP = ip
		if conflictsWithTun([]net.Addr{network}, v4, v6) != tc.conflict {
			t.Errorf("incorrect conflict for %s", tc.assigned)
		}
	}
}

func TestUnavailableKeyIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	db, err := bbolt.Open(filepath.Join(dir, DataFile), 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	saved := []byte{99, 1, 2, 3}
	err = db.Update(func(tx *bbolt.Tx) error {
		bucket, err := tx.CreateBucket(bucketMeta)
		if err != nil {
			return err
		}
		return bucket.Put(keyDataKey, saved)
	})
	if err != nil {
		t.Fatal(err)
	}
	if box, err := keyringDataKey(db, profileKeys); box != nil || !errors.Is(err, ErrKeyUnavailable) {
		t.Fatalf("unexpected result for an unavailable key: %v", err)
	}
	if err := db.View(func(tx *bbolt.Tx) error {
		if !bytes.Equal(tx.Bucket(bucketMeta).Get(keyDataKey), saved) {
			return errors.New("the original key record changed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestUnavailableDesktopModes(t *testing.T) {
	e, states := openConnectionTest(t)
	// No desktop session. A stored request must not silently become a local-only connection.
	e.sysProxy = &sysproxy.Proxy{}
	if info := e.Info(); info.CanElevate || info.TunSupported || info.SystemProxySupported ||
		info.TunRequiresElevation || info.TunStrictRouteSupported || info.NativeGuard || info.WindowsFirewallPrompt || info.SystemProxyWinInet {
		t.Fatal("unexpected capabilities without a network helper or proxy backend")
	}
	settings, err := e.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.KillSwitch = KillSwitchOff
	for _, reason := range []string{ReasonTunUnavailable, ReasonSystemProxyUnavailable} {
		settings.Tun = reason == ReasonTunUnavailable
		settings.SystemProxy = reason == ReasonSystemProxyUnavailable
		if _, err := e.SetSettings(settings); err != nil {
			t.Fatal(err)
		}
		e.StartConnection()
		if got := waitState(t, states); got.State != ConnectionIdle || got.Error != reason {
			t.Fatalf("want idle with %s, got %+v", reason, got)
		}
		after, err := e.Settings()
		if err != nil || after.Tun != settings.Tun || after.SystemProxy != settings.SystemProxy {
			t.Fatalf("saved modes changed after failed start: %v", err)
		}
	}
}
