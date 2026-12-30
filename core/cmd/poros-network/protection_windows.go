//go:build windows && amd64 && poros_tun_service

package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"PorosCore/internal/guard"
	"PorosCore/internal/marker"
	"PorosCore/internal/network"
	"PorosCore/internal/tunpkg"

	"golang.org/x/sys/windows"
)

// A window may keep protection across multiple TUN leases and worker
// processes. Capturing or removing the block must serialize with both
// attaching a new adapter and confirming removal of the preceding one.
type protection struct {
	mu      sync.Mutex
	window  *tunpkg.Window
	primary *guard.ServiceBlock
	second  *secondary
	link    *guardLease
	tunnel  *lease
}

type guardLease struct {
	owner *protection
	lost  chan struct{}
}

func (l *guardLease) Lost() <-chan struct{} { return l.lost }

func (p *protection) invalidate() {
	if p.link != nil {
		close(p.link.lost)
		p.link = nil
	}
}

func (l *guardLease) Disarm() error {
	p := l.owner
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.link != l {
		return network.ErrCleanup
	}
	if p.tunnel != nil {
		return network.ErrBusy
	}
	p.invalidate()
	if err := p.second.disarm(); err != nil {
		p.second.close()
		p.second = nil
		return err
	}
	p.second = nil
	return p.releasePrimary()
}

func (p *protection) releasePrimary() error {
	if p.primary != nil {
		if err := p.primary.Disarm(); err != nil {
			return err
		}
		p.primary = nil
	}
	if p.window != nil {
		p.window.Close()
		p.window = nil
	}
	return nil
}

// When the service ends, drop the secondary control pipe, never the
// surviving block. The independent owner also observes the window directly.
func (p *protection) detach() {
	p.invalidate()
	p.second.close()
	p.second = nil
	_ = p.releasePrimary()
}

func (p *protection) watch(ctx context.Context) {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			p.mu.Lock()
			p.detach()
			p.mu.Unlock()
			return
		case <-tick.C:
			p.mu.Lock()
			if p.window != nil && !p.window.Alive() {
				p.detach()
			} else if p.link != nil && (!p.second.alive() || p.primaryGone()) {
				p.invalidate()
			}
			p.mu.Unlock()
		}
	}
}

func (p *protection) primaryGone() bool {
	if p.primary == nil {
		return true
	}
	select {
	case <-p.primary.Lost():
		return true
	default:
		return false
	}
}

func (p *protection) verify() error {
	if p.window == nil || !p.window.Alive() || !p.second.alive() || p.primaryGone() {
		return network.ErrService
	}
	if err := p.primary.Verify(); err != nil {
		return err
	}
	return p.second.verify()
}

func (p *protection) busy() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.window != nil || p.tunnel != nil
}

func (p *protection) join(ctx context.Context, pkg *tunpkg.Package, peer *tunpkg.Peer, start bool) (network.GuardLease, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil {
		return nil, network.ErrService
	}
	if p.window != nil && !p.window.Alive() {
		p.detach()
	}
	secondaryHeld := marker.Taken(marker.Block)
	if p.window == nil && !secondaryHeld && !start {
		return nil, nil
	}
	window, err := peer.Window()
	if err != nil {
		return nil, err
	}
	defer func() {
		if p.window != window {
			window.Close()
		}
	}()
	if p.window != nil && p.window.ID() != window.ID() {
		if !start {
			return nil, nil
		}
		return nil, network.ErrBusy
	}
	if p.link != nil {
		if p.verify() == nil {
			return p.link, nil
		}
		p.invalidate()
	}
	if p.tunnel != nil {
		return nil, network.ErrBusy
	}
	if !p.second.alive() {
		p.second.close()
		p.second, err = joinSecondary(ctx, window.ID(), !secondaryHeld)
		if err != nil {
			if !start && errors.Is(err, network.ErrBusy) && p.window == nil {
				return nil, nil
			}
			return nil, err
		}
	}
	if p.window == nil {
		p.window = window
	}
	if p.primaryGone() {
		if p.primary != nil {
			if err := p.primary.Disarm(); err != nil {
				return nil, err
			}
		}
		p.primary, err = guard.ArmWorker(pkg.Core(), p.window.User())
		if err != nil {
			return nil, err
		}
	}
	if err := p.verify(); err != nil {
		p.second.close()
		p.second = nil
		return nil, err
	}
	p.link = &guardLease{owner: p, lost: make(chan struct{})}
	return p.link, nil
}

func (p *protection) reserve(l *lease) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tunnel != nil {
		return network.ErrBusy
	}
	if !l.request.Guarded {
		if p.window != nil || marker.Taken(marker.Block) {
			return network.ErrBusy
		}
	} else {
		if p.link == nil || p.window == nil {
			return network.ErrUnsupported
		}
		w, err := l.peer.Window()
		if err != nil {
			return err
		}
		defer w.Close()
		if w.ID() != p.window.ID() {
			return network.ErrBusy
		}
		if err = p.verify(); err != nil {
			p.invalidate()
			return err
		}
		l.protection = p.link
	}
	p.tunnel = l
	return nil
}

func (p *protection) allow(l *lease) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tunnel != l || p.link != l.protection {
		return network.ErrService
	}
	if p.link == nil {
		return nil
	}
	if err := p.primary.SetTunnel(l.adapter.ID); err != nil {
		return err
	}
	if err := p.second.setTunnel(l.adapter.ID); err != nil {
		p.invalidate()
		return err
	}
	return p.confirm()
}

func (p *protection) confirm() error {
	if err := p.verify(); err != nil {
		p.invalidate()
		return err
	}
	return nil
}

func (p *protection) check(l *lease) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tunnel != l || p.link != l.protection {
		return network.ErrService
	}
	if p.link == nil {
		return nil
	}
	return p.confirm()
}

func (p *protection) clear(l *lease) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tunnel != l {
		return network.ErrCleanup
	}
	var err error
	if l.protection != nil && l.adapter != nil {
		if !p.primaryGone() {
			err = p.primary.SetTunnel(windows.GUID{})
		}
		if p.second.alive() {
			err = errors.Join(err, p.second.setTunnel(windows.GUID{}))
		}
	}
	if err != nil {
		p.invalidate()
	}
	return err
}

func (p *protection) released(l *lease) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tunnel == l {
		p.tunnel = nil
	}
}
