package guard

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

type appPermit struct {
	id   *fwpByteBlob
	user *windows.SECURITY_DESCRIPTOR
}

func validateAppID(appID *fwpByteBlob) error {
	if appID == nil || appID.data == nil || appID.size < 4 || appID.size%2 != 0 {
		return fmt.Errorf("invalid WFP application ID")
	}
	return nil
}

func appPermitForUser(id *fwpByteBlob, user *windows.SID) (appPermit, error) {
	if err := validateAppID(id); err != nil {
		return appPermit{}, err
	}
	if user == nil || !user.IsValid() {
		return appPermit{}, fmt.Errorf("invalid WFP user SID")
	}
	// Grant FWP_ACTRL_MATCH_FILTER only to the verified process account.
	sd, err := windows.SecurityDescriptorFromString("O:SYG:SYD:P(A;;0x1;;;" + user.String() + ")")
	if err != nil {
		return appPermit{}, fmt.Errorf("WFP application user: %w", err)
	}
	return appPermit{id: id, user: sd}, nil
}

func (app appPermit) conditions(pin *runtime.Pinner) []fwpmFilterCondition0 {
	conditions := appConditions(app.id, pin)
	if app.user != nil {
		// The user must match in addition to either spelling of the image path.
		pin.Pin(app.user)
		blob := &fwpByteBlob{size: app.user.Length(), data: (*uint8)(unsafe.Pointer(app.user))}
		pin.Pin(blob)
		conditions = append(conditions, condition(conditionALEUserID, fwpMatchEqual, fwpSecurityDescriptorType, uintptr(unsafe.Pointer(blob))))
	}
	return conditions
}

func selfAppID() (*fwpByteBlob, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("locate the PorosCore executable: %w", err)
	}
	appID, err := appIDFromFile(self)
	if err != nil {
		return nil, fmt.Errorf("resolve the app ID of %s: %w", self, err)
	}
	return appID, nil
}

func appIDFromFile(path string) (*fwpByteBlob, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var appID *fwpByteBlob
	if err = fwpmGetAppIdFromFileName0(name, &appID); err != nil {
		return nil, err
	}
	return appID, nil
}

var procRtlDowncaseUnicodeChar = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlDowncaseUnicodeChar")

// appConditions match PorosCore by its app ID. That is the path in lower case, and FwpmGetAppIdFromFileName0 lowers
// ASCII alone: a folder such as "Мои программы" keeps its capitals. So the ID Windows gave goes along with the one
// lowered by the case table of NTFS and the kernel; both name the same file.
func appConditions(appID *fwpByteBlob, pin *runtime.Pinner) []fwpmFilterCondition0 {
	given := unsafe.Slice((*uint16)(unsafe.Pointer(appID.data)), appID.size/2)
	lower := make([]uint16, len(given))
	for i, unit := range given {
		r1, _, _ := procRtlDowncaseUnicodeChar.Call(uintptr(unit))
		lower[i] = uint16(r1)
	}
	conditions := []fwpmFilterCondition0{condition(conditionALEAppID, fwpMatchEqual, fwpByteBlobType, uintptr(unsafe.Pointer(appID)))}
	if slices.Equal(given, lower) {
		return conditions
	}
	pin.Pin(&lower[0])
	blob := &fwpByteBlob{size: appID.size, data: (*uint8)(unsafe.Pointer(&lower[0]))}
	pin.Pin(blob)
	// Conditions on one field match when any of them does.
	return append(conditions, condition(conditionALEAppID, fwpMatchEqual, fwpByteBlobType, uintptr(unsafe.Pointer(blob))))
}
