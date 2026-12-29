package engine

import (
	"context"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/sagernet/sing-box/adapter"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/bufio"
	N "github.com/sagernet/sing/common/network"
)

// counterPair counts the bytes of one profile or one program.
type counterPair struct {
	upload, download atomic.Int64
}

// historyTracker counts the traffic of a connection by profile and by program, until the next record takes it.
type historyTracker struct {
	serverID string
	mu       sync.Mutex
	profiles map[string]*counterPair
	apps     map[string]*counterPair
}

var _ adapter.ConnectionTracker = (*historyTracker)(nil)

func newHistoryTracker(serverID string) *historyTracker {
	return &historyTracker{serverID: serverID, profiles: map[string]*counterPair{}, apps: map[string]*counterPair{}}
}

func (h *historyTracker) pair(list map[string]*counterPair, key string) *counterPair {
	pair := list[key]
	if pair == nil {
		pair = &counterPair{}
		list[key] = pair
	}
	return pair
}

// counters are those a connection counts to: its program, and the profile when it goes through the server.
func (h *historyTracker) counters(metadata adapter.InboundContext, outbound adapter.Outbound) (uploads, downloads []*atomic.Int64) {
	app := ""
	if owner := metadata.ProcessInfo; owner != nil && len(owner.ProcessPaths) > 0 {
		app = filepath.Base(owner.ProcessPaths[0])
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	pairs := []*counterPair{h.pair(h.apps, app)}
	if throughServer(outbound) {
		pairs = append(pairs, h.pair(h.profiles, h.serverID))
	}
	for _, pair := range pairs {
		uploads, downloads = append(uploads, &pair.upload), append(downloads, &pair.download)
	}
	return uploads, downloads
}

func (h *historyTracker) RoutedConnection(_ context.Context, conn net.Conn, metadata adapter.InboundContext, _ adapter.Rule, outbound adapter.Outbound) net.Conn {
	uploads, downloads := h.counters(metadata, outbound)
	return bufio.NewInt64CounterConn(conn, uploads, downloads)
}

func (h *historyTracker) RoutedPacketConnection(_ context.Context, conn N.PacketConn, metadata adapter.InboundContext, _ adapter.Rule, outbound adapter.Outbound) N.PacketConn {
	uploads, downloads := h.counters(metadata, outbound)
	return bufio.NewInt64CounterPacketConn(conn, uploads, nil, downloads, nil)
}

func (h *historyTracker) RoutedFlow(context.Context, adapter.InboundContext, adapter.Rule, adapter.Outbound) tun.FlowTracker {
	return nil
}

func takeCounters(pairs map[string]*counterPair) map[string][2]int64 {
	var counts map[string][2]int64
	for key, pair := range pairs {
		up, down := pair.upload.Swap(0), pair.download.Swap(0)
		if up == 0 && down == 0 {
			continue
		}
		if counts == nil {
			counts = make(map[string][2]int64)
		}
		counts[key] = [2]int64{up, down}
	}
	return counts
}

func (h *historyTracker) take() hourTraffic {
	if h == nil {
		return hourTraffic{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return hourTraffic{Profiles: takeCounters(h.profiles), Apps: takeCounters(h.apps)}
}
