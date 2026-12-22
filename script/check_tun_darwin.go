// Verify a single point-to-point utun on a disposable macOS runner.
// Only createDevice runs as root. The test binary runs as the original user.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func createDevice(ctx context.Context) error {
	if os.Geteuid() != 0 || os.Getenv("SUDO_UID") == "" {
		return errors.New("expected sudo for utun creation")
	}
	const control = 2 // SYSPROTO_CONTROL
	fd, err := unix.Socket(unix.AF_SYSTEM, unix.SOCK_DGRAM, control)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	unix.CloseOnExec(fd)
	var info unix.CtlInfo
	copy(info.Name[:], "com.apple.net.utun_control")
	if err := unix.IoctlCtlInfo(fd, &info); err != nil {
		return err
	}
	// Unit zero requests a new interface. Never select an existing utun.
	if err := unix.Connect(fd, &unix.SockaddrCtl{ID: info.Id}); err != nil {
		return err
	}
	name, err := unix.GetsockoptString(fd, control, 2) // UTUN_OPT_IFNAME
	if err != nil || !strings.HasPrefix(name, "utun") {
		return fmt.Errorf("invalid utun interface: %v", err)
	}
	config := exec.CommandContext(ctx, "/sbin/ifconfig", name, "inet", "192.0.2.1", "192.0.2.5", "netmask", "255.255.255.255", "mtu", "1500", "up")
	config.Stderr = os.Stderr
	if err := config.Run(); err != nil {
		return fmt.Errorf("configure test peer: %w", err)
	}
	if err := unix.Sendmsg(0, []byte{1}, unix.UnixRights(fd), nil, 0); err != nil {
		return fmt.Errorf("send utun: %w", err)
	}
	fmt.Println(name)
	return nil
}

func check(ctx context.Context, testBinary string) error {
	if os.Geteuid() == 0 || os.Getenv("POROS_CHECK_TUN") != "1" || os.Getenv("GITHUB_ACTIONS") != "true" {
		return errors.New("expected an unprivileged user on a disposable hosted runner")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		return err
	}
	for _, fd := range pair {
		unix.CloseOnExec(fd)
	}
	server, client := os.NewFile(uintptr(pair[0]), "helper"), os.NewFile(uintptr(pair[1]), "core")
	defer client.Close()
	setup := exec.CommandContext(ctx, "/usr/bin/sudo", "-n", self, "--create")
	setup.Stdin, setup.Stderr = server, os.Stderr
	out, err := setup.Output()
	server.Close()
	if err != nil {
		return fmt.Errorf("create test utun: %w", err)
	}
	name := strings.TrimSpace(string(out))
	route, err := exec.CommandContext(ctx, "/sbin/route", "-n", "get", "192.0.2.5").Output()
	if err != nil || !strings.Contains(string(route), "interface: "+name+"\n") || !strings.HasPrefix(name, "utun") {
		return errors.New("the test peer is not on the new utun")
	}
	test := exec.CommandContext(ctx, testBinary, "-test.v", "-test.run", "^TestExternalTunHandoff$", "-test.timeout=22s")
	test.Env = append(os.Environ(), "POROS_TEST_TUN_HANDOFF=1")
	test.Stdin, test.Stdout, test.Stderr = client, os.Stdout, os.Stderr
	err = test.Run()
	client.Close()
	if err != nil {
		return err
	}
	for range 50 {
		interfaces, err := net.Interfaces()
		if err != nil {
			return err
		}
		found := false
		for _, iface := range interfaces {
			if iface.Name == name {
				found = true
				break
			}
		}
		if !found {
			fmt.Println("The unprivileged test core released", name)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("test utun is still present")
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 38*time.Second)
	defer cancel()
	var err error
	if len(os.Args) != 2 {
		err = errors.New("expected the path of a handoff test binary")
	} else if os.Args[1] == "--create" {
		err = createDevice(ctx)
	} else {
		err = check(ctx, os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
