//go:build android && cgo

package main

/*
#include <stdlib.h>
#include "keys.h"
*/
import "C"

import (
	"net/netip"
	"runtime"
	"sync"
	"unsafe"

	"PorosCore/config"
	"PorosCore/internal/boxmain"

	"github.com/sagernet/sing-box/option"
)

// CoreRuntime serializes start and stop. Dialers can outlive box.Close,
// so invalidate each session before releasing its service reference.
var activeVPN *vpnSession

type vpnSession struct {
	network boxmain.AndroidNetwork
	mu      sync.RWMutex
	vm      *C.JavaVM
	service C.jobject
	close   func() error
}

func (s *vpnSession) invalidate() C.jobject {
	s.mu.Lock()
	defer s.mu.Unlock()
	service := s.service
	s.service = 0
	return service
}

func (s *vpnSession) protect(fd int) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.service != 0 && C.vpn_protect(s.vm, s.service, C.int(fd)) != 0
}

func (s *vpnSession) establish(v4, v6 netip.Prefix, mtu uint32) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.service == 0 {
		return -1
	}
	a, b := C.CString(v4.Addr().String()), C.CString(v6.Addr().String())
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	return int(C.vpn_establish(s.vm, s.service, a, C.int(v4.Bits()), b, C.int(v6.Bits()), C.int(mtu)))
}

//export poros_start_vpn
func poros_start_vpn(vm *C.JavaVM, service C.jobject, remote C.jboolean, data, approvedServer *C.char) C.jboolean {
	if activeVPN != nil {
		return 0
	}
	fixture := C.GoString(data)
	var opts option.Options
	var err error
	if fixture == "" {
		opts, err = host.VPN(C.GoString(approvedServer))
	} else {
		opts, err = config.MobileFixture(fixture, remote != 0)
	}
	if err != nil {
		return 0
	}
	session := &vpnSession{vm: vm, service: service}
	session.close, err = boxmain.StartAndroid(opts, &session.network, session.establish, session.protect)
	if err != nil {
		session.invalidate()
		return 0
	}
	activeVPN = session
	return 1
}

//export poros_vpn_network
func poros_vpn_network(name *C.char, index C.int, mtu C.int) {
	if activeVPN != nil {
		activeVPN.network.Update(C.GoString(name), int(index), int(mtu))
	}
}

//export poros_stop_vpn
func poros_stop_vpn(env *C.JNIEnv) {
	if activeVPN == nil {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	session := activeVPN
	activeVPN = nil
	service := session.invalidate()
	session.close()
	C.vpn_release(env, service)
}
