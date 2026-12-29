package guard

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func appPermitTestID(folder string) *fwpByteBlob {
	path := windows.StringToUTF16(`\device\harddiskvolume1\` + folder + `\poroscore.exe`)
	return &fwpByteBlob{size: uint32(len(path) * 2), data: (*byte)(unsafe.Pointer(&path[0]))}
}

func TestAppPermitRejectsMissingOrInvalidUser(t *testing.T) {
	id := appPermitTestID("poros")
	var empty [3]uint32
	for _, user := range []*windows.SID{nil, (*windows.SID)(unsafe.Pointer(&empty))} {
		if _, err := appPermitForUser(id, user); err == nil {
			t.Fatal("accepted a missing or invalid user SID")
		}
	}
}

func TestAppPermitCombinesPathAndUser(t *testing.T) {
	for _, folder := range []string{"program files", "Программы"} {
		t.Run(folder, func(t *testing.T) { checkAppUserPermit(t, folder) })
	}
}

func checkAppUserPermit(t *testing.T, folder string) {
	t.Helper()
	user, err := windows.StringToSid("S-1-5-21-111-222-333-1001")
	if err != nil {
		t.Fatal(err)
	}
	id := appPermitTestID(folder)
	app, err := appPermitForUser(id, user)
	if err != nil {
		t.Fatal(err)
	}
	if app.user == nil || !app.user.IsValid() {
		t.Fatal("missing or invalid user security descriptor")
	}
	dacl, _, err := app.user.DACL()
	if err != nil || dacl == nil || dacl.AceCount != 1 {
		t.Fatalf("expected a single access entry: %v", err)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		t.Fatal(err)
	}
	const matchFilter = 1 // FWP_ACTRL_MATCH_FILTER
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Mask != matchFilter ||
		!user.Equals((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
		t.Fatal("the app permit must grant only the supplied user permission to match the filter")
	}

	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(id)
	pin.Pin(id.data)
	wantPaths := []string{blobText(id)}
	if lower := strings.ToLower(wantPaths[0]); lower != wantPaths[0] {
		wantPaths = append(wantPaths, lower)
	}
	check := func(permit appPermit, wantUsers int) {
		t.Helper()
		var paths []string
		index, users := -1, 0
		for i, rule := range baseRules(&config{}, permit, &pin) {
			for _, c := range rule.conditions {
				if c.fieldKey != conditionALEAppID && c.fieldKey != conditionALEUserID {
					continue
				}
				if (index != -1 && index != i) || len(rule.conditions) != len(wantPaths)+wantUsers {
					t.Fatal("the app path and user must share one ALE permit")
				}
				index = i
				if rule.action != fwpActionPermit || !slices.Equal(rule.layers, aleLayers) || c.matchType != fwpMatchEqual {
					t.Fatal("expected an exact match on the app permit's ALE layers")
				}
				blob := *(**fwpByteBlob)(unsafe.Pointer(&c.conditionValue.value))
				if c.fieldKey == conditionALEAppID {
					if c.conditionValue.typ != fwpByteBlobType || blob == nil || blob.data == nil {
						t.Fatal("the app permit lost its executable path")
					}
					paths = append(paths, blobText(blob))
				} else {
					users++
					want := unsafe.Slice((*byte)(unsafe.Pointer(app.user)), app.user.Length())
					if c.conditionValue.typ != fwpSecurityDescriptorType || blob == nil || blob.data == nil ||
						blob.size != uint32(len(want)) || !slices.Equal(unsafe.Slice(blob.data, blob.size), want) {
						t.Fatal("the ALE user condition lost its security descriptor")
					}
				}
			}
		}
		if !slices.Equal(paths, wantPaths) || users != wantUsers {
			t.Fatalf("got %q and %d users, want %q and %d users", paths, users, wantPaths, wantUsers)
		}
	}
	check(app, 1)
	check(appPermit{id: id}, 0)
}
