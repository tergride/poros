//go:build amd64 && (with_wintun_shared || poros_tun_service)

package guard

import (
	"errors"
	"net/netip"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PermitResolver adds a single port 53 exception to the same dynamic
// sublayer as the strict routing blocks. Both image and account must match.
func PermitResolver(engine uintptr, sublayer windows.GUID, image string, user *windows.SID, address netip.Addr, protocol uint8) error {
	if engine == 0 || sublayer == (windows.GUID{}) || image == "" || !address.IsGlobalUnicast() || address.Is4In6() || address.Zone() != "" || (protocol != ipProtoUDP && protocol != ipProtoTCP) {
		return errors.New("invalid resolver permit")
	}
	layer := layerALEAuthConnectV4
	if address.Is6() {
		layer = layerALEAuthConnectV6
	}
	id, err := appIDFromFile(image)
	if err != nil {
		return err
	}
	defer fwpmFreeMemory0(unsafe.Pointer(&id))
	app, err := appPermitForUser(id, user)
	if err != nil {
		return err
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	conditions := append(app.conditions(&pin),
		equal8(conditionIPProtocol, protocol),
		equal16(conditionIPRemotePort, 53),
		inPrefix(&pin, conditionIPRemoteAddress, netip.PrefixFrom(address, address.BitLen())),
	)
	filter := fwpmFilter0{
		displayData:         displayData("Poros direct DNS"),
		layerKey:            layer,
		subLayerKey:         sublayer,
		weight:              fwpValue0{typ: fwpUint8, value: weightApp},
		action:              fwpmAction0{typ: fwpActionPermit},
		numFilterConditions: uint32(len(conditions)),
		filterCondition:     &conditions[0],
	}
	var filterID uint64
	err = fwpmFilterAdd0(engine, &filter, &filterID)
	runtime.KeepAlive(conditions)
	return err
}
