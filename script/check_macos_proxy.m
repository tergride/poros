// Exercise the same SystemConfiguration adapter without committing any change to the host.
#import "../core/internal/sysproxy/preferences_darwin.m"
#include <stdio.h>

static BOOL checkProxies(SCPreferencesRef prefs) {
    NSDictionary *original = services(prefs, nil);
    if (!original.count) return NO;
    NSMutableDictionary *targets = [NSMutableDictionary dictionary];
    NSMutableDictionary *changes = [NSMutableDictionary dictionary];
    NSMutableDictionary *rollback = [NSMutableDictionary dictionary];
    for (NSString *service in original) {
        NSMutableDictionary *target = [@{@"ProxyAutoConfigEnable": @"0",
                                          @"ProxyAutoDiscoveryEnable": @"0"} mutableCopy];
        for (NSString *protocol in @[@"HTTP", @"HTTPS", @"SOCKS"]) {
            target[[protocol stringByAppendingString:@"Enable"]] = @"1";
            target[[protocol stringByAppendingString:@"Proxy"]] = @"127.0.0.1";
            target[[protocol stringByAppendingString:@"Port"]] = @"2090";
        }
        targets[service] = target;
        changes[service] = @{@"before": original[service], @"after": target};
        rollback[service] = @{@"before": target, @"after": original[service]};
        [target release];
    }
    if ([original isEqual:targets] || !services(prefs, changes) ||
        ![services(prefs, nil) isEqual:targets]) return NO;
    if (services(prefs, changes) || !services(prefs, rollback) ||
        ![services(prefs, nil) isEqual:original]) return NO;
    if (!services(prefs, changes)) return NO;
    SCPreferencesSynchronize(prefs);
    return [services(prefs, nil) isEqual:original];
}

int main(void) {
    @autoreleasepool {
        SCPreferencesRef prefs = SCPreferencesCreate(NULL, CFSTR("Poros proxy test"), NULL);
        if (!prefs) return 1;
        BOOL passed = checkProxies(prefs);
        CFRelease(prefs);
        puts(passed ? "PASS: HTTP, HTTPS, SOCKS, stale write and rollback in an uncommitted session"
                    : "FAIL: proxy configuration session");
        return passed ? 0 : 1;
    }
}
