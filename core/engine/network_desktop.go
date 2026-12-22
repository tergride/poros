//go:build (linux && !android) || (darwin && !ios)

package engine

import (
	"context"

	"PorosCore/internal/boxbox"
	"PorosCore/internal/boxmain"
)

func (r *runningConnection) openTunnel(ctx context.Context, config []byte, created func(*boxbox.Box)) error {
	box, cancel, session, err := boxmain.CreateNetwork(ctx, config, created)
	if err != nil {
		return err
	}
	r.box, r.cancel, r.network = box, cancel, session
	return nil
}
