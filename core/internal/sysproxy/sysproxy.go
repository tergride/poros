// Package sysproxy points the system proxy at Poros and gives the user's settings back: after Clear, and after a
// crash, at the next start, from a state file. The settings of another client or the user that replaced Poros's
// stay theirs.
package sysproxy

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Connection flags, as WinINet stores them.
const (
	flagDirect uint32 = 1
	flagProxy  uint32 = 2
)

// ErrUnsupported is returned where the platform has no system proxy Poros sets.
var ErrUnsupported = errors.New("the system proxy is not supported here")

// backend reaches the platform's settings. Connections are named; "" is the default one, the LAN on Windows.
type backend interface {
	// connections lists the connections, the default one first. An error still comes with the default one.
	connections() ([]string, error)
	read(connection string) (flags uint32, server string, err error)
	set(connection string, flags uint32, server string) error
	// announce tells running programs the settings changed.
	announce()
}

type saved struct {
	Name     string          `json:"name"`
	Flags    uint32          `json:"flags"`
	Server   string          `json:"server"`
	Targets  []string        `json:"targets,omitempty"`
	Settings desktopSettings `json:"settings,omitempty"`
}

type stateFile struct {
	Applied     string  `json:"applied"`
	Connections []saved `json:"connections"`
}

// Proxy is the system proxy of one data folder.
type Proxy struct {
	mu      sync.Mutex
	path    string
	backend backend
	desktop desktopBackend
	// applied is the server Poros set; saved holds what each connection had before the first Apply.
	applied string
	saved   map[string]saved
	// serves tells whether a proxy server still answers; a test replaces it.
	serves func(server string) bool
	// pending hears whether settings wait to be given back, each time the state file changes.
	pending func(bool)
	// Stop may have restored every proxy but still owe file cleanup.
	retryLoad, retryRemove bool
}

// New keeps the state in path, a file of the data folder.
func New(path string) *Proxy {
	p := newProxy(path, platformBackend())
	p.desktop = sessionBackend()
	return p
}

// Supported reports whether this session has a system proxy backend.
func (p *Proxy) Supported() bool {
	return p != nil && (p.backend != nil || p.desktop != nil)
}

func newProxy(path string, b backend) *Proxy {
	return &Proxy{path: path, backend: b, saved: map[string]saved{}, serves: stillServes}
}

// OnPending calls f with true when the state file starts holding settings to give back, and with false when it
// goes: so the platform can give them back even if no core ever starts again.
func (p *Proxy) OnPending(f func(bool)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending = f
}

// Served tells whether the proxy of a crashed run still has a server: then a core runs and the settings are its own.
func (p *Proxy) Served() bool {
	data, err := os.ReadFile(p.path)
	if err != nil {
		return false
	}
	var state stateFile
	if json.Unmarshal(data, &state) != nil || state.Applied == "" {
		return false
	}
	if p.backend == nil {
		return p.serves(state.Applied)
	}
	for _, connection := range state.Connections {
		flags, current, err := p.backend.read(connection.Name)
		if err == nil && owns(connection, state.Applied, current) && flags&flagProxy != 0 && p.serves(current) {
			return true
		}
	}
	return false
}

func owns(connection saved, applied, current string) bool {
	if len(connection.Targets) == 0 {
		return current == applied
	}
	return slices.Contains(connection.Targets, current)
}

// Apply points every connection at host:port, remembering what each had the first time.
func (p *Proxy) Apply(host string, port uint16) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.retryRecovery(); err != nil {
		return err
	}
	if p.desktop != nil {
		return p.applyDesktop(net.JoinHostPort(host, strconv.Itoa(int(port))))
	}
	if p.backend == nil {
		return ErrUnsupported
	}
	server := net.JoinHostPort(host, strconv.Itoa(int(port)))
	names, err := p.backend.connections()
	var errs []error
	if err != nil {
		errs = append(errs, err)
	}
	previous, previousTarget := p.saved, p.applied
	next := make(map[string]saved, len(previous)+len(names))
	for name, connection := range previous {
		if len(connection.Targets) == 0 {
			connection.Targets = []string{previousTarget}
		}
		next[name] = connection
	}
	var writable []string
	for _, name := range names {
		flags, current, err := p.backend.read(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		writable = append(writable, name)
		connection, known := next[name]
		if !known || flags&flagProxy == 0 || !owns(connection, previousTarget, current) {
			connection = saved{Name: name, Flags: flags, Server: current, Targets: []string{server}}
		} else if current == server {
			connection.Targets = []string{server}
		} else {
			connection.Targets = []string{current, server}
		}
		next[name] = connection
	}
	if len(writable) == 0 {
		if len(errs) == 0 {
			return ErrUnsupported
		}
		return errors.Join(errs...)
	}
	// Either the previous or intended address can be live if the process stops partway through.
	p.saved, p.applied = next, server
	if err := p.save(); err != nil {
		p.saved, p.applied = previous, previousTarget
		return errors.Join(append(errs, err)...)
	}
	var switched []string
	for _, name := range writable {
		if err := p.setAndConfirm(name, flagDirect|flagProxy, server); err != nil {
			errs = append(errs, err)
		} else if len(p.saved[name].Targets) > 1 {
			switched = append(switched, name)
		}
	}
	p.backend.announce()
	return errors.Join(append(errs, p.confirmTargets(switched))...)
}

func (p *Proxy) setAndConfirm(name string, flags uint32, server string) error {
	if err := p.backend.set(name, flags, server); err != nil {
		return err
	}
	actualFlags, actual, err := p.backend.read(name)
	if err != nil {
		return err
	}
	if actualFlags != flags || actual != server {
		return errors.New("system proxy change was not confirmed")
	}
	return nil
}

// Once a switch is confirmed, another client may take over the old address.
func (p *Proxy) confirmTargets(switched []string) error {
	if len(switched) == 0 {
		return nil
	}
	for _, name := range switched {
		item := p.saved[name]
		item.Targets = []string{p.applied}
		p.saved[name] = item
	}
	return p.save()
}

// Clear gives every connection Poros changed its settings back, unless someone changed it since.
func (p *Proxy) Clear() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.clear()
}

// Recover gives the settings back after a crash, from the state file. It must run before the first Apply, and only
// in the core that holds the data folder: another one's proxy is not this one's to clear.
func (p *Proxy) Recover() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.load(); err != nil {
		return err
	}
	return p.clear()
}

// Adopt takes over, instead of Recover, the proxy a core that stopped left pointing at Poros, for the core that
// serves it next: the settings stay, and Clear later gives back what the user had before.
func (p *Proxy) Adopt() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.load(); err != nil {
		return err
	}
	if p.pending != nil && len(p.saved) > 0 {
		p.pending(true)
	}
	return nil
}

// Active reports outstanding recovery work, not confirmation of the current OS settings.
func (p *Proxy) Active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.saved) > 0 || p.retryLoad || p.retryRemove
}

func (p *Proxy) retryRecovery() error {
	if p.retryLoad {
		return p.load()
	}
	if p.retryRemove {
		return p.save()
	}
	return nil
}

// load reads the state file into a Proxy that has applied nothing yet.
func (p *Proxy) load() (err error) {
	defer func() { p.retryLoad = err != nil }()
	if p.backend == nil && p.desktop == nil || len(p.saved) > 0 {
		return nil
	}
	data, err := os.ReadFile(p.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var state stateFile
	// A damaged file names nothing to give back; it goes either way.
	if json.Unmarshal(data, &state) != nil || state.Applied == "" || len(state.Connections) == 0 {
		return os.Remove(p.path)
	}
	p.applied = state.Applied
	for _, connection := range state.Connections {
		if (p.desktop != nil) != (connection.Settings != nil) {
			return errors.New("system proxy recovery belongs to a different platform")
		}
	}
	for _, connection := range state.Connections {
		p.saved[connection.Name] = connection
	}
	return nil
}

func (p *Proxy) clear() error {
	if err := p.retryRecovery(); err != nil {
		return err
	}
	if p.desktop != nil && len(p.saved) != 0 {
		return p.clearDesktop()
	}
	if p.backend == nil || len(p.saved) == 0 {
		return nil
	}
	var errs []error
	for name, connection := range p.saved {
		currentFlags, current, err := p.backend.read(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		// Another client or the user changed it since Apply: what is there now is theirs.
		if !owns(connection, p.applied, current) || currentFlags&flagProxy == 0 {
			delete(p.saved, name)
			continue
		}
		flags := connection.Flags | flagDirect
		// A proxy of this computer that has gone away would leave the browsers without a connection.
		if flags&flagProxy != 0 && !p.serves(connection.Server) {
			flags &^= flagProxy
		}
		if err := p.setAndConfirm(name, flags, connection.Server); err != nil {
			errs = append(errs, err)
			continue
		}
		delete(p.saved, name)
	}
	p.backend.announce()
	errs = append(errs, p.save())
	return errors.Join(errs...)
}

// save writes the state, so that a start after a crash can still give the settings back.
func (p *Proxy) save() error {
	if len(p.saved) == 0 {
		if err := os.Remove(p.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			p.retryRemove = true
			return err
		}
		p.retryRemove = false
		if p.pending != nil {
			p.pending(false)
		}
		return nil
	}
	state := stateFile{Applied: p.applied}
	for _, connection := range p.saved {
		state.Connections = append(state.Connections, connection)
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(p.path), "system-proxy-*.tmp")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err = replaceRecoveryFile(temp, p.path); err != nil {
		return err
	}
	if p.pending != nil {
		p.pending(true)
	}
	return nil
}

// stillServes checks the loopback servers of a proxy list ("host:port" or "http=host:port;https=host:port"):
// other addresses are taken as working.
func stillServes(server string) bool {
	entries := strings.FieldsFunc(server, func(r rune) bool { return r == ';' || r == ' ' || r == '\t' })
	for _, entry := range entries {
		if _, value, found := strings.Cut(entry, "="); found {
			entry = value
		}
		if _, value, found := strings.Cut(entry, "://"); found {
			entry = value
		}
		host, port, err := net.SplitHostPort(entry)
		if err != nil {
			host, port = strings.Trim(entry, "[]"), "80"
		}
		if !strings.EqualFold(host, "localhost") {
			if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
				return true
			}
		}
		if conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 300*time.Millisecond); err == nil {
			conn.Close()
			return true
		}
	}
	return len(entries) == 0
}
