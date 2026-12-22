//go:build darwin && cgo && !ios

#import <Foundation/Foundation.h>
#import <Security/Authorization.h>
#import <SystemConfiguration/SystemConfiguration.h>
#include <string.h>

// An absent key and an explicit zero differ when restoring a network service.
static NSArray *fields(void) {
    return @[@"HTTPEnable", @"HTTPProxy", @"HTTPPort", @"HTTPSEnable", @"HTTPSProxy",
             @"HTTPSPort", @"SOCKSEnable", @"SOCKSProxy", @"SOCKSPort",
             @"ProxyAutoConfigEnable", @"ProxyAutoDiscoveryEnable"];
}

static NSDictionary *snapshot(NSDictionary *config) {
    NSMutableDictionary *result = [NSMutableDictionary dictionary];
    for (NSString *key in fields()) {
        id value = config[key];
        if (!value) {
            result[key] = @"";
        } else if ([key hasSuffix:@"Proxy"] && [value isKindOfClass:[NSString class]]) {
            result[key] = value;
        } else if (![key hasSuffix:@"Proxy"] && [value isKindOfClass:[NSNumber class]]) {
            result[key] = [value stringValue];
        } else {
            return nil;
        }
    }
    return result;
}

static BOOL update(SCNetworkProtocolRef proto, NSDictionary *config, NSDictionary *change) {
    NSDictionary *after = change[@"after"];
    if (![snapshot(config) isEqual:change[@"before"]] || after.count != fields().count) return NO;
    NSMutableDictionary *next = [NSMutableDictionary dictionaryWithDictionary:config];
    for (NSString *key in fields()) {
        NSString *value = after[key];
        if (![value isKindOfClass:[NSString class]]) return NO;
        if (!value.length) {
            [next removeObjectForKey:key];
        } else if ([key hasSuffix:@"Proxy"]) {
            if (value.length > 255 || [value rangeOfCharacterFromSet:
                [NSCharacterSet whitespaceAndNewlineCharacterSet]].location != NSNotFound) return NO;
            next[key] = value;
        } else {
            NSInteger number = value.integerValue;
            if (number < 0 || number > ([key hasSuffix:@"Port"] ? 65535 : 1) ||
                ![[@(number) stringValue] isEqual:value]) return NO;
            next[key] = @(number);
        }
    }
    return SCNetworkProtocolSetConfiguration(proto, (CFDictionaryRef)next);
}

// Restrict edits to enabled Wi-Fi and Ethernet services in the current location.
// In particular, leave VPN services, proxy credentials and bypass lists alone.
static NSDictionary *services(SCPreferencesRef prefs, NSDictionary *changes) {
    SCNetworkSetRef location = SCNetworkSetCopyCurrent(prefs);
    if (!location) return nil;
    CFArrayRef list = SCNetworkSetCopyServices(location);
    CFRelease(location);
    if (!list) return nil;
    NSMutableDictionary *result = [NSMutableDictionary dictionary];
    NSUInteger applied = 0;
    BOOL ok = YES;
    for (id item in (NSArray *)list) {
        SCNetworkServiceRef service = (SCNetworkServiceRef)item;
        if (!SCNetworkServiceGetEnabled(service)) continue;
        SCNetworkInterfaceRef interface = SCNetworkServiceGetInterface(service);
        if (!interface) continue;
        CFStringRef type = SCNetworkInterfaceGetInterfaceType(interface);
        if (!type || !(CFEqual(type, kSCNetworkInterfaceTypeEthernet) ||
                       CFEqual(type, kSCNetworkInterfaceTypeIEEE80211))) continue;
        NSString *name = (NSString *)SCNetworkServiceGetServiceID(service);
        SCNetworkProtocolRef proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies);
        if (!proto) continue;
        if (SCNetworkProtocolGetEnabled(proto)) {
            NSDictionary *config = (NSDictionary *)SCNetworkProtocolGetConfiguration(proto) ?: @{};
            NSDictionary *state = snapshot(config);
            if (!state || !name) {
                ok = NO;
            } else {
                result[name] = state;
                if (changes[name]) {
                    ok = update(proto, config, changes[name]);
                    applied++;
                }
            }
        }
        CFRelease(proto);
        if (!ok) break;
    }
    CFRelease(list);
    return ok && applied == changes.count ? result : nil;
}

char *porosReadProxies(void) {
    @autoreleasepool {
        SCPreferencesRef prefs = SCPreferencesCreate(NULL, CFSTR("Poros"), NULL);
        if (!prefs) return NULL;
        NSDictionary *state = services(prefs, nil);
        CFRelease(prefs);
        if (!state) return NULL;
        NSData *data = [NSJSONSerialization dataWithJSONObject:state options:0 error:NULL];
        if (!data) return NULL;
        return strndup(data.bytes, data.length);
    }
}

int porosWriteProxies(const char *json) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:json length:strlen(json)];
        NSDictionary *changes = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL];
        if (![changes isKindOfClass:[NSDictionary class]] || !changes.count) return -1;
        AuthorizationRef auth = NULL;
        OSStatus status = AuthorizationCreate(NULL, NULL, kAuthorizationFlagDefaults, &auth);
        if (status != errAuthorizationSuccess) return status;
        SCPreferencesRef prefs = SCPreferencesCreateWithAuthorization(NULL, CFSTR("Poros"), NULL, auth);
        int result = -2;
        if (prefs && SCPreferencesLock(prefs, false)) {
            if (!services(prefs, changes)) {
                result = -3;
            } else if (!SCPreferencesCommitChanges(prefs) || !SCPreferencesApplyChanges(prefs)) {
                result = SCError() ?: -4;
            } else {
                result = 0;
            }
            SCPreferencesUnlock(prefs);
        }
        if (prefs) CFRelease(prefs);
        AuthorizationFree(auth, kAuthorizationFlagDefaults);
        return result;
    }
}
