package netmon

import (
	"testing"

	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/control"
)

type testMonitor struct {
	tun.DefaultInterfaceMonitor
	route *control.Interface
}

func (m testMonitor) DefaultInterface() *control.Interface { return m.route }

func TestOfflineRequiresAMonitor(t *testing.T) {
	original := monitor
	defer func() { monitor = original }()
	monitor = nil
	if Offline() {
		t.Fatal("an unavailable monitor cannot confirm a lost route")
	}
	monitor = testMonitor{}
	if !Offline() {
		t.Fatal("a missing route went unnoticed")
	}
	monitor = testMonitor{route: &control.Interface{Name: "test"}}
	if Offline() {
		t.Fatal("the route is back")
	}
}
