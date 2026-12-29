package engine

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"time"
)

// Guard keeps a system block outside the core so its replacement can rejoin it.
type Guard interface {
	// Find joins the block that is on for this window; it is nil without one.
	Find() (GuardLink, error)
	// Arm starts or joins the block. errGuardUnconfirmed requires a lookup on Stop.
	Arm() (GuardLink, error)
	// ArmLocal mirrors the guard's rules in this core, or returns nil without rights.
	ArmLocal() (LocalBlock, error)
}

// LocalBlock covers a guard restart. Only an independent guard can protect a core restart.
type LocalBlock interface {
	Lost() <-chan struct{}
	// After a failed release, retry checks the original session.
	Disarm() error
}

// GuardLink is the core's line to a block that is on.
type GuardLink interface {
	// Lost is closed when the channel goes away. The window may still own a block.
	Lost() <-chan struct{}
	Reason() string
	// Compatible tells whether the block lets out the packets WinDivert sends on; Changed has a value after that
	// changed.
	Compatible() bool
	Changed() <-chan struct{}
	// Disarm turns the block off.
	Disarm() error
	// Close lets go of the block and leaves it on.
	Close() error
}

var errGuardRights = errors.New("the kill switch needs administrator rights")
var errGuardUnconfirmed = errors.New("the kill switch control channel is unconfirmed")

// errGuardTaken is a block of Windows that another Poros on the computer holds: two blocks would shut out each other's
// Poros.
var errGuardTaken = errors.New("another Poros on this computer, as of another Windows user, holds a block of Windows")

// rearmInterval spaces the attempts to bring back a block that went away, so that one that keeps failing, as while
// the firewall service restarts, is not tried in a loop.
const rearmInterval = 30 * time.Second

// syncStandby runs under the connection lifecycle. An idle guard has no link
// and must never count as protection.
func (e *Engine) syncStandby(settings Settings) {
	g, ok := e.guard.(interface{ setStandby(bool) })
	if !ok {
		return
	}
	e.ks.mu.Lock()
	free := !e.ks.closed && !e.ks.mayHaveSystemBlock()
	e.ks.mu.Unlock()
	g.setStandby(free && settings.Tun && settings.KillSwitch == KillSwitchConnected &&
		(e.conn.running == nil || !e.conn.running.tun))
}

// armBlock starts or joins system protection. The caller holds the connection lifecycle.
func (e *Engine) armBlock() error {
	e.ks.mu.Lock()
	on, closed := e.ks.link != nil, e.ks.closed
	e.ks.mu.Unlock()
	if on {
		return e.armLocalBlock()
	}
	var link GuardLink
	err := errors.New("system kill switch unavailable")
	switch {
	case closed:
		err = errors.New("the core is closing")
	case e.guard != nil:
		if _, ok := e.guard.(pfPermission); ok {
			e.ks.mu.Lock()
			e.ks.activating = true
			e.announceKillSwitch()
			e.ks.mu.Unlock()
		}
		link, err = e.guard.Arm()
		e.ks.mu.Lock()
		e.ks.activating = false
		e.ks.mu.Unlock()
	}
	if err != nil {
		reason := ReasonKillSwitchFailed
		switch {
		case errors.Is(err, errGuardRights):
			reason = ReasonKillSwitchNeedsElevation
		case errors.Is(err, errGuardTaken):
			reason = ReasonKillSwitchTaken
		}
		e.failKillSwitch(reason, err)
		return failure(reason, "%v", err)
	}
	e.ks.mu.Lock()
	e.holdLink(link)
	e.ks.mu.Unlock()
	return e.armLocalBlock()
}

// The guard must own the block first, so another Poros cannot acquire it while
// this core is starting. Keep the same local session across guard restarts.
func (e *Engine) armLocalBlock() error {
	e.ks.mu.Lock()
	on := e.ks.local != nil
	pending := e.ks.pendingLocal != nil
	e.ks.mu.Unlock()
	if pending {
		return failure(ReasonKillSwitchReleaseFailed, "local block removal is not confirmed")
	}
	if on {
		return nil
	}
	local, err := e.guard.ArmLocal()
	if err != nil {
		e.failKillSwitch(ReasonKillSwitchFailed, fmt.Errorf("local block: %w", err))
		e.ks.mu.Lock()
		e.scheduleRearm()
		e.ks.mu.Unlock()
		return failure(ReasonKillSwitchFailed, "local block: %v", err)
	}
	if local == nil {
		return nil
	}
	e.ks.mu.Lock()
	e.ks.local = local
	if e.ks.link != nil {
		e.ks.failure, e.ks.failureText = "", ""
	}
	e.announceKillSwitch()
	e.ks.mu.Unlock()
	go e.watchLocalBlock(local)
	return nil
}

func (e *Engine) watchLocalBlock(local LocalBlock) {
	<-local.Lost()
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	if e.ks.local != local {
		return
	}
	e.ks.local = nil
	if err := local.Disarm(); err != nil {
		e.ks.pendingLocal = local
		e.ks.localReleaseErr = err
		e.announceKillSwitch()
		return
	}
	e.ks.failure, e.ks.failureText = ReasonKillSwitchFailed, "the local block of Windows went away"
	e.announceKillSwitch()
	e.scheduleRearm()
}

// holdLink makes link the block of this core and follows it; the caller holds ks.mu.
func (e *Engine) holdLink(link GuardLink) {
	log.Print("kill switch: the system block is on")
	e.ks.link = link
	e.ks.guardUnknown = false
	e.ks.linkReleaseErr = nil
	e.ks.failure, e.ks.failureText = "", ""
	e.announceKillSwitch()
	go e.watchLink(link)
}

// watchLink follows a block until it goes away and tells the changes of its mode. One that was turned off or let go
// is no longer the core's link; one that failed comes back.
func (e *Engine) watchLink(link GuardLink) {
	for lost := false; !lost; {
		select {
		case <-link.Lost():
			lost = true
		case <-link.Changed():
			e.ks.mu.Lock()
			if e.ks.link == link {
				e.announceKillSwitch()
			}
			e.ks.mu.Unlock()
		}
	}
	e.ks.mu.Lock()
	if e.ks.link != link {
		e.ks.mu.Unlock()
		return
	}
	e.ks.link = nil
	e.ks.guardUnknown = true
	reason := link.Reason()
	if reason == "" {
		reason = "lost the kill switch control channel"
	}
	e.ks.failure, e.ks.failureText = ReasonKillSwitchFailed, reason
	// Never retry a privileged prompt in a loop.
	if !e.helperGuard() {
		e.scheduleRearm()
	}
	e.announceKillSwitch()
	e.ks.mu.Unlock()
	log.Printf("kill switch: lost contact with the guard: %s", reason)
}

// scheduleRearm tries to bring the block back at once, or once rearmInterval has passed since the last try, and
// again the same way while the tries fail and the connection still wants the block. The caller holds ks.mu.
func (e *Engine) scheduleRearm() {
	if e.ks.closed || e.ks.rearm != nil {
		return
	}
	var wait time.Duration
	if !e.ks.rearmed.IsZero() {
		wait = max(0, cmp.Or(e.ks.rearmEvery, rearmInterval)-e.now().Sub(e.ks.rearmed))
	}
	e.ks.rearm = time.AfterFunc(wait, func() {
		e.ks.mu.Lock()
		e.ks.rearm = nil
		e.ks.rearmed = e.now()
		closed := e.ks.closed
		e.ks.mu.Unlock()
		if !closed && e.rearmBlock() {
			e.ks.mu.Lock()
			e.scheduleRearm()
			e.ks.mu.Unlock()
		}
	})
}

// rearmBlock turns the block back on for a connection that runs with TUN under the kill switch. It tells whether
// the block is still wanted and did not come back.
func (e *Engine) rearmBlock() bool {
	e.conn.lifecycle.Lock()
	defer e.conn.lifecycle.Unlock()
	settings, err := e.Settings()
	running := e.conn.running
	if err != nil || settings.KillSwitch == KillSwitchOff || running == nil {
		return false
	}
	// A pending TUN setting takes effect on reconnect. A refusal without rights
	// still needs the block while it waits for its TUN.
	if !running.tun && !(running.refusing && settings.Tun) {
		return false
	}
	return e.armBlock() != nil
}

// disarmBlock turns the system block off. The caller holds the lifecycle.
func (e *Engine) disarmBlock() error {
	e.ks.mu.Lock()
	link := e.ks.link
	e.ks.link = nil
	local := e.ks.local
	e.ks.local = nil
	if local == nil {
		local = e.ks.pendingLocal
	}
	retry := e.ks.guardUnknown || e.ks.linkReleaseErr != nil
	e.ks.mu.Unlock()
	if link == nil && local == nil && !retry {
		return nil
	}
	log.Print("kill switch: turning the system block off")
	var localErr error
	if local != nil {
		localErr = local.Disarm()
	}
	var linkErr error
	if retry && link == nil {
		// The old control channel was closed. Only look up this window's guard, never start a new one.
		if e.guard == nil {
			linkErr = errors.New("system kill switch unavailable")
		} else {
			link, linkErr = e.guard.Find()
		}
	}
	if linkErr == nil && link != nil {
		linkErr = link.Disarm()
		if linkErr != nil {
			_ = link.Close()
		}
	}
	err := errors.Join(linkErr, localErr)
	if err != nil {
		log.Printf("kill switch: %v", err)
	}
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	e.ks.pendingLocal = nil
	if localErr != nil {
		e.ks.pendingLocal = local
	}
	e.ks.guardUnknown = false
	e.ks.linkReleaseErr, e.ks.localReleaseErr = linkErr, localErr
	e.announceKillSwitch()
	return err
}
