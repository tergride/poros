package guard

import "testing"

func TestTunAlias(t *testing.T) {
	const name = "poros-net"
	for _, test := range []struct {
		alias string
		want  bool
	}{
		{"poros-net", true},
		{"POROS-Net", true},
		{"Poros-Net 2", true},
		{"poros-net 0", true},
		{"poros-net 008", true},
		{"poros-net 65535", true},
		{"poros-net 65536", false},
		{"", false},
		{"poros-ne", false},
		{"poros-lan", false},
		{"poros-lan 2", false},
		{"other-poros-net", false},
		{"poros-net2", false},
		{"poros-net ", false},
		{"poros-net  2", false},
		{"poros-net\t2", false},
		{"poros-net 2 ", false},
		{"poros-net +2", false},
		{"poros-net -2", false},
		{"poros-net 0x2", false},
		{"poros-net 2a", false},
		{"poros-net backup", false},
	} {
		if got := isTunAlias(test.alias, name); got != test.want {
			t.Errorf("isTunAlias(%q, %q) = %t, want %t", test.alias, name, got, test.want)
		}
	}
}
