#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>
#import <dispatch/dispatch.h>

// Linked only into the Cargo example. No accessibility events, screen recording or remote inspector.
@interface PorosUIProbe : NSObject
+ (void)start;
@end

static WKWebView *findWebView(NSView *view) {
    if ([view isKindOfClass:WKWebView.class]) return (WKWebView *)view;
    for (NSView *child in view.subviews) {
        WKWebView *match = findWebView(child);
        if (match) return match;
    }
    return nil;
}

static BOOL saveSnapshot(NSImage *image, NSString *path) {
    if (!image || image.size.width < 850 || image.size.height < 550) return NO;
    NSBitmapImageRep *bitmap = [NSBitmapImageRep imageRepWithData:image.TIFFRepresentation];
    // Reject a flat webview even if the DOM reports all controls as visible.
    CGFloat low = 1, high = 0;
    for (NSInteger y = 0; y < bitmap.pixelsHigh; y += 9) {
        for (NSInteger x = 0; x < bitmap.pixelsWide; x += 9) {
            NSColor *color = [[bitmap colorAtX:x y:y] colorUsingColorSpace:NSColorSpace.sRGBColorSpace];
            low = MIN(low, color.brightnessComponent);
            high = MAX(high, color.brightnessComponent);
        }
    }
    if (high - low < 0.25) return NO;
    NSData *png = [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
    return [png writeToFile:path atomically:YES];
}

@implementation PorosUIProbe

+ (void)runStep:(NSString *)step {
    NSDictionary *env = NSProcessInfo.processInfo.environment;
    NSString *phase = env[@"POROS_UI_PHASE"];
    WKWebView *view = nil;
    for (NSWindow *window in NSApp.windows) {
        if (!window.isVisible) continue;
        WKWebView *candidate = findWebView(window.contentView);
        if ([candidate.URL.scheme isEqual:@"tauri"] && [candidate.URL.host isEqual:@"localhost"] &&
            !candidate.loading) {
            view = candidate;
            break;
        }
    }
    if (!view) {
        [self performSelector:@selector(runStep:) withObject:step afterDelay:0.2];
        return;
    }
    NSString *script = [NSString stringWithContentsOfFile:env[@"POROS_UI_SCRIPT"]
                                               encoding:NSUTF8StringEncoding error:nil];
    if (!script) exit(10);
    NSString *body = [NSString stringWithFormat:
        @"try { return await (%@)(phase, step) } catch {"
         " return !window.__TAURI_INTERNALS__ ? 'bridge' : "
         " document.querySelector('[data-testid=wizard-mode-simple]') ? 'wizard' : "
         " document.querySelector('[data-testid=start]') ? 'main' : 'other' }", script];
    [view callAsyncJavaScript:body
                   arguments:@{@"phase": phase, @"step": step}
                     inFrame:nil
              inContentWorld:WKContentWorld.pageWorld
           completionHandler:^(id next, NSError *error) {
        if (error || ![next isKindOfClass:NSString.class]) exit(11);
        if ([next isEqual:@"bridge"]) exit(14);
        if ([next isEqual:@"wizard"]) exit(15);
        if ([next isEqual:@"main"]) exit(16);
        if ([next isEqual:@"other"]) exit(17);
        if ([next isEqual:@"done"]) {
            [view evaluateJavaScript:@"void window.__TAURI_INTERNALS__.invoke('app_exit')" completionHandler:nil];
            return;
        }
        if (![@[@"mode", @"launch", @"profiles", @"settings", @"portal"] containsObject:next]) exit(12);
        NSString *name = [NSString stringWithFormat:@"%@-%@.png", phase, next];
        NSString *path = [env[@"POROS_UI_OUTPUT"] stringByAppendingPathComponent:name];
        [view takeSnapshotWithConfiguration:nil completionHandler:^(NSImage *image, NSError *error) {
            if (error || !saveSnapshot(image, path)) exit(13);
            [self performSelector:@selector(runStep:) withObject:next afterDelay:0.2];
        }];
    }];
}

+ (void)start {
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC / 2), dispatch_get_main_queue(), ^{
        [self runStep:@"open"];
    });
}
@end
