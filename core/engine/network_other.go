//go:build (!linux && !darwin) || android || ios

package engine

import (
	"PorosCore/internal/boxbox"
	"context"
	"errors"
)

func (*runningConnection) openTunnel(context.Context, []byte, func(*boxbox.Box)) error {
	return errors.New("network helper unavailable")
}
