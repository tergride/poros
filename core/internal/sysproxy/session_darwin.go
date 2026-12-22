//go:build darwin && cgo && !ios

package sysproxy

/*
#cgo LDFLAGS: -framework Foundation -framework SystemConfiguration -framework Security
#include <stdlib.h>
char *porosReadProxies(void);
int porosWriteProxies(const char *changes);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"unsafe"
)

type macProxy struct{}

func sessionBackend() desktopBackend { return macProxy{} }

var macProtocols = []string{"HTTP", "HTTPS", "SOCKS"}

func (macProxy) target(port uint16) desktopSettings {
	values := desktopSettings{"ProxyAutoConfigEnable": "0", "ProxyAutoDiscoveryEnable": "0"}
	for _, protocol := range macProtocols {
		values[protocol+"Enable"] = "1"
		values[protocol+"Proxy"] = "127.0.0.1"
		values[protocol+"Port"] = strconv.Itoa(int(port))
	}
	return values
}

func (macProxy) restore(current, prior desktopSettings, targets []desktopSettings) desktopSettings {
	result := maps.Clone(current)
	for _, target := range targets {
		if maps.Equal(current, target) {
			return prior
		}
		for _, proto := range macProtocols {
			host, port, enabled := proto+"Proxy", proto+"Port", proto+"Enable"
			if current[host] == target[host] && current[port] == target[port] {
				result[host], result[port] = prior[host], prior[port]
				if current[enabled] == target[enabled] {
					result[enabled] = prior[enabled]
				}
			}
		}
	}
	return result
}

func (macProxy) read() (map[string]desktopSettings, error) {
	raw := C.porosReadProxies()
	if raw == nil {
		return nil, errors.New("cannot read macOS network services")
	}
	defer C.free(unsafe.Pointer(raw))
	var values map[string]desktopSettings
	err := json.Unmarshal([]byte(C.GoString(raw)), &values)
	return values, err
}

func (m macProxy) write(changes map[string]desktopChange) error {
	data, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	raw := C.CString(string(data))
	defer C.free(unsafe.Pointer(raw))
	if code := C.porosWriteProxies(raw); code != 0 {
		return fmt.Errorf("macOS proxy configuration failed (%d)", code)
	}
	current, err := m.read()
	if err != nil {
		return err
	}
	for name, change := range changes {
		if !maps.Equal(current[name], change.After) {
			return errors.New("macOS proxy change was not applied")
		}
	}
	return nil
}
