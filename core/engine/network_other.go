//go:build (!linux && !darwin) || android || ios

package engine

import (
	"context"
	"errors"

	"PorosCore/internal/boxbox"
)

func (*runningConnection) openTunnel(context.Context, []byte, bool, func(*boxbox.Box)) error {
	return errors.New("network helper unavailable")
}
