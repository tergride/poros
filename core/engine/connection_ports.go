package engine

import (
	"errors"
	"math/rand/v2"
	"net"
	"strconv"
	"sync/atomic"

	"PorosCore/config"
	"PorosCore/internal/marker"
)

// DefaultMixedPort is the port of the local proxy.
const DefaultMixedPort = 2090

type marks []*marker.Marker

func (m marks) release() {
	for _, held := range m {
		held.Release()
	}
}

// holdMarks takes the markers of what a sing-box holds for the whole computer: the port of the local proxy and the TUN.
func holdMarks(port uint16, tun bool) (marks, error) {
	held, err := marker.Hold(marker.Port(port))
	if errors.Is(err, marker.ErrTaken) {
		return nil, failure(ReasonPortPoros, "port %d is taken by another Poros on this computer", port)
	}
	if err != nil {
		return nil, err
	}
	m := marks{held}
	if tun {
		if held, err = marker.Hold(marker.Tun); err != nil {
			m.release()
			if errors.Is(err, marker.ErrTaken) {
				return nil, tunTaken()
			}
			return nil, err
		}
		m = append(m, held)
	}
	return m, nil
}

func tunTaken() error {
	return failure(ReasonTunTaken, "another Poros on this computer, as of another Windows user, has its TUN on")
}

// portBusy tells another Poros from another program on the port of the local proxy.
func portBusy(port uint16) error {
	if marker.Taken(marker.Port(port)) {
		return failure(ReasonPortPoros, "port %d is taken by another Poros on this computer", port)
	}
	return failure(ReasonPortBusy, "port %d is taken by another program", port)
}

func portFree(address string) bool {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return false
	}
	listener.Close()
	return true
}

// The ports of the bridge to Xray: below the ranges outgoing connections take their ports from (49152 and up on
// Windows, 32768 and up on Linux), so that another core's connection cannot take the port between this check and
// Xray's start. They are handed out in turn, from a random place: a test of many servers takes hundreds at once.
const (
	bridgePortLow  = 20000
	bridgePortHigh = 32000
)

var nextBridgePort = func() *atomic.Uint32 {
	var next atomic.Uint32
	next.Store(rand.Uint32N(bridgePortHigh - bridgePortLow))
	return &next
}()

func newBridge() (config.Bridge, error) {
	for range 50 {
		port := bridgePortLow + int(nextBridgePort.Add(1)%(bridgePortHigh-bridgePortLow))
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			continue
		}
		listener.Close()
		return config.Bridge{Port: uint16(port), Username: newID(), Password: newID() + newID()}, nil
	}
	return config.Bridge{}, errors.New("no free port for the bridge to Xray")
}
