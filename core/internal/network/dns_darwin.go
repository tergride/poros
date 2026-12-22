//go:build darwin && cgo && !ios

package network

/*
#cgo LDFLAGS: -framework SystemConfiguration -framework CoreFoundation
#include <stdlib.h>
#include <SystemConfiguration/SystemConfiguration.h>

static const void *porosDNS(const char *server, const char *suffix) {
 SCDynamicStoreRef store = SCDynamicStoreCreate(NULL, CFSTR("PorosNetwork"), NULL, NULL);
 if (!store) return NULL;
 CFStringRef ip = CFStringCreateWithCString(NULL, server, kCFStringEncodingUTF8);
 const void *addresses[] = { ip };
 CFStringRef domain = CFStringCreateWithCString(NULL, suffix, kCFStringEncodingUTF8);
 const void *domains[] = { domain };
 CFArrayRef servers = CFArrayCreate(NULL, addresses, 1, &kCFTypeArrayCallBacks);
 CFArrayRef matches = CFArrayCreate(NULL, domains, 1, &kCFTypeArrayCallBacks);
 int order = 1;
 CFNumberRef priority = CFNumberCreate(NULL, kCFNumberIntType, &order);
 const void *keys[] = { CFSTR("ServerAddresses"), CFSTR("SupplementalMatchDomains"), CFSTR("SearchOrder") };
 const void *values[] = { servers, matches, priority };
 CFDictionaryRef config = CFDictionaryCreate(NULL, keys, values, 3, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
 Boolean ok = SCDynamicStoreAddTemporaryValue(store, CFSTR("State:/Network/Service/dev.tergride.poros/DNS"), config);
 CFRelease(config); CFRelease(priority); CFRelease(matches); CFRelease(servers); CFRelease(domain); CFRelease(ip);
 if (!ok) { CFRelease(store); return NULL; }
 return store;
}
static void releaseDNS(const void *store) { CFRelease(store); }
*/
import "C"

import (
	"errors"
	"unsafe"
)

func addDNS(server string, u *rollback) error {
	return publishDNS(server, "", u)
}

func publishDNS(server, domain string, u *rollback) error {
	address := C.CString(server)
	defer C.free(unsafe.Pointer(address))
	suffix := C.CString(domain)
	defer C.free(unsafe.Pointer(suffix))
	store := C.porosDNS(address, suffix)
	if store == nil {
		return errors.New("cannot publish temporary DNS service")
	}
	u.add(func() error { C.releaseDNS(store); return nil })
	return nil
}
