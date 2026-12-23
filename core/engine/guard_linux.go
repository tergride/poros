//go:build linux && !android

package engine

import (
	"errors"
	"os"
	"syscall"

	"PorosCore/internal/network"

	"github.com/sagernet/sing/common/control"
	"github.com/xtls/xray-core/transport/internet"
)

type linuxGuard struct{ window int }

func (linuxGuard) usesNetworkHelper() {}

func NewGuard(window, _ int, _, _ string) Guard {
	if window <= 1 || window != os.Getppid() || network.Status() == "" {
		return nil
	}
	return linuxGuard{window}
}

func (g linuxGuard) Find() (GuardLink, error) {
	if network.Status() != "ready" {
		return nil, nil
	}
	link, err := network.JoinGuard(g.window, false)
	if link == nil {
		return nil, err
	}
	return link, nil
}
func (g linuxGuard) Arm() (GuardLink, error) {
	if network.Status() != "ready" {
		return nil, errors.New("network helper is not ready")
	}
	return network.JoinGuard(g.window, true)
}
func (linuxGuard) ArmLocal() (LocalBlock, error) { return nil, nil }

func init() {
	_ = internet.RegisterDialerController(func(proto, address string, raw syscall.RawConn) error {
		if path := network.ProtectPath(); path != "" {
			return control.ProtectPath(path)(proto, address, raw)
		}
		return nil
	})
}
