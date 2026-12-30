//go:build ((!linux && !darwin) || android || ios) && !(windows && amd64 && poros_tun_service)

package engine

import (
	"context"
	"errors"

	"PorosCore/internal/boxbox"
)

func (*runningConnection) openTunnel(context.Context, *connectionConfig, bool, func(*boxbox.Box)) error {
	return errors.New("network helper unavailable")
}
