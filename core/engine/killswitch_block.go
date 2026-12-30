package engine

import (
	"errors"
	"log"
)

// Guard keeps a system block outside the core so its replacement can rejoin it.
type Guard interface {
	// Find joins the block that is on for this window; it is nil without one.
	Find() (GuardLink, error)
	// Arm starts or joins the block. errGuardUnconfirmed requires a lookup on Stop.
	Arm() (GuardLink, error)
}

// GuardLink is the core's line to a block that is on.
type GuardLink interface {
	// Lost is closed when the channel goes away. The window may still own a block.
	Lost() <-chan struct{}
	Reason() string
	// Disarm turns the block off.
	Disarm() error
	// Close lets go of the block and leaves it on.
	Close() error
}

var errGuardUnconfirmed = errors.New("the kill switch control channel is unconfirmed")

// errGuardTaken is a block of Windows that another Poros on the computer holds: two blocks would shut out each other's
// Poros.
var errGuardTaken = errors.New("another Poros on this computer, as of another Windows user, holds a block of Windows")

// armBlock starts or joins system protection. The caller holds the connection lifecycle.
func (e *Engine) armBlock() error {
	e.ks.mu.Lock()
	on, closed := e.ks.link != nil, e.ks.closed
	e.ks.mu.Unlock()
	if on {
		return nil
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
		if errors.Is(err, errGuardTaken) {
			reason = ReasonKillSwitchTaken
		}
		e.failKillSwitch(reason, err)
		return failure(reason, "%v", err)
	}
	e.ks.mu.Lock()
	e.holdLink(link)
	e.ks.mu.Unlock()
	return nil
}

// holdLink makes link the block of this core and follows it; the caller holds ks.mu.
func (e *Engine) holdLink(link GuardLink) {
	log.Print("kill switch: the system block is on")
	e.ks.link = link
	e.ks.guardUnknown = false
	e.ks.releaseErr = nil
	e.ks.failure, e.ks.failureText = "", ""
	e.announceKillSwitch()
	go e.watchLink(link)
}

func (e *Engine) watchLink(link GuardLink) {
	<-link.Lost()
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
	e.announceKillSwitch()
	e.ks.mu.Unlock()
	log.Printf("kill switch: lost contact with the guard: %s", reason)
}

// disarmBlock turns the system block off. The caller holds the lifecycle.
func (e *Engine) disarmBlock() error {
	e.ks.mu.Lock()
	link := e.ks.link
	e.ks.link = nil
	retry := e.ks.guardUnknown || e.ks.releaseErr != nil
	e.ks.mu.Unlock()
	if link == nil && !retry {
		return nil
	}
	log.Print("kill switch: turning the system block off")
	var err error
	if retry && link == nil {
		// The old control channel was closed. Only look up this window's guard, never start a new one.
		if e.guard == nil {
			err = errors.New("system kill switch unavailable")
		} else {
			link, err = e.guard.Find()
		}
	}
	if err == nil && link != nil {
		err = link.Disarm()
		if err != nil {
			_ = link.Close()
		}
	}
	if err != nil {
		log.Printf("kill switch: %v", err)
	}
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	e.ks.guardUnknown = false
	e.ks.releaseErr = err
	e.announceKillSwitch()
	return err
}
