//go:build linux && !android

package network

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	directory    = "/var/lib/poros-network"
	bundled      = "/usr/lib/poros/PorosNetwork"
	pkexec       = "/usr/bin/pkexec"
	ip           = "/usr/bin/ip"
	resolver     = "/usr/bin/resolvectl"
	table        = "17019"
	ruleProtocol = "178"
)

func authorize(ctx context.Context, action, token string) (*exec.Cmd, error) {
	program := bundled
	if action == "session" || action == "guard" {
		program = installed
	}
	if !protected(program, false) || !matches(program) {
		return nil, errors.New("unsafe network helper")
	}
	args := []string{"--disable-internal-agent", program, action}
	if action == "session" {
		args = append(args, token)
	}
	return exec.CommandContext(ctx, pkexec, args...), nil
}

func Maintain(action string) error {
	self, err := os.Executable()
	if err != nil || self != bundled || !protected(bundled, false) || (action != "install" && action != "remove") {
		return errors.New("invalid helper installer")
	}
	if err = os.Mkdir(directory, 0755); err != nil && !os.IsExist(err) {
		return err
	}
	if !protected(directory, true) {
		return errors.New("unsafe destination")
	}
	lock, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	if action == "remove" {
		return os.Remove(installed)
	}
	src, err := os.Open("/proc/self/exe")
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(directory, "network-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = io.Copy(tmp, src); err != nil {
		return err
	}
	if err = tmp.Chmod(0755); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), installed)
}

func checkPeer(fd int, uid uint32) bool {
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	return err == nil && cred.Uid == uid
}
func caller() (uint32, error) {
	uid, err := strconv.ParseUint(os.Getenv("PKEXEC_UID"), 10, 32)
	return uint32(uid), err
}

func device(r Request) (int, string, error) {
	const name = "poros-net"
	req, err := unix.NewIfreq(name)
	if err != nil {
		return -1, "", err
	}
	req.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI | unix.IFF_TUN_EXCL)
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return -1, "", err
	}
	if err = unix.IoctlIfreq(fd, unix.TUNSETIFF, req); err == nil {
		err = run(ip, "address", "add", r.V4.Addr().String()+"/32", "dev", name)
	}
	if err == nil {
		err = run(ip, "-6", "address", "add", r.V6.Addr().String()+"/128", "dev", name, "nodad")
	}
	if err == nil {
		err = run(ip, "link", "set", name, "mtu", mtu(r), "up")
	}
	if err != nil {
		unix.Close(fd)
		return -1, "", err
	}
	return fd, name, nil
}

func policyRule(family, action string) error {
	return run(ip, family, "rule", action, "pref", table, "iif", "lo", "lookup", table, "protocol", ruleProtocol)
}

func ownedRule(out []byte) bool {
	return strings.Join(strings.Fields(string(out)), " ") == table+": from all iif lo lookup "+table+" proto "+ruleProtocol
}

// A SIGKILL destroys the link and its routes, but policy rules have no link
// lifetime. Only reclaim our exact tagged rules in the same network namespace.
func reserveRules(u *rollback) error {
	var ns unix.Stat_t
	if err := unix.Stat("/proc/self/ns/net", &ns); err != nil {
		return err
	}
	marker := fmt.Sprintf("/run/poros-rules-%d", ns.Ino)
	_, marked := os.Lstat(marker)
	for _, family := range []string{"-4", "-6"} {
		out, err := output(ip, family, "-N", "route", "show", "table", "all")
		if err != nil || bytes.Contains(out, []byte("table "+table+" ")) {
			return errors.New("network table in use")
		}
		var stale bool
		for _, filter := range []string{"pref", "table"} {
			out, err = output(ip, family, "-N", "rule", "list", filter, table)
			if err != nil {
				return err
			}
			if len(bytes.TrimSpace(out)) != 0 {
				if marked != nil || !ownedRule(out) {
					return errors.New("network rule in use")
				}
				stale = true
			}
		}
		if stale {
			if err := policyRule(family, "del"); err != nil {
				return err
			}
		}
	}
	if os.IsNotExist(marked) {
		file, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err = file.Close(); err != nil {
			return err
		}
	} else if marked != nil {
		return marked
	}
	u.add(func() error { return os.Remove(marker) })
	return nil
}

func activate(name string, r Request, u *rollback) error {
	link, err := net.InterfaceByName(name)
	if err != nil {
		return err
	}
	// A bound underlay socket cannot match a route through another device.
	// Its lookup continues in main. Forwarded packets do not match iif lo.
	paths, err := routes(r)
	if err != nil {
		return err
	}
	if err = reserveRules(u); err != nil {
		return err
	}
	var batch bytes.Buffer
	fmt.Fprintf(&batch, "route add %s/32 dev %s table %s\n", r.V4.Addr().Next(), name, table)
	for _, p := range paths {
		fmt.Fprintf(&batch, "route add %s dev %s table %s\n", p, name, table)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ip, "-batch", "-")
	cmd.Stdin = &batch
	cmd.Env = []string{"LC_ALL=C"}
	if err = cmd.Run(); err != nil {
		return err
	}
	// Every route belongs to this ephemeral link and dies with it.
	for _, family := range []string{"-4", "-6"} {
		if err = policyRule(family, "add"); err != nil {
			return err
		}
		u.add(func() error { return policyRule(family, "del") })
	}
	index := strconv.Itoa(link.Index)
	if err = run(resolver, "dns", index, r.V4.Addr().Next().String()); err != nil {
		return err
	}
	u.add(func() error { return run(resolver, "revert", index) })
	if err = run(resolver, "domain", index, "~."); err != nil {
		return err
	}
	return run(resolver, "default-route", index, "yes")
}

func output(path string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"LC_ALL=C"}
	return cmd.Output()
}
