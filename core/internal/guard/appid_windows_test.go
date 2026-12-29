package guard

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func blobText(blob *fwpByteBlob) string {
	return windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(blob.data)), blob.size/2))
}

func TestPermitPorosByItsPathInLowerCase(t *testing.T) {
	// The app ID of a connection is the path of its program in lower case.
	for _, folder := range []string{"Poros Folder", "Мои Программы Ёж", "Überprüfung"} {
		dir := filepath.Join(t.TempDir(), folder)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "PorosCore.exe")
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		appID, err := appIDFromFile(file)
		if err != nil {
			t.Fatal(err)
		}
		given := blobText(appID)
		var pin runtime.Pinner
		var permitted []string
		for _, c := range baseRules(&config{}, appPermit{id: appID}, &pin)[0].conditions {
			permitted = append(permitted, blobText(*(**fwpByteBlob)(unsafe.Pointer(&c.conditionValue.value))))
		}
		if !slices.Contains(permitted, strings.ToLower(given)) {
			t.Errorf("%s: no permit for the path in lower case, only %q", folder, permitted)
		}
		if !slices.Contains(permitted, given) {
			t.Errorf("%s: the app ID Windows gave is gone", folder)
		}
		for _, text := range permitted {
			if !strings.EqualFold(text, given) {
				t.Errorf("%s: %q is another program", folder, text)
			}
		}
		if len(slices.Compact(slices.Clone(permitted))) != len(permitted) {
			t.Errorf("%s: the same app ID twice", folder)
		}
		pin.Unpin()
		fwpmFreeMemory0(unsafe.Pointer(&appID))
	}
}

func TestInvalidAppIDCannotArmFilters(t *testing.T) {
	var backend wfpBackend
	user, err := windows.StringToSid("S-1-5-21-111-222-333-1001")
	if err != nil {
		t.Fatal(err)
	}
	var data [5]byte
	for _, invalid := range []*fwpByteBlob{nil, {size: 4}, {size: 0, data: &data[0]}, {size: 2, data: &data[0]}, {size: 5, data: &data[0]}} {
		if _, err := appPermitForUser(invalid, user); err == nil {
			t.Fatal("created a user permit for a missing or incomplete app ID")
		}
		if _, err := backend.armForApp(&config{}, nil, appPermit{id: invalid}); err == nil {
			t.Fatal("accepted a missing or incomplete app ID")
		}
	}
}

func TestAppAndTunnelPermitsAreSeparate(t *testing.T) {
	copyID := func() *fwpByteBlob {
		t.Helper()
		file := filepath.Join(t.TempDir(), "PorosCore.exe")
		if err := os.WriteFile(file, []byte("same content"), 0o644); err != nil {
			t.Fatal(err)
		}
		id, err := appIDFromFile(file)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { fwpmFreeMemory0(unsafe.Pointer(&id)) })
		return id
	}
	first, second := copyID(), copyID()
	if strings.EqualFold(blobText(first), blobText(second)) {
		t.Fatal("copies in different folders have the same app ID")
	}

	var pin runtime.Pinner
	defer pin.Unpin()
	app := baseRules(&config{}, appPermit{id: first}, &pin)[0]
	if app.action != fwpActionPermit || !slices.Equal(app.layers, aleLayers) || len(app.conditions) == 0 {
		t.Fatalf("expected a conditional app permit: %+v", app)
	}
	for _, c := range app.conditions {
		if c.fieldKey != conditionALEAppID || c.matchType != fwpMatchEqual || c.conditionValue.typ != fwpByteBlobType {
			t.Fatalf("unexpected app condition: %+v", c)
		}
		permitted := blobText(*(**fwpByteBlob)(unsafe.Pointer(&c.conditionValue.value)))
		if strings.EqualFold(permitted, blobText(second)) {
			t.Fatal("the app permit includes the other copy")
		}
	}

	if rules := tunRules(nil, &pin); len(rules) != 0 {
		t.Fatalf("tunnel permits without an adapter: %+v", rules)
	}
	tun := tunAdapter{luid: 1<<40 | 7, index: 3}
	rules := tunRules([]tunAdapter{tun}, &pin)
	if len(rules) == 0 || rules[0].action != fwpActionPermit || !slices.Equal(rules[0].layers, aleLayers) || len(rules[0].conditions) != 1 {
		t.Fatalf("expected a separate tunnel permit: %+v", rules)
	}
	c := rules[0].conditions[0]
	if c.fieldKey != conditionIPLocalInterface || c.matchType != fwpMatchEqual || c.conditionValue.typ != fwpUint64 {
		t.Fatalf("unexpected tunnel condition: %+v", c)
	}
	if got := **(**uint64)(unsafe.Pointer(&c.conditionValue.value)); got != tun.luid {
		t.Fatalf("permitted LUID %d, want %d", got, tun.luid)
	}
}
