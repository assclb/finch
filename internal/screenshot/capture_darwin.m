#import "bridge.h"
#import <ScreenCaptureKit/ScreenCaptureKit.h>

int fjAllowed(void) { return CGPreflightScreenCaptureAccess(); }

static void failed(NSString *message) {
    dispatch_async(dispatch_get_main_queue(), ^{
        fjAlert(message);
        fjFinish(NULL, 0);
    });
}

static void beginCapture(NSScreen *screen, CGWindowID skip, int mode) API_AVAILABLE(macos(14.0)) {
    CGDirectDisplayID display = [screen.deviceDescription[@"NSScreenNumber"] unsignedIntValue];
    NSSize size = screen.frame.size;
    CGFloat scale = screen.backingScaleFactor;
    CGFloat flip = NSScreen.screens.firstObject.frame.size.height;
    NSPoint origin = NSMakePoint(screen.frame.origin.x, flip - NSMaxY(screen.frame));
    void (^received)(CGImageRef, NSError *) = ^(CGImageRef image, NSError *err) {
        if (!image) {
            failed(@"截图失败，请重试或检查屏幕录制权限。");
            return;
        }
        CGImageRetain(image);
        dispatch_async(dispatch_get_main_queue(), ^{
            fjInit(size.width, size.height);
            NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
                kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
            for (NSDictionary *w in windows) {
                if ([w[(id)kCGWindowNumber] unsignedIntValue] == skip || [w[(id)kCGWindowLayer] intValue] != 0)
                    continue;
                CGRect rect;
                if (CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)w[(id)kCGWindowBounds],
                                                           &rect) &&
                    rect.size.width > 24 && rect.size.height > 24)
                    fjWindow(rect.origin.x - origin.x, rect.origin.y - origin.y, rect.size.width,
                             rect.size.height);
            }
            NSImage *source = [[NSImage alloc] initWithCGImage:image size:size];
            CGImageRelease(image);
            fjShow(source, screen, mode);
        });
    };
    void (^prepare)(SCShareableContent *, NSError *) = ^(SCShareableContent *content, NSError *error) {
        SCDisplay *target = nil;
        for (SCDisplay *d in content.displays)
            if (d.displayID == display)
                target = d;
        if (!target) {
            failed(@"无法读取屏幕，请在系统设置中检查飞简的屏幕录制权限。");
            return;
        }
        NSMutableArray *excluded = [NSMutableArray array];
        for (SCWindow *w in content.windows)
            if (w.windowID == skip)
                [excluded addObject:w];
        SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:target excludingWindows:excluded];
        SCStreamConfiguration *config = [SCStreamConfiguration new];
        config.width = lround(size.width * scale);
        config.height = lround(size.height * scale);
        config.pixelFormat = kCVPixelFormatType_32BGRA;
        config.colorSpaceName = kCGColorSpaceSRGB;
        config.showsCursor = NO;
        [SCScreenshotManager captureImageWithFilter:filter configuration:config completionHandler:received];
    };
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO
                                               onScreenWindowsOnly:YES
                                                 completionHandler:prepare];
}

void fjStart(uintptr_t window, int hide, int mode) {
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
            beginCapture(screen, skip, mode);
        } else
            failed(@"截图需要 macOS 14 或更高版本");
    });
}
