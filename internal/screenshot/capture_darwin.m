#import "bridge.h"
#import <ScreenCaptureKit/ScreenCaptureKit.h>

int fjAllowed(void) { return CGPreflightScreenCaptureAccess(); }

static void failed(NSString *message) {
    dispatch_async(dispatch_get_main_queue(), ^{
        fjAlert(message);
        fjFinish(NULL, 0);
    });
}

// Cache pre-built SCContentFilter handles per display so normal hotkeys
// (hide == NO) skip both SCShareableContent XPC enumeration and filter setup.
// Invalidated automatically on display configuration changes and capture errors.
static NSMutableDictionary<NSNumber *, id> *cachedFilters;
static id displayLock;

static void initDisplayCache(void) {
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        displayLock = [NSObject new];
        cachedFilters = [NSMutableDictionary dictionary];
    });
}

static void storeCachedDisplays(NSArray *displays) API_AVAILABLE(macos(14.0)) {
    initDisplayCache();
    NSMutableDictionary<NSNumber *, id> *next = [NSMutableDictionary dictionaryWithCapacity:displays.count];
    for (SCDisplay *d in displays) {
        SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:d excludingWindows:@[]];
        if (filter)
            next[@(d.displayID)] = filter;
    }
    @synchronized(displayLock) {
        [cachedFilters removeAllObjects];
        [cachedFilters addEntriesFromDictionary:next];
    }
}

static SCContentFilter *lookupCachedFilter(CGDirectDisplayID displayID) API_AVAILABLE(macos(14.0)) {
    initDisplayCache();
    @synchronized(displayLock) {
        return (SCContentFilter *)cachedFilters[@(displayID)];
    }
}

static void clearCachedDisplays(void) {
    initDisplayCache();
    @synchronized(displayLock) {
        [cachedFilters removeAllObjects];
    }
}

static void warmDisplaysAsync(void) {
    if (!fjAllowed())
        return;
    if (@available(macOS 14.0, *)) {
        [SCShareableContent
            getShareableContentExcludingDesktopWindows:YES
                                   onScreenWindowsOnly:YES
                                     completionHandler:^(SCShareableContent *content, NSError *error) {
                                         if (content && !error)
                                             storeCachedDisplays(content.displays);
                                     }];
    }
}

void fjWarmup(void) {
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        initDisplayCache();
        // Zero-side-effect background warmup shortly after launch:
        // 1. Pre-warm ScreenCaptureKit XPC service & pre-build SCContentFilter handles
        //    (strictly gated on fjAllowed() so this never prompts or captures pixels).
        // 2. Pre-warm SF Symbols catalog and an off-screen 1x1 reusable overlay shell.
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1200 * NSEC_PER_MSEC)),
                       dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
                           warmDisplaysAsync();
                           dispatch_async(dispatch_get_main_queue(), ^{
                               fjWarmToolbarIcons();
                               fjWarmOverlay();
                           });
                       });
        dispatch_async(dispatch_get_main_queue(), ^{
            [NSNotificationCenter.defaultCenter
                addObserverForName:NSApplicationDidChangeScreenParametersNotification
                            object:nil
                             queue:nil
                        usingBlock:^(NSNotification *note) {
                            clearCachedDisplays();
                            warmDisplaysAsync();
                        }];
        });
    });
}

// Collect visible window bounds off the main thread in parallel with screen capture.
static NSArray<NSValue *> *collectWindowRects(CGWindowID skip, NSPoint origin) {
    NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
        kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
    NSMutableArray<NSValue *> *rects = [NSMutableArray arrayWithCapacity:windows.count];
    for (NSDictionary *w in windows) {
        if ([w[(id)kCGWindowNumber] unsignedIntValue] == skip || [w[(id)kCGWindowLayer] intValue] != 0)
            continue;
        CGRect rect;
        if (CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)w[(id)kCGWindowBounds], &rect) &&
            rect.size.width > 24 && rect.size.height > 24) {
            NSRect rel = NSMakeRect(rect.origin.x - origin.x, rect.origin.y - origin.y, rect.size.width,
                                    rect.size.height);
            [rects addObject:[NSValue valueWithRect:rel]];
        }
    }
    return rects;
}

static int elapsedMs(CFAbsoluteTime since) {
    double ms = (CFAbsoluteTimeGetCurrent() - since) * 1000.0;
    return ms < 0 ? 0 : (int)llround(ms);
}

static void beginCapture(NSScreen *screen, CGWindowID skip, int mode, CFAbsoluteTime tStart)
    API_AVAILABLE(macos(14.0)) {
    CGDirectDisplayID display = [screen.deviceDescription[@"NSScreenNumber"] unsignedIntValue];
    NSSize size = screen.frame.size;
    CGFloat scale = screen.backingScaleFactor;
    CGFloat flip = NSScreen.screens.firstObject.frame.size.height;
    NSPoint origin = NSMakePoint(screen.frame.origin.x, flip - NSMaxY(screen.frame));

    // Fetch on-screen window geometry in parallel on a background queue so it
    // never blocks the main thread after the screenshot arrives.
    dispatch_group_t winGroup = dispatch_group_create();
    __block NSArray<NSValue *> *windowRects = nil;
    __block int winlistMs = 0;
    dispatch_group_async(winGroup, dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        CFAbsoluteTime tWin = CFAbsoluteTimeGetCurrent();
        windowRects = collectWindowRects(skip, origin);
        winlistMs = elapsedMs(tWin);
    });

    SCStreamConfiguration *config = [SCStreamConfiguration new];
    config.width = lround(size.width * scale);
    config.height = lround(size.height * scale);
    config.pixelFormat = kCVPixelFormatType_32BGRA;
    config.scalesToFit = NO;
    config.showsCursor = NO;
    // Match the display's native color space (e.g. Display P3 on Apple Silicon Macs)
    // instead of forcing a full-screen ColorSync sRGB conversion during capture.
    CGColorSpaceRef nativeCS = screen.colorSpace.CGColorSpace;
    CFStringRef csName = nativeCS ? CGColorSpaceGetName(nativeCS) : NULL;
    if (csName)
        config.colorSpaceName = csName;

    void (^present)(CGImageRef, int, int, int) =
        ^(CGImageRef image, int fastPath, int shareableMs, int captureMs) {
            CGImageRetain(image);
            dispatch_group_notify(winGroup, dispatch_get_main_queue(), ^{
                CFAbsoluteTime tShow = CFAbsoluteTimeGetCurrent();
                fjInit(size.width, size.height);
                for (NSValue *v in windowRects) {
                    NSRect r = v.rectValue;
                    fjWindow(r.origin.x, r.origin.y, r.size.width, r.size.height);
                }
                NSImage *source = [[NSImage alloc] initWithCGImage:image size:size];
                fjShow(image, source, screen, mode);
                CGImageRelease(image);
                int showMs = elapsedMs(tShow);
                int totalMs = elapsedMs(tStart);
                fjLogTiming(fastPath, shareableMs, captureMs, winlistMs, showMs, totalMs);
            });
        };

    void (^captureViaShareableContent)(void) = ^{
        CFAbsoluteTime tShare = CFAbsoluteTimeGetCurrent();
        [SCShareableContent
            getShareableContentExcludingDesktopWindows:YES
                                   onScreenWindowsOnly:YES
                                     completionHandler:^(SCShareableContent *content, NSError *error) {
                                         int shareMs = elapsedMs(tShare);
                                         if (content && !error)
                                             storeCachedDisplays(content.displays);
                                         SCDisplay *target = nil;
                                         for (SCDisplay *d in content.displays)
                                             if (d.displayID == display)
                                                 target = d;
                                         if (!target) {
                                             failed(@"无法读取屏幕，请在系统设置中检查飞简的屏幕录制权限。");
                                             return;
                                         }
                                         NSMutableArray *excluded = [NSMutableArray array];
                                         if (skip != 0) {
                                             for (SCWindow *w in content.windows)
                                                 if (w.windowID == skip)
                                                     [excluded addObject:w];
                                         }
                                         SCContentFilter *filter =
                                             [[SCContentFilter alloc] initWithDisplay:target
                                                                     excludingWindows:excluded];
                                         CFAbsoluteTime tCap = CFAbsoluteTimeGetCurrent();
                                         [SCScreenshotManager
                                             captureImageWithFilter:filter
                                                      configuration:config
                                                  completionHandler:^(CGImageRef image, NSError *err) {
                                                      int capMs = elapsedMs(tCap);
                                                      if (!image) {
                                                          clearCachedDisplays();
                                                          failed(@"截图失败，请重试或检查屏幕录制权限。");
                                                          return;
                                                      }
                                                      present(image, 0, shareMs, capMs);
                                                  }];
                                     }];
    };

    // Fast path: when no window needs to be excluded and we have a pre-warmed
    // SCContentFilter, capture directly without waiting for SCShareableContent.
    if (skip == 0) {
        SCContentFilter *cached = lookupCachedFilter(display);
        if (cached) {
            CFAbsoluteTime tCap = CFAbsoluteTimeGetCurrent();
            [SCScreenshotManager captureImageWithFilter:cached
                                          configuration:config
                                      completionHandler:^(CGImageRef image, NSError *err) {
                                          int capMs = elapsedMs(tCap);
                                          if (image) {
                                              present(image, 1, 0, capMs);
                                              return;
                                          }
                                          // Cached filter became stale (e.g. after sleep/wake):
                                          // refresh once cleanly instead of failing.
                                          clearCachedDisplays();
                                          captureViaShareableContent();
                                      }];
            return;
        }
    }
    captureViaShareableContent();
}

void fjStart(uintptr_t window, int hide, int mode) {
    CFAbsoluteTime tStart = CFAbsoluteTimeGetCurrent();
    CGWindowID skip = hide ? (CGWindowID)[(__bridge NSWindow *)(void *)window windowNumber] : 0;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!fjAllowed() && !CGRequestScreenCaptureAccess() && !fjAllowed()) {
            // runModal spins a nested event loop. Keep the capture busy until
            // it returns so a second hotkey cannot stack another alert.
            NSAlert *a = [NSAlert new];
            a.messageText = @"当前版本还不能截屏";
            a.informativeText = @"请在「屏幕与系统录音」中允许飞简，然后退出并重新打开。"
                                @"\n\n如果已经开启，重启仍无效，请从列表移除旧的飞简，再添加「应用程序」里的飞简。";
            [a addButtonWithTitle:@"打开系统设置"];
            [a addButtonWithTitle:@"取消"];
            NSModalResponse response = [a runModal];
            if (response == NSAlertFirstButtonReturn)
                [NSWorkspace.sharedWorkspace
                    openURL:[NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.security?"
                                                 @"Privacy_ScreenCapture"]];
            fjFinish(NULL, 0);
            return;
        }
        NSScreen *screen = NSScreen.mainScreen;
        for (NSScreen *d in NSScreen.screens)
            if (NSPointInRect(NSEvent.mouseLocation, d.frame))
                screen = d;
        if (@available(macOS 14.0, *)) {
            beginCapture(screen, skip, mode, tStart);
        } else
            failed(@"截图需要 macOS 14 或更高版本");
    });
}
