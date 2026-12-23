//go:build linux && !android

package network

import "testing"

func TestStalePolicyOwnership(t *testing.T) {
	const own = "17019:\tfrom all iif lo lookup 17019 proto 178\n"
	if !ownedRule([]byte(own)) {
		t.Fatal("lost tagged rule")
	}
	for _, foreign := range []string{
		"17019: from all iif lo lookup 17019",
		"17019: from all iif lo lookup 17019 proto 179",
		"17019: from all iif eth0 lookup 17019 proto 178",
		"17019: from all iif lo lookup 17019 proto 178 suppress_prefixlength 0",
		own + own,
	} {
		if ownedRule([]byte(foreign)) {
			t.Fatalf("claimed foreign policy %q", foreign)
		}
	}
}
