//go:build !amd64 || !poros_tun_service

package engine

import (
	"fmt"
	"log"
	"path/filepath"
	"time"

	"PorosCore/config"
	"PorosCore/internal/guard"
	"PorosCore/internal/marker"
)

// How long the marker of a block may outlive the guard of this window that turned it off.
const (
	guardGoneWait = 2 * time.Second
	guardGonePoll = 100 * time.Millisecond
)

type windowsGuard struct {
	hostPID  int
	hostUser string
	logPath  string
	pending  *guard.Pending
}

// NewGuard is scoped to the lifetime of a single Poros window.
func NewGuard(hostPID int, hostUser, dataDir string) Guard {
	if hostPID <= 0 {
		return nil
	}
	return &windowsGuard{
		hostPID: hostPID, hostUser: hostUser, logPath: filepath.Join(dataDir, "logs", "guard.log"),
	}
}

func (g *windowsGuard) Find() (GuardLink, error) {
	return guardResult(guard.Find(g.hostPID))
}

func guardResult(link *guard.Link, err error) (GuardLink, error) {
	switch guard.ErrorCode(err) {
	case guard.CodePrivilege:
		return nil, fmt.Errorf("%w: %w", errGuardRights, err)
	case guard.CodeTaken:
		return nil, fmt.Errorf("%w: %w", errGuardTaken, err)
	case guard.CodeUnconfirmed:
		return nil, fmt.Errorf("%w: %w", errGuardUnconfirmed, err)
	}
	if link == nil {
		return nil, err
	}
	return link, nil
}

// config lets the local network through, all but its DNS: private addresses stay out of the TUN, and a printer or
// a NAS would be cut off otherwise.
func (g *windowsGuard) config() guard.Config {
	return guard.Config{AllowLAN: true, TunName: config.TunName}
}

func (g *windowsGuard) ArmLocal() (LocalBlock, error) {
	if !elevated() {
		return nil, nil
	}
	block, err := guard.ArmLocal(g.config())
	if err != nil {
		return nil, err
	}
	return block, nil
}

func (g *windowsGuard) setStandby(want bool) {
	if !want && g.pending != nil {
		g.pending.Close()
		g.pending = nil
	}
	if want && g.pending == nil && elevated() {
		pending, err := guard.Prepare(g.hostPID, g.hostUser, g.logPath, g.config())
		if err != nil {
			// A normal start still has to arm and confirm both blocks before connecting.
			log.Printf("kill switch: could not prepare the guard: %v", err)
			return
		}
		g.pending = pending
	}
}

func (g *windowsGuard) Arm() (GuardLink, error) {
	if link, err := g.Find(); link != nil || err != nil {
		g.setStandby(false)
		return link, err
	}
	// This window has no block of its own, so a block there is another Poros's: asking for rights would not help. The
	// guard of this window that has just turned its block off may still be exiting, so the marker gets a moment.
	for wait := guardGoneWait; marker.Taken(marker.Block); wait -= guardGonePoll {
		if wait <= 0 {
			return nil, errGuardTaken
		}
		time.Sleep(guardGonePoll)
	}
	if !elevated() {
		return nil, errGuardRights
	}
	if pending := g.pending; pending != nil {
		g.pending = nil
		return guardResult(pending.Arm())
	}
	return guardResult(guard.Start(g.hostPID, g.hostUser, g.logPath, g.config()))
}
