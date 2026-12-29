package guard

import (
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

func TestBlockCoversBothDirectionsAndForwarding(t *testing.T) {
	want := []windows.GUID{
		layerALEAuthConnectV4, layerALEAuthRecvAcceptV4,
		layerALEAuthConnectV6, layerALEAuthRecvAcceptV6,
		layerIPForwardV4, layerIPForwardV6,
	}
	rules := blockRules()
	if len(rules) != 1 || rules[0].action != fwpActionBlock || len(rules[0].conditions) != 0 ||
		!slices.Equal(rules[0].layers, want) {
		t.Fatalf("expected an unconditional block on all six layers: %+v", rules)
	}
}

func TestBlockVerificationRequiresAllLayers(t *testing.T) {
	for _, n := range []int{0, len(blockLayers) - 1, len(blockLayers) + 1} {
		b := &wfpBackend{blockAll: make([]uint64, n)}
		if err := b.verify(); err == nil {
			t.Fatalf("accepted %d filters", n)
		}
	}
}

func TestBlockVerificationRejectsAClosedSession(t *testing.T) {
	b := &wfpBackend{blockAll: make([]uint64, len(blockLayers))}
	if err := b.verify(); err == nil {
		t.Fatal("filter IDs outlived their session")
	}
}

func TestBlockVerificationChecksCurrentSession(t *testing.T) {
	b := &wfpBackend{provider: windows.GUID{Data1: 1}, sublayer: windows.GUID{Data1: 2}}
	want := fwpmFilter0{
		filterID: 7, providerKey: &b.provider,
		subLayerKey: b.sublayer, layerKey: layerALEAuthConnectV6,
		action: fwpmAction0{typ: fwpActionBlock},
	}
	matches := func(f *fwpmFilter0) bool { return b.matchesBlock(f, want.filterID, want.layerKey) }
	if !matches(&want) || matches(nil) {
		t.Fatal("expected only the current block to match")
	}
	for name, change := range map[string]func(*fwpmFilter0){
		"runtime ID":  func(f *fwpmFilter0) { f.filterID++ },
		"no provider": func(f *fwpmFilter0) { f.providerKey = nil },
		"other owner": func(f *fwpmFilter0) { f.providerKey = &windows.GUID{Data1: 3} },
		"sublayer":    func(f *fwpmFilter0) { f.subLayerKey = windows.GUID{Data1: 4} },
		"layer":       func(f *fwpmFilter0) { f.layerKey = layerALEAuthConnectV4 },
		"disabled":    func(f *fwpmFilter0) { f.flags = fwpmFilterFlagDisabled },
		"permit":      func(f *fwpmFilter0) { f.action.typ = fwpActionPermit },
		"conditional": func(f *fwpmFilter0) { f.numFilterConditions = 1 },
	} {
		other := want
		change(&other)
		if matches(&other) {
			t.Errorf("accepted changed %s", name)
		}
	}
}
