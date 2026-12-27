//go:build android && cgo

package main

/*
#include <stdlib.h>
#include "keys.h"
*/
import "C"

import (
	"errors"
	"runtime"
	"unsafe"

	"PorosCore/engine"
	"PorosCore/internal/mobile"
	"PorosCore/internal/secrets"
)

var host mobile.Host

type keyring struct {
	env   *C.JNIEnv
	store C.jobject
}

func (r keyring) Put(id string, key []byte) error {
	name := C.CString(id)
	defer C.free(unsafe.Pointer(name))
	if len(key) != secrets.KeySize || C.store_key(r.env, r.store, name, (*C.jbyte)(unsafe.Pointer(&key[0])), C.jsize(len(key))) == 0 {
		return engine.ErrKeyUnavailable
	}
	return nil
}

func (r keyring) Get(id string) ([]byte, error) {
	name := C.CString(id)
	defer C.free(unsafe.Pointer(name))
	key := make([]byte, secrets.KeySize)
	if C.load_key(r.env, r.store, name, (*C.jbyte)(unsafe.Pointer(&key[0])), C.jsize(len(key))) == 0 {
		clear(key)
		return nil, engine.ErrKeyUnavailable
	}
	return key, nil
}

//export poros_info
func poros_info(env *C.JNIEnv, store C.jobject, path *C.char) *C.char {
	// JNI local references and JNIEnv are valid only on the originating thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	info, err := host.Info(C.GoString(path), keyring{env, store})
	switch {
	case errors.Is(err, engine.ErrKeyUnavailable):
		return C.CString(`{"error":"key_unavailable"}`)
	case errors.Is(err, engine.ErrDataDamaged):
		return C.CString(`{"error":"data_damaged"}`)
	case err != nil:
		return C.CString(`{"error":"open_failed"}`)
	default:
		return C.CString(string(info))
	}
}

//export poros_call
func poros_call(data *C.jbyte, length C.int) *C.char {
	return C.CString(string(host.Call(C.GoBytes(unsafe.Pointer(data), length))))
}

//export poros_close
func poros_close() C.jboolean {
	if err := host.Close(); err != nil {
		return 0
	}
	return 1
}

func main() {}
