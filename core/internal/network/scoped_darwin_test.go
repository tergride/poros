//go:build darwin && cgo && !ios

package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const (
	scopedSuffix = "poros-network.invalid"
	scopedAbort  = 42
)

var scopedRoutes = [2]netip.Prefix{
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("2001:db8:2::/64"),
}

// Only documentation networks and a reserved suffix on disposable runners.
// Do not install a default route or publish a catch-all resolver here.
func TestScopedUtun(t *testing.T) {
	if os.Getenv("POROS_TEST_SCOPED_UTUN") != "1" {
		t.Skip("requires a disposable Mac")
	}
	if os.Geteuid() != 0 || os.Getenv("SUDO_UID") == "" {
		t.Fatal("expected sudo")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
	defer cancel()
	if os.Getenv("POROS_TEST_SCOPED_ABORT") == "1" {
		runScopedUtun(t, ctx, true)
		t.Fatal("session did not abort")
	}
	waitScopedDNS(t, ctx, "")
	before := scopedPaths(t, ctx)
	t.Run("abrupt-exit", func(t *testing.T) {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, self, "-test.run=^TestScopedUtun$", "-test.timeout=25s")
		cmd.Env = append(os.Environ(), "POROS_TEST_SCOPED_ABORT=1")
		cmd.Stderr = os.Stderr
		data, err := cmd.Output()
		name := strings.TrimSpace(string(data))
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != scopedAbort || !regexp.MustCompile(`^utun[0-9]+$`).MatchString(name) {
			t.Fatalf("session did not reach the simulated crash: %v, %s", err, data)
		}
		waitScopedRelease(t, ctx, name, before)
	})
	if t.Failed() {
		return
	}
	t.Run("reconnect-and-close", func(t *testing.T) {
		name := runScopedUtun(t, ctx, false)
		waitScopedRelease(t, ctx, name, before)
	})
}

func runScopedUtun(t *testing.T, ctx context.Context, abort bool) string {
	t.Helper()
	before := scopedPaths(t, ctx)
	r := Request{MTU: 1500, V4: netip.MustParsePrefix("192.0.2.1/29"), V6: netip.MustParsePrefix("2001:db8:1::1/64")}
	fd, name, err := device(r)
	if err != nil {
		t.Fatal("create test utun:", err)
	}
	defer func() {
		if fd >= 0 {
			unix.Close(fd)
		}
	}()
	var u rollback
	defer func() { u.undo() }()
	for _, p := range scopedRoutes {
		if err := addRoute(name, p); err != nil {
			t.Fatal("test route:", err)
		}
	}
	server := r.V4.Addr().Next().String()
	if err := publishDNS(server, scopedSuffix, &u); err != nil {
		t.Fatal(err)
	}
	waitScopedDNS(t, ctx, server)
	active := scopedPaths(t, ctx)
	if active.defaults != before.defaults {
		t.Fatal("default route changed during scoped session")
	}
	for i, path := range active.peers {
		if path.device != name {
			t.Fatalf("%s not routed over test utun", scopedRoutes[i])
		}
	}
	if abort {
		// Skip rollback and close to verify kernel and SystemConfiguration cleanup.
		fmt.Println(name)
		os.Exit(scopedAbort)
	}
	if err := u.undo(); err != nil {
		t.Fatal(err)
	}
	u = nil
	waitScopedDNS(t, ctx, "")
	err = unix.Close(fd)
	fd = -1
	if err != nil {
		t.Fatal(err)
	}
	return name
}

type scopedPath struct{ gateway, device string }
type scopedState struct{ defaults, peers [2]scopedPath }

func scopedPaths(t *testing.T, ctx context.Context) scopedState {
	t.Helper()
	var state scopedState
	for i, family := range []string{"-inet", "-inet6"} {
		for _, dest := range []string{"default", scopedRoutes[i].Addr().Next().String()} {
			output, err := exec.CommandContext(ctx, "/sbin/route", "-n", "get", family, dest).Output()
			// A runner without native IPv6 may have no route at all.
			var exit *exec.ExitError
			if i == 1 && ((err == nil && len(output) == 0) || (errors.As(err, &exit) && exit.ExitCode() == 1)) {
				continue
			}
			if err != nil {
				t.Fatalf("read route %s %s: %v", family, dest, err)
			}
			var path scopedPath
			for line := range strings.SplitSeq(string(output), "\n") {
				fields := strings.Fields(line)
				if len(fields) == 2 {
					switch fields[0] {
					case "interface:":
						path.device = fields[1]
					case "gateway:":
						path.gateway = fields[1]
					}
				}
			}
			if path.device == "" {
				t.Fatalf("missing route interface for %s %s", family, dest)
			}
			if dest == "default" {
				state.defaults[i] = path
			} else {
				state.peers[i] = path
			}
		}
	}
	return state
}

func waitScopedDNS(t *testing.T, ctx context.Context, server string) {
	t.Helper()
	for range 50 {
		output, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--dns").Output()
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for resolver := range strings.SplitSeq(string(output), "resolver #") {
			var domain, address string
			for line := range strings.SplitSeq(resolver, "\n") {
				key, value, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				switch strings.TrimSpace(key) {
				case "domain":
					domain = strings.TrimSuffix(strings.TrimSpace(value), ".")
				case "nameserver[0]":
					address = strings.TrimSpace(value)
				}
			}
			if domain == scopedSuffix {
				found = true
				if server != "" && address == server {
					return
				}
			}
		}
		if server == "" && !found {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("temporary resolver did not reach expected state (active: %t)", server != "")
}

func waitScopedRelease(t *testing.T, ctx context.Context, name string, before scopedState) {
	t.Helper()
	waitScopedDNS(t, ctx, "")
	for range 50 {
		all, err := net.Interfaces()
		if err != nil {
			t.Fatal(err)
		}
		present := false
		for _, iface := range all {
			if iface.Name == name {
				present = true
				break
			}
		}
		if !present && scopedPaths(t, ctx) == before {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("test utun or route changes survived close")
}
