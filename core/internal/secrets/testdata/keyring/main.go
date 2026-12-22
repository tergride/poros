// The packaging test runs on a private D-Bus without a logged-in desktop.
// Serve the subset of Secret Service needed for a new disposable profile
// and its restart. No production binary imports this program.
package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"
)

const (
	root       = "/org/freedesktop/secrets"
	api        = "org.freedesktop.Secret."
	collection = root + "/collection/login"
	item       = collection + "/1"
	session    = root + "/session/1"
)

type secret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	if len(os.Args) < 2 {
		panic("expected a test command")
	}
	// Always create a separate bus before claiming the service name.
	daemon := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1")
	pipe, err := daemon.StdoutPipe()
	check(err)
	check(daemon.Start())
	defer func() { _ = daemon.Process.Kill(); _ = daemon.Wait() }()
	address, err := bufio.NewReader(pipe).ReadString('\n')
	check(err)
	check(os.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address)))
	conn, err := dbus.ConnectSessionBus()
	check(err)
	defer conn.Close()
	claim, err := conn.RequestName("org.freedesktop.secrets", dbus.NameFlagDoNotQueue)
	if err != nil || claim != dbus.RequestNameReplyPrimaryOwner {
		panic("private bus unavailable")
	}
	var mu sync.Mutex
	var stored secret
	var id string
	check(conn.ExportMethodTable(map[string]any{
		"OpenSession": func(method string, input dbus.Variant) (dbus.Variant, dbus.ObjectPath, *dbus.Error) {
			if method != "plain" || input.Value() != "" {
				return dbus.MakeVariant(""), "/", nil
			}
			return dbus.MakeVariant(""), session, nil
		},
		"ReadAlias": func(name string) (dbus.ObjectPath, *dbus.Error) {
			if name == "default" {
				return collection, nil
			}
			return "/", nil
		},
		"SearchItems": func(attrs map[string]string) ([]dbus.ObjectPath, []dbus.ObjectPath, *dbus.Error) {
			mu.Lock()
			defer mu.Unlock()
			if id != "" && attrs["profile-key"] == id {
				return []dbus.ObjectPath{item}, nil, nil
			}
			return nil, nil, nil
		},
	}, root, api+"Service"))
	check(conn.ExportMethodTable(map[string]any{
		"CreateItem": func(props map[string]dbus.Variant, value secret, replace bool) (dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
			mu.Lock()
			defer mu.Unlock()
			attrs, _ := props[api+"Item.Attributes"].Value().(map[string]string)
			if replace || id != "" || len(value.Value) != 32 || value.Session != session || attrs["application"] != "dev.tergride.poros" || len(attrs["profile-key"]) != 64 {
				return "/", "/", nil
			}
			stored, id = value, attrs["profile-key"]
			return item, "/", nil
		},
	}, collection, api+"Collection"))
	check(conn.ExportMethodTable(map[string]any{
		"GetSecret": func(s dbus.ObjectPath) (secret, *dbus.Error) {
			mu.Lock()
			defer mu.Unlock()
			if s != session || id == "" {
				return secret{}, dbus.MakeFailedError(fmt.Errorf("unknown item"))
			}
			return stored, nil
		},
	}, item, api+"Item"))
	cmd := exec.Command(os.Args[1], os.Args[2:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	check(cmd.Run())
	mu.Lock()
	defer mu.Unlock()
	if id == "" {
		panic("the core did not save its key")
	}
	clear(stored.Value)
}
