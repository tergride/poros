//go:build linux && !android

package engine

import (
	"os"
	"syscall"

	"PorosCore/internal/network"

	"github.com/sagernet/sing/common/control"
	"github.com/xtls/xray-core/transport/internet"
)

func NewGuard(window int, _, _ string) Guard {
	if window <= 1 || window != os.Getppid() || network.Status() == "" {
		return nil
	}
	return networkGuard{window}
}

func init() {
	_ = internet.RegisterDialerController(func(proto, address string, raw syscall.RawConn) error {
		if path := network.ProtectPath(); path != "" {
			return control.ProtectPath(path)(proto, address, raw)
		}
		return nil
	})
}
