//go:build linux && !android

package secrets

import (
	"context"
	"os"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	service   = "org.freedesktop.secrets"
	root      = "/org/freedesktop/secrets"
	secretAPI = "org.freedesktop.Secret."
)

type secretService struct{}

func SystemKeyring() Keyring { return secretService{} }

type secretValue struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

// A private connection scopes the session to this operation. Do not autolaunch
// another desktop's bus or fall back to a temporary collection on a locked login.
func secretItem(id string, save []byte) ([]byte, error) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" || len(id) != 64 {
		return nil, errKeyring
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	bus, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return nil, errKeyring
	}
	defer bus.Close()
	call := func(path dbus.ObjectPath, method string, args ...any) *dbus.Call {
		return bus.Object(service, path).CallWithContext(ctx, secretAPI+method, 0, args...)
	}
	attrs := map[string]string{"application": "dev.tergride.poros", "profile-key": id}
	var unlocked, locked []dbus.ObjectPath
	if err = call(root, "Service.SearchItems", attrs).Store(&unlocked, &locked); err != nil || len(locked) > 0 || len(unlocked) > 1 {
		return nil, errKeyring
	}
	if len(unlocked) == 0 && save == nil {
		return nil, errKeyring
	}
	// A previous attempt may already have saved it. StoreKey verifies it before committing.
	if len(unlocked) == 1 && save != nil {
		return nil, nil
	}
	var session dbus.ObjectPath
	var output dbus.Variant
	if err = call(root, "Service.OpenSession", "plain", dbus.MakeVariant("")).Store(&output, &session); err != nil || session == "/" || !session.IsValid() {
		return nil, errKeyring
	}
	if save != nil {
		var collection dbus.ObjectPath
		if err = call(root, "Service.ReadAlias", "default").Store(&collection); err != nil || !collection.IsValid() || collection == "/" {
			return nil, errKeyring
		}
		var transient dbus.ObjectPath
		if err = call(root, "Service.ReadAlias", "session").Store(&transient); err != nil || collection == transient {
			return nil, errKeyring
		}
		props := map[string]dbus.Variant{
			secretAPI + "Item.Label":      dbus.MakeVariant("Poros"),
			secretAPI + "Item.Attributes": dbus.MakeVariant(attrs),
		}
		var item, prompt dbus.ObjectPath
		value := secretValue{session, []byte{}, save, "application/octet-stream"}
		if err = call(collection, "Collection.CreateItem", props, value, false).Store(&item, &prompt); err != nil || prompt != "/" || item == "/" || !item.IsValid() {
			return nil, errKeyring
		}
		return nil, nil
	}
	if !unlocked[0].IsValid() || unlocked[0] == "/" {
		return nil, errKeyring
	}
	var value secretValue
	if err = call(unlocked[0], "Item.GetSecret", session).Store(&value); err != nil || value.Session != session || len(value.Parameters) > 0 || len(value.Value) != KeySize {
		clear(value.Value)
		return nil, errKeyring
	}
	return value.Value, nil
}

func (secretService) Put(id string, key []byte) error {
	if len(key) != KeySize {
		return errKeyring
	}
	_, err := secretItem(id, key)
	return err
}

func (secretService) Get(id string) ([]byte, error) { return secretItem(id, nil) }
