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
	// previous is the window that installed the update this one started after, 0 without one.
	previous int
	logPath  string
	pending  *guard.Pending
}

// NewGuard is the kill switch of the Poros window hostPID of the account hostUser, "" when that is this core's, whose
// guard writes its log next to the core's; it takes over the block the window previous left for an update. It is nil
// without a window.
func NewGuard(hostPID, previous int, hostUser, dataDir string) Guard {
	if hostPID <= 0 {
		return nil
	}
	return &windowsGuard{
		hostPID: hostPID, hostUser: hostUser, previous: previous, logPath: filepath.Join(dataDir, "logs", "guard.log"),
	}
}

// Find joins the block of this window, or the one the window before an update left for it. A block of the release
// before goes on until this release has rights to put its own in place.
func (g *windowsGuard) Find() (GuardLink, error) {
	link, err := guard.Find(g.hostPID)
	if link == nil && err == nil && g.previous > 0 {
		if link, err = guard.Adopt(g.previous, g.hostPID); link != nil {
			log.Print("kill switch: took over the block of Windows the Poros before the update left")
		}
	}
	if link == nil {
		return nil, err
	}
	if link.Outdated() && elevated() {
		return g.renew(link)
	}
	return link, nil
}

// renew puts a block of this release in place of the outdated one: the rules are then this release's, and the
// program file of the old one is free for the next update. Should that fail, the old block goes on.
func (g *windowsGuard) renew(outdated *guard.Link) (GuardLink, error) {
	outdated.Close()
	link, err := guard.Replace(g.hostPID, g.hostUser, g.logPath, g.config())
	if err == nil {
		log.Print("kill switch: the block of Windows of this release took the place of the one before the update")
		return link, nil
	}
	log.Printf("kill switch: the block of Windows of the release before stays: %v", err)
	if kept, findErr := guard.Find(g.hostPID); kept != nil {
		return kept, nil
	} else if findErr != nil {
		err = findErr
	}
	return nil, err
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
	var link *guard.Link
	var err error
	if pending := g.pending; pending != nil {
		g.pending = nil
		link, err = pending.Arm()
	} else {
		link, err = guard.Start(g.hostPID, g.hostUser, g.logPath, g.config())
	}
	switch guard.ErrorCode(err) {
	case guard.CodePrivilege:
		return nil, fmt.Errorf("%w: %v", errGuardRights, err)
	case guard.CodeTaken:
		return nil, fmt.Errorf("%w: %v", errGuardTaken, err)
	}
	if link == nil {
		return nil, err
	}
	return link, nil
}
