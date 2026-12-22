//go:build linux && !android

package sysproxy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type gnome struct{}

func sessionBackend() desktopBackend {
	for _, path := range []string{"/usr/bin/gsettings", "/usr/bin/dconf"} {
		if _, err := exec.LookPath(path); err != nil {
			return nil
		}
	}
	for _, desktop := range strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
		if strings.EqualFold(desktop, "GNOME") && os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
			return gnome{}
		}
	}
	return nil
}

const gnomeProxy = "org.gnome.system.proxy"

var protocols = []string{"http", "https", "ftp", "socks"}

func (gnome) target(port uint16) desktopSettings {
	values := desktopSettings{
		"mode": "'manual'", "use-same-proxy": "false",
		"http.enabled": "true", "http.use-authentication": "false",
	}
	for _, proto := range protocols {
		values[proto+".host"] = "'127.0.0.1'"
		values[proto+".port"] = strconv.Itoa(int(port))
	}
	return values
}

func (g gnome) read() (map[string]desktopSettings, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	values := g.target(0)
	for field := range values {
		schema, key := gnomeProxy, field
		if proto, child, found := strings.Cut(field, "."); found {
			schema, key = schema+"."+proto, child
		}
		out, err := exec.CommandContext(ctx, "/usr/bin/gsettings", "get", schema, key).Output()
		if err != nil {
			return nil, fmt.Errorf("read GNOME proxy %s: %w", field, err)
		}
		values[field] = strings.TrimSpace(string(out))
	}
	if _, err := g.keyfile(values); err != nil {
		return nil, err
	}
	return map[string]desktopSettings{gnomeProxy: values}, nil
}

func (gnome) restore(current, prior desktopSettings, targets []desktopSettings) desktopSettings {
	result := maps.Clone(current)
	for _, target := range targets {
		if maps.Equal(current, target) {
			return prior
		}
		// If another program has changed the mode or a particular protocol,
		// leave it alone and retire only endpoints still pointing to Poros.
		for _, proto := range protocols {
			host, port := proto+".host", proto+".port"
			if current[host] != target[host] || current[port] != target[port] {
				continue
			}
			result[host], result[port] = prior[host], prior[port]
			if proto == "http" {
				for _, field := range []string{"http.enabled", "http.use-authentication"} {
					if current[field] == target[field] {
						result[field] = prior[field]
					}
				}
			}
		}
	}
	return result
}

var hostValue = regexp.MustCompile(`^'[a-zA-Z0-9._:%\[\]-]*'$`)

// dconf load changes the selected fields together. Reconstruct the key file
// from an allowlist even when the previous settings came from disk.
func (g gnome) keyfile(v desktopSettings) (string, error) {
	invalid := errors.New("invalid GNOME proxy settings")
	if len(v) != len(g.target(0)) {
		return "", invalid
	}
	switch v["mode"] {
	case "'none'", "'manual'", "'auto'":
	default:
		return "", invalid
	}
	for _, key := range []string{"use-same-proxy", "http.enabled", "http.use-authentication"} {
		if v[key] != "true" && v[key] != "false" {
			return "", invalid
		}
	}
	var data strings.Builder
	fmt.Fprintf(&data, "[/]\nmode=%s\nuse-same-proxy=%s\n", v["mode"], v["use-same-proxy"])
	for _, proto := range protocols {
		host, port := v[proto+".host"], v[proto+".port"]
		n, err := strconv.ParseUint(port, 10, 16)
		if !hostValue.MatchString(host) || err != nil || port != strconv.Itoa(int(n)) {
			return "", invalid
		}
		fmt.Fprintf(&data, "\n[%s]\nhost=%s\nport=%s\n", proto, host, port)
		if proto == "http" {
			fmt.Fprintf(&data, "enabled=%s\nuse-authentication=%s\n", v["http.enabled"], v["http.use-authentication"])
		}
	}
	return data.String(), nil
}

func (g gnome) write(changes map[string]desktopChange) error {
	change, ok := changes[gnomeProxy]
	if !ok || len(changes) != 1 {
		return ErrUnsupported
	}
	data, err := g.keyfile(change.After)
	if err != nil {
		return err
	}
	current, err := g.read()
	if err != nil {
		return err
	}
	if !maps.Equal(current[gnomeProxy], change.Before) {
		return errors.New("GNOME proxy settings changed outside Poros")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/dconf", "load", "/system/proxy/")
	cmd.Stdin = strings.NewReader(data)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("write GNOME proxy: %w", err)
	}
	actual, err := g.read()
	if err != nil {
		return err
	}
	if !maps.Equal(actual[gnomeProxy], change.After) {
		return errors.New("GNOME proxy change was not applied")
	}
	return nil
}
