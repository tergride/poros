//go:build darwin && !ios

package network

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const directory = "/Library/PrivilegedHelperTools/dev.tergride.poros"
const bundled = "/Applications/Poros.app/Contents/Resources/PorosNetwork.bin"

// Copy data into a private, root-owned staging file. Only a pinned copy
// may ever become executable. Nothing from the app bundle runs as root.
const prepare = `set -eu
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
umask 077
for d in /Library /Library/PrivilegedHelperTools ` + directory + `; do
 if [ ! -e "$d" ]; then /bin/mkdir -m 755 "$d"; fi
 [ ! -L "$d" ] && [ -d "$d" ] && [ "$(/usr/bin/stat -f %u "$d")" = 0 ] || exit 1
 [ -z "$(/usr/bin/find "$d" -prune \( -perm -002 -o -perm -020 \) -print)" ] || exit 1
done
cd ` + directory + `
`
const installScript = `tmp=$(/usr/bin/mktemp ./network.XXXXXXXX)
trap '/bin/rm -f "$tmp"' EXIT
/bin/cat ` + bundled + ` > "$tmp"
[ "$(/usr/bin/shasum -a 256 "$tmp" | /usr/bin/cut -d ' ' -f1)" = "`

func authorize(ctx context.Context, action, token string) (*exec.Cmd, error) {
	script := prepare
	switch action {
	case "install":
		if !matches(bundled) {
			return nil, errors.New("install Poros in /Applications first")
		}
		script += installScript + Digest + `" ] || exit 1
/usr/bin/codesign --verify --strict "$tmp"
/bin/chmod 755 "$tmp"
/bin/mv -f "$tmp" ./PorosNetwork`
	case "remove":
		script += "/bin/rm -f ./PorosNetwork"
	case "session", "guard":
		if action == "guard" {
			window, err := strconv.Atoi(token)
			if err != nil || window <= 1 || window != os.Getppid() {
				return nil, errors.New("invalid guard window")
			}
			script += "export POROS_GUARD_WINDOW=" + strconv.Itoa(window) + "\n"
			token = ""
		} else if !tokenPattern.MatchString(token) {
			return nil, errors.New("invalid session")
		}
		script += `[ ! -L ./PorosNetwork ] && [ "$(/usr/bin/shasum -a 256 ./PorosNetwork | /usr/bin/cut -d ' ' -f1)" = "` + Digest + `" ] || exit 1
exec ./PorosNetwork ` + action + " " + token
	default:
		return nil, errors.New("invalid action")
	}
	return exec.CommandContext(ctx, "/usr/bin/osascript", "-e", "do shell script "+strconv.Quote(script)+" with administrator privileges"), nil
}

func Maintain(action string) error {
	if action == "pf-recovery" && os.Geteuid() == 0 {
		return recoverPF(os.Stdin, os.Stdout)
	}
	return errors.New("unsupported action")
}

func checkPeer(fd int, uid uint32) bool {
	cred, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	return err == nil && cred.Uid == uid
}
func caller() (uint32, error) {
	var console unix.Stat_t
	err := unix.Lstat("/dev/console", &console)
	return console.Uid, err
}

func device(r Request) (int, string, error) {
	fd, err := unix.Socket(unix.AF_SYSTEM, unix.SOCK_DGRAM, 2)
	if err != nil {
		return -1, "", err
	}
	unix.CloseOnExec(fd)
	var ctl unix.CtlInfo
	copy(ctl.Name[:], "com.apple.net.utun_control")
	if err = unix.IoctlCtlInfo(fd, &ctl); err == nil {
		err = unix.Connect(fd, &unix.SockaddrCtl{ID: ctl.Id})
	}
	var name string
	if err == nil {
		name, err = unix.GetsockoptString(fd, 2, 2)
	}
	if err == nil && !strings.HasPrefix(name, "utun") {
		err = errors.New("invalid utun")
	}
	if err == nil {
		err = run("/sbin/ifconfig", name, "inet", r.V4.Addr().String(), r.V4.Addr().Next().String(), "netmask", "255.255.255.255", "mtu", mtu(r), "up")
	}
	if err == nil {
		err = run("/sbin/ifconfig", name, "inet6", r.V6.Addr().String(), "prefixlen", "128", "alias")
	}
	if err != nil {
		unix.Close(fd)
		return -1, "", err
	}
	return fd, name, nil
}

func activate(name string, r Request, u *rollback) error {
	paths, err := darwinRoutes(r)
	if err != nil {
		return err
	}
	// Interface routes expire with the utun, including after an interrupted
	// setup. Leave existing routes owned by other interfaces untouched.
	for _, p := range paths {
		if err = addRoute(name, p); err != nil {
			return err
		}
	}
	return addDNS(r.V4.Addr().Next().String(), u)
}

func addRoute(name string, p netip.Prefix) error {
	family := "-inet"
	if p.Addr().Is6() {
		family = "-inet6"
	}
	return run("/sbin/route", "-n", "add", family, "-net", p.String(), "-interface", name)
}
