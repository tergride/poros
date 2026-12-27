package sysproxy

import (
	"errors"
	"maps"
	"net"
	"strconv"
)

// Only fields Poros changes belong here. In particular PAC URLs, bypass lists
// and authentication credentials must never be copied into the recovery file.
type desktopSettings map[string]string

type desktopChange struct {
	Before desktopSettings `json:"before"`
	After  desktopSettings `json:"after"`
}

type desktopBackend interface {
	read() (map[string]desktopSettings, error)
	target(port uint16) desktopSettings
	restore(current, prior desktopSettings, targets []desktopSettings) desktopSettings
	write(changes map[string]desktopChange) error
}

func (p *Proxy) target(server string) (desktopSettings, error) {
	host, port, err := net.SplitHostPort(server)
	n, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || host != "127.0.0.1" || portErr != nil || n == 0 {
		return nil, errors.New("invalid loopback proxy address")
	}
	return p.desktop.target(uint16(n)), nil
}

func (p *Proxy) desktopTarget(s saved, current desktopSettings) string {
	for _, server := range s.Targets {
		if target, err := p.target(server); err == nil && maps.Equal(current, target) {
			return server
		}
	}
	return ""
}

func (p *Proxy) applyDesktop(server string) error {
	target, err := p.target(server)
	if err != nil {
		return err
	}
	current, err := p.desktop.read()
	if err != nil {
		return err
	}
	if len(current) == 0 {
		return ErrUnsupported
	}
	previous, previousTarget := p.saved, p.applied
	next := maps.Clone(previous)
	var switched []string
	for service, settings := range current {
		item, known := previous[service]
		var active string
		if known {
			active = p.desktopTarget(item, settings)
			if active == "" {
				return errors.New("system proxy settings changed outside Poros")
			}
		} else {
			item = saved{Name: service, Settings: settings}
		}
		item.Targets = []string{server}
		if known && active != server {
			item.Targets = append(item.Targets, active)
			switched = append(switched, service)
		}
		next[service] = item
	}
	// Either target may be active after a crash during a port change.
	p.saved, p.applied = next, server
	if err := p.save(); err != nil {
		p.saved, p.applied = previous, previousTarget
		return err
	}
	changes := make(map[string]desktopChange)
	for service, settings := range current {
		if !maps.Equal(settings, target) {
			changes[service] = desktopChange{settings, target}
		}
	}
	if len(changes) > 0 {
		if err := p.desktop.write(changes); err != nil {
			return errors.Join(err, p.clearDesktop())
		}
	}
	if err := p.confirmTargets(switched); err != nil {
		return errors.Join(err, p.clearDesktop())
	}
	return nil
}

func (p *Proxy) clearDesktop() error {
	current, err := p.desktop.read()
	if err != nil {
		return err
	}
	var errs []error
	changes := make(map[string]desktopChange)
	for name, item := range p.saved {
		settings, found := current[name]
		if !found {
			errs = append(errs, errors.New("saved proxy service unavailable"))
			continue
		}
		var targets []desktopSettings
		for _, server := range item.Targets {
			if target, err := p.target(server); err == nil {
				targets = append(targets, target)
			}
		}
		restore := p.desktop.restore(settings, item.Settings, targets)
		if !maps.Equal(settings, restore) {
			changes[name] = desktopChange{settings, restore}
		} else {
			delete(p.saved, name)
		}
	}
	if len(changes) > 0 {
		if err := p.desktop.write(changes); err != nil {
			errs = append(errs, err)
		} else {
			for name := range changes {
				delete(p.saved, name)
			}
		}
	}
	return errors.Join(append(errs, p.save())...)
}
