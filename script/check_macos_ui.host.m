#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>
#import <libproc.h>
#import <signal.h>

// Window metadata only. The driver takes images inside its own WKWebView.
static BOOL hasWindow(pid_t pid) {
    NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
        kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
    for (NSDictionary *window in windows) {
        if ([window[(__bridge NSString *)kCGWindowOwnerPID] intValue] != pid ||
            [window[(__bridge NSString *)kCGWindowLayer] intValue] != 0) continue;
        CGRect bounds;
        if (CGRectMakeWithDictionaryRepresentation(
                (__bridge CFDictionaryRef)window[(__bridge NSString *)kCGWindowBounds], &bounds) &&
            bounds.size.width >= 900 && bounds.size.height >= 600) return YES;
    }
    return NO;
}

static BOOL isCore(pid_t pid, NSString *expected) {
    char path[PROC_PIDPATHINFO_MAXSIZE];
    return pid > 0 && proc_pidpath(pid, path, sizeof(path)) > 0 &&
           [[NSString stringWithUTF8String:path].stringByResolvingSymlinksInPath isEqual:expected];
}

static pid_t findCore(pid_t parent, NSString *expected) {
    pid_t children[128];
    int count = proc_listchildpids(parent, children, sizeof(children));
    for (int i = 0; i < count; i++) {
        if (isCore(children[i], expected)) return children[i];
    }
    return 0;
}

static void pollRunLoop(void) {
    [NSRunLoop.currentRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]];
}

static NSString *readLog(NSString *path) {
    return [NSString stringWithContentsOfFile:path encoding:NSUTF8StringEncoding error:nil] ?: @"";
}

static int run(NSArray<NSString *> *args) {
    NSString *phase = args[1];
    BOOL release = [phase isEqual:@"release"];
    NSString *corePath = args[3].stringByResolvingSymlinksInPath;
    NSMutableDictionary *environment = NSProcessInfo.processInfo.environment.mutableCopy;
    if (!release) {
        environment[@"POROS_CORE_PATH"] = corePath;
        environment[@"POROS_UI_PHASE"] = phase;
        environment[@"POROS_UI_SCRIPT"] = args[4];
        environment[@"POROS_UI_OUTPUT"] = args[5];
    }
    NSString *log = [environment[@"HOME"] stringByAppendingPathComponent:
        @"Library/Application Support/dev.tergride.poros/logs/app.log"];
    NSUInteger offset = readLog(log).length;
    NSTask *task = [NSTask new];
    task.executableURL = [NSURL fileURLWithPath:[args[2] stringByAppendingPathComponent:@"Contents/MacOS/Poros"]];
    task.environment = environment;
    task.standardOutput = NSFileHandle.fileHandleWithNullDevice;
    task.standardError = NSFileHandle.fileHandleWithNullDevice;
    NSError *launchError;
    if (![task launchAndReturnError:&launchError]) {
        printf("FAIL %s: launch code=%ld\n", phase.UTF8String, (long)launchError.code);
        return 1;
    }

    pid_t pid = task.processIdentifier, core = 0;
    BOOL visible = NO, ready = NO, rendered = NO, quit = NO;
    NSString *marker = release ? @"interface: startup: longest page timer delay" : @"interface: UI checks completed";
    NSTimeInterval deadline = NSProcessInfo.processInfo.systemUptime + 60;
    while (task.running && NSProcessInfo.processInfo.systemUptime < deadline) {
        @autoreleasepool {
            pollRunLoop();
            if (!task.running) break;
            if (!core) core = findCore(pid, corePath);
            visible = visible || hasWindow(pid);
            NSString *all = readLog(log);
            if (all.length < offset) break;
            NSString *recent = [all substringFromIndex:offset];
            ready = [recent containsString:@"shell: the core is ready"];
            rendered = [recent containsString:marker];
            if (release && !quit && visible && ready && rendered && isCore(core, corePath)) {
                NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
                if (![app terminate]) break;
                quit = YES;
                deadline = NSProcessInfo.processInfo.systemUptime + 15;
            }
        }
    }
    BOOL forced = task.running;
    if (forced) kill(pid, SIGKILL);
    for (int i = 0; i < 50 && (task.running || isCore(core, corePath)); i++) pollRunLoop();
    BOOL leaked = isCore(core, corePath);
    if (leaked) kill(core, SIGKILL);
    NSString *all = readLog(log);
    NSString *recent = all.length > offset ? [all substringFromIndex:offset] : @"";
    BOOL errors = NO;
    for (NSString *error in @[@"interface: script error", @"interface: unhandled error",
                              @"interface: interface error", @"no working Poros page"]) {
        if ([recent containsString:error]) errors = YES;
    }
    NSRange page = [recent rangeOfString:marker];
    rendered = page.location != NSNotFound;
    NSRange stopped = [recent rangeOfString:@"shell: the core is stopped"];
    BOOL shutdown = stopped.location != NSNotFound && stopped.location > page.location &&
                    [[recent substringFromIndex:stopped.location] hasPrefix:@"shell: the core is stopped\n"];
    BOOL exited = !forced && !task.running && task.terminationReason == NSTaskTerminationReasonExit &&
                  task.terminationStatus == 0 && shutdown && (!release || quit);
    BOOL passed = visible && core && ready && rendered && !errors && exited && !leaked;
    printf("%s %s: window=%d core=%d ready=%d page=%d errors=%d exit=%d orphan=%d\n",
           passed ? "PASS" : "FAIL", phase.UTF8String, visible, core != 0, ready, rendered, errors, exited, leaked);
    if (!passed) {
        NSString *step = @"open";
        for (NSString *image in @[@"mode", @"launch", @"profiles", @"settings", @"portal"]) {
            NSString *file = [NSString stringWithFormat:@"%@-%@.png", phase, image];
            if ([NSFileManager.defaultManager fileExistsAtPath:[args[5] stringByAppendingPathComponent:file]]) {
                step = image;
            }
        }
        printf("Last checkpoint=%s code=%d forced=%d shutdown=%d\n", step.UTF8String,
               task.running ? -1 : task.terminationStatus, forced, shutdown);
        printf("Launch: starting=%d key_unavailable=%d handshake_timeout=%d stopped=%d quit=%d\n",
               [recent containsString:@"shell: the core is starting"],
               [recent containsString:@"(key_unavailable)"],
               [recent containsString:@"the core did not answer the handshake"],
               stopped.location != NSNotFound, quit);
    }
    return passed ? 0 : 1;
}

int main(void) {
    @autoreleasepool {
        return run(NSProcessInfo.processInfo.arguments);
    }
}
