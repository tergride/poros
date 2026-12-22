//go:build darwin && cgo && !ios

package secrets

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>

static int porosKey(const char *account, unsigned char *key, int size, int save) {
	CFStringRef name = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	if (!name) return errSecParam;
	CFMutableDictionaryRef query = CFDictionaryCreateMutable(NULL, 0,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(query, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(query, kSecAttrService, CFSTR("dev.tergride.poros.profile"));
	CFDictionarySetValue(query, kSecAttrAccount, name);
	CFRelease(name);
	OSStatus status;
	if (save) {
		CFDataRef data = CFDataCreate(NULL, key, size);
		CFDictionarySetValue(query, kSecAttrLabel, CFSTR("Poros"));
		CFDictionarySetValue(query, kSecValueData, data);
		status = SecItemAdd(query, NULL);
		CFRelease(data);
		// A previous attempt may have saved the same key. Go verifies it.
		if (status == errSecDuplicateItem) status = errSecSuccess;
	} else {
		CFDictionarySetValue(query, kSecReturnData, kCFBooleanTrue);
		CFTypeRef data = NULL;
		status = SecItemCopyMatching(query, &data);
		if (status == errSecSuccess) {
			if (data && CFGetTypeID(data) == CFDataGetTypeID() && CFDataGetLength(data) == size)
				CFDataGetBytes(data, CFRangeMake(0, size), key);
			else
				status = errSecDecode;
		}
		if (data) CFRelease(data);
	}
	CFRelease(query);
	return status;
}
*/
import "C"

import "unsafe"

type keychain struct{}

func SystemKeyring() Keyring { return keychain{} }

func keychainItem(id string, key []byte, save C.int) error {
	if len(key) != KeySize || len(id) != 64 {
		return errKeyring
	}
	name := C.CString(id)
	defer C.free(unsafe.Pointer(name))
	if C.porosKey(name, (*C.uchar)(&key[0]), C.int(len(key)), save) != 0 {
		return errKeyring
	}
	return nil
}

func (keychain) Put(id string, key []byte) error { return keychainItem(id, key, 1) }

func (keychain) Get(id string) ([]byte, error) {
	key := make([]byte, KeySize)
	return key, keychainItem(id, key, 0)
}
