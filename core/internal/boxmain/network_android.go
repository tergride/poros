package boxmain

import (
	"net"
	"slices"
	"sync"

	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/control"
	"github.com/sagernet/sing/common/x/list"
)

// Android supplies link updates to the service. In particular, WireGuard needs
// a monitor even before the first link is available to its UDP sockets.
type AndroidNetwork struct {
	mu        sync.Mutex
	current   *control.Interface
	listeners list.List[tun.DefaultInterfaceUpdateCallback]
	owned     []string
}

func (*AndroidNetwork) Start() error             { return nil }
func (*AndroidNetwork) Close() error             { return nil }
func (*AndroidNetwork) OverrideAndroidVPN() bool { return false }
func (*AndroidNetwork) AndroidVPNEnabled() bool  { return false }

func (m *AndroidNetwork) DefaultInterface() *control.Interface {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

func (m *AndroidNetwork) Update(name string, index, mtu int) {
	var next *control.Interface
	if name != "" && index > 0 {
		next = &control.Interface{Name: name, Index: index, MTU: mtu, Flags: net.FlagUp}
	}
	m.mu.Lock()
	m.current = next
	callbacks := m.listeners.Array()
	m.mu.Unlock()
	// Callbacks can read DefaultInterface and reset the transport.
	for _, notify := range callbacks {
		notify(next, 0)
	}
}

func (m *AndroidNetwork) RegisterCallback(callback tun.DefaultInterfaceUpdateCallback) *list.Element[tun.DefaultInterfaceUpdateCallback] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listeners.PushBack(callback)
}

func (m *AndroidNetwork) UnregisterCallback(element *list.Element[tun.DefaultInterfaceUpdateCallback]) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listeners.Remove(element)
}

func (m *AndroidNetwork) RegisterMyInterface(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.owned = append(m.owned, name)
}

func (m *AndroidNetwork) MyInterfaces() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.owned)
}
