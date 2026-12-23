#import "bridge.h"
#import <Vision/Vision.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>

void fjAlert(NSString *s) {
    NSAlert *a = [NSAlert new];
    a.messageText = s;
    [a runModal];
}

void fjCopy(NSImage *image) {
    NSPasteboard *board = NSPasteboard.generalPasteboard;
    NSBitmapImageRep *bitmap = (NSBitmapImageRep *)image.representations.firstObject;
    NSData *png = [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
    if (!png) {
        fjAlert(@"复制图片失败");
        return;
    }
    [board clearContents];
    [board setData:png forType:NSPasteboardTypePNG];
}

static NSMutableSet<NSPanel *> *pins;
static NSMenuItem *item(id target, NSString *name, SEL action) {
    NSMenuItem *i = [[NSMenuItem alloc] initWithTitle:name action:action keyEquivalent:@""];
    i.target = target;
    return i;
}
@interface FJPinView : NSImageView
@property(weak) NSButton *closeButton;
@end
@implementation FJPinView
- (void)layout {
    [super layout];
    CGFloat side = MIN(24, MIN(NSWidth(self.bounds), NSHeight(self.bounds)));
    CGFloat x = MAX(0, NSWidth(self.bounds) - side - 8);
    CGFloat inset = MIN(8, NSHeight(self.bounds) - side);
    CGFloat y = self.isFlipped ? inset : NSHeight(self.bounds) - side - inset;
    self.closeButton.frame = NSMakeRect(x, y, side, side);
    self.closeButton.layer.cornerRadius = side / 2;
}
- (void)mouseEntered:(NSEvent *)event {
    self.closeButton.hidden = NO;
    self.layer.borderWidth = 1;
}
- (void)mouseExited:(NSEvent *)event {
    self.closeButton.hidden = YES;
    self.layer.borderWidth = 0;
}
- (BOOL)acceptsFirstMouse:(NSEvent *)event {
    return YES;
}
- (BOOL)acceptsFirstResponder {
    return YES;
}
- (BOOL)needsPanelToBecomeKey {
    return YES;
}
- (void)mouseDown:(NSEvent *)event {
    if (event.clickCount == 2)
        [self closePin:nil];
    else
        [self.window performWindowDragWithEvent:event];
}
- (void)copy:(id)sender {
    fjCopy(self.image);
}
- (void)savePin:(id)sender {
    fjSave(self.image);
}
- (void)ocr:(id)sender {
    fjRecognize(self.image, NO);
}
- (void)closePin:(id)sender {
    [self.window close];
}
- (void)keyDown:(NSEvent *)e {
    if (e.keyCode == 53 || (e.modifierFlags & NSEventModifierFlagCommand && e.keyCode == 13))
        [self closePin:nil];
    else if (e.modifierFlags & NSEventModifierFlagCommand && e.keyCode == 8)
        [self copy:nil];
    else
        [super keyDown:e];
}
- (void)scaleTo:(CGFloat)scale {
    NSRect f = self.window.frame;
    NSSize s = self.image.size;
    scale = MAX(MIN(1, 40 / MAX(s.width, s.height)), MIN(scale, 5));
    NSPoint anchor = NSEvent.mouseLocation;
    if (!NSPointInRect(anchor, f))
        anchor = NSMakePoint(NSMidX(f), NSMidY(f));
    CGFloat factor = s.width * scale / f.size.width;
    NSRect dest = NSMakeRect(anchor.x - (anchor.x - NSMinX(f)) * factor,
                             anchor.y - (anchor.y - NSMinY(f)) * factor, s.width * scale, s.height * scale);
    NSRect bounds = self.window.screen.visibleFrame;
    dest.origin.x = MAX(NSMinX(bounds) + 24 - dest.size.width, MIN(NSMaxX(bounds) - 24, dest.origin.x));
    dest.origin.y = MAX(NSMinY(bounds) + 24 - dest.size.height, MIN(NSMaxY(bounds) - 24, dest.origin.y));
    [self.window setFrame:dest display:YES];
}
- (void)resetSize:(id)sender {
    [self scaleTo:1];
}
- (void)scrollWheel:(NSEvent *)event {
    CGFloat delta = event.scrollingDeltaY * (event.hasPreciseScrollingDeltas ? .006 : .09);
    [self scaleTo:self.bounds.size.width / self.image.size.width * exp(delta)];
}
- (void)magnifyWithEvent:(NSEvent *)event {
    [self scaleTo:self.bounds.size.width / self.image.size.width * (1 + event.magnification)];
}
- (NSMenu *)menuForEvent:(NSEvent *)event {
    NSMenu *m = [NSMenu new];
    [m addItem:item(self, @"复制图片", @selector(copy:))];
    [m addItem:item(self, @"存储为 PNG…", @selector(savePin:))];
    [m addItem:item(self, @"提取文字", @selector(ocr:))];
    [m addItem:item(self, @"恢复原始大小", @selector(resetSize:))];
    [m addItem:NSMenuItem.separatorItem];
    [m addItem:item(self, @"关闭贴图", @selector(closePin:))];
    return m;
}
- (void)rightMouseDown:(NSEvent *)event {
    [NSMenu popUpContextMenu:[self menuForEvent:event] withEvent:event forView:self];
}
@end

@interface FJPanel : NSPanel
@end
@implementation FJPanel
- (BOOL)canBecomeKeyWindow {
    return YES;
}
- (void)close {
    [super close];
    [pins removeObject:self];
}
@end

static FJPanel *makePanel(NSRect frame) {
    FJPanel *p =
        [[FJPanel alloc] initWithContentRect:frame
                                   styleMask:NSWindowStyleMaskNonactivatingPanel | NSWindowStyleMaskBorderless
                                     backing:NSBackingStoreBuffered
                                       defer:NO];
    p.releasedWhenClosed = NO;
    p.level = NSFloatingWindowLevel;
    p.hidesOnDeactivate = NO;
    p.canHide = NO;
    p.collectionBehavior =
        NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
    if (!pins)
        pins = [NSMutableSet set];
    [pins addObject:p];
    return p;
}

int fjPinCount(void) {
    int count = 0;
    for (NSPanel *p in pins)
        if ([p.contentView isKindOfClass:FJPinView.class])
            count++;
    return count;
}
void fjPin(NSImage *image, NSRect frame) {
    FJPanel *p = makePanel(frame);
    p.title = @"飞简贴图";
    p.hasShadow = YES;
    FJPinView *v = [[FJPinView alloc] initWithFrame:NSMakeRect(0, 0, frame.size.width, frame.size.height)];
    v.wantsLayer = YES;
    v.layer.borderColor = NSColor.systemBlueColor.CGColor;
    v.image = image;
    v.imageScaling = NSImageScaleAxesIndependently;
    v.toolTip = @"拖动移动 · 滚轮缩放 · 右键更多 · 双击关闭";
    p.contentView = v;
    NSButton *close = [NSButton buttonWithImage:[NSImage imageWithSystemSymbolName:@"xmark"
                                                          accessibilityDescription:@"关闭贴图"]
                                         target:v
                                         action:@selector(closePin:)];
    close.bordered = NO;
    close.image = [close.image imageWithSymbolConfiguration:
        [NSImageSymbolConfiguration configurationWithPointSize:11 weight:NSFontWeightSemibold]];
    close.wantsLayer = YES;
    close.layer.backgroundColor = [NSColor colorWithWhite:.08 alpha:.78].CGColor;
    close.contentTintColor = NSColor.whiteColor;
    close.toolTip = @"关闭贴图";
    [close setAccessibilityLabel:@"关闭贴图"];
    v.closeButton = close;
    close.hidden = YES;
    [v addSubview:close];
    v.needsLayout = YES;
    [v addTrackingArea:[[NSTrackingArea alloc] initWithRect:NSZeroRect
                                                    options:NSTrackingMouseEnteredAndExited |
                                                            NSTrackingActiveAlways | NSTrackingInVisibleRect
                                                      owner:v
                                                   userInfo:nil]];
    [p orderFrontRegardless];
    [p makeFirstResponder:v];
}

void fjSave(NSImage *image) {
    NSSavePanel *save = NSSavePanel.savePanel;
    save.allowedContentTypes = @[ UTTypePNG ];
    save.nameFieldStringValue = @"飞简截图.png";
    save.level = NSFloatingWindowLevel + 1;
    [save beginWithCompletionHandler:^(NSModalResponse result) {
        if (result != NSModalResponseOK)
            return;
        NSBitmapImageRep *bitmap = (NSBitmapImageRep *)image.representations.firstObject;
        NSData *data = [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        if (![data writeToURL:save.URL atomically:YES])
            fjAlert(@"保存截图失败");
    }];
}

@interface FJTextPanel : FJPanel
@property(strong) NSTextView *text;
- (void)copyAll:(id)sender;
@end
static void copyText(NSString *s) {
    [NSPasteboard.generalPasteboard clearContents];
    [NSPasteboard.generalPasteboard setString:s forType:NSPasteboardTypeString];
}
@implementation FJTextPanel
- (void)copyAll:(id)sender {
    copyText(self.text.string);
    [self close];
}
- (void)cancelOperation:(id)sender {
    [self close];
}
@end

static void showText(NSString *value) {
    FJTextPanel *p = [[FJTextPanel alloc]
        initWithContentRect:NSMakeRect(0, 0, 440, 300)
                  styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskResizable |
                            NSWindowStyleMaskNonactivatingPanel
                    backing:NSBackingStoreBuffered
                      defer:NO];
    p.title = @"提取文字";
    p.releasedWhenClosed = NO;
    p.level = NSFloatingWindowLevel + 1;
    p.hidesOnDeactivate = NO;
    p.minSize = NSMakeSize(280, 160);
    if (!pins)
        pins = [NSMutableSet set];
    [pins addObject:p];
    NSScrollView *scroll = [NSTextView scrollableTextView];
    scroll.frame = NSMakeRect(12, 48, 416, 240);
    scroll.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    p.text = scroll.documentView;
    p.text.richText = NO;
    p.text.font = [NSFont systemFontOfSize:15];
    p.text.textContainerInset = NSMakeSize(8, 8);
    p.text.string = value;
    [p.contentView addSubview:scroll];
    NSButton *b = [NSButton buttonWithTitle:@"复制全部" target:p action:@selector(copyAll:)];
    b.frame = NSMakeRect(325, 9, 108, 30);
    b.autoresizingMask = NSViewMinXMargin | NSViewMaxYMargin;
    [p.contentView addSubview:b];
    [p center];
    [p makeKeyAndOrderFront:nil];
    [p makeFirstResponder:p.text];
}
NSString *fjRead(CGImageRef image) {
    VNRecognizeTextRequest *request = [VNRecognizeTextRequest new];
    request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
    request.recognitionLanguages = @[ @"zh-Hans", @"en-US" ];
    VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:image options:@{}];
    if (![handler performRequests:@[ request ] error:nil])
        return nil;
    NSMutableArray *lines = [NSMutableArray array];
    for (VNRecognizedTextObservation *r in request.results) {
        NSString *text = [r topCandidates:1].firstObject.string;
        if (text.length)
            [lines addObject:text];
    }
    return [lines componentsJoinedByString:@"\n"];
}
void fjRecognize(NSImage *image, BOOL copy) {
    CGImageRef cg = CGImageRetain([image CGImageForProposedRect:nil context:nil hints:nil]);
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        @autoreleasepool {
            NSString *value = fjRead(cg);
            CGImageRelease(cg);
            dispatch_async(dispatch_get_main_queue(), ^{
                if (!value.length)
                    fjAlert(value ? @"未识别到文字，请扩大选区重试" : @"文字识别失败");
                else if (copy)
                    copyText(value);
                else
                    showText(value);
            });
        }
    });
}

void fjRecognizeData(const void *bytes, int len) {
    if (!bytes || len <= 0)
        return;
    NSData *data = [NSData dataWithBytes:bytes length:(NSUInteger)len];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSImage *img = [[NSImage alloc] initWithData:data];
        if (!img || img.size.width <= 0 || img.size.height <= 0) {
            fjAlert(@"无法识别该图片");
            return;
        }
        fjRecognize(img, NO);
    });
}

void fjPinData(const void *bytes, int len) {
    if (!bytes || len <= 0)
        return;
    NSData *data = [NSData dataWithBytes:bytes length:(NSUInteger)len];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSImage *img = [[NSImage alloc] initWithData:data];
        if (!img || img.size.width <= 0 || img.size.height <= 0) {
            fjAlert(@"无法打开独立图片窗");
            return;
        }
        NSScreen *screen = NSScreen.mainScreen ?: NSScreen.screens.firstObject;
        NSRect vis = screen ? screen.visibleFrame : NSMakeRect(0, 0, 1280, 800);
        CGFloat maxW = vis.size.width * 0.72;
        CGFloat maxH = vis.size.height * 0.72;
        NSSize sz = img.size;
        NSBitmapImageRep *rep = (NSBitmapImageRep *)img.representations.firstObject;
        if ([rep isKindOfClass:NSBitmapImageRep.class] && rep.pixelsWide > 0 && rep.pixelsHigh > 0) {
            CGFloat backing = screen ? MAX(1.0, screen.backingScaleFactor) : 2.0;
            sz = NSMakeSize(rep.pixelsWide / backing, rep.pixelsHigh / backing);
        }
        CGFloat scale = 1.0;
        if (sz.width > maxW)
            scale = MIN(scale, maxW / sz.width);
        if (sz.height > maxH)
            scale = MIN(scale, maxH / sz.height);
        CGFloat minDim = 180.0;
        if (sz.width * scale < minDim && sz.height * scale < minDim) {
            scale = MIN(minDim / MAX(sz.width, sz.height), MIN(maxW / sz.width, maxH / sz.height));
        }
        CGFloat w = MAX(64.0, round(sz.width * scale));
        CGFloat h = MAX(64.0, round(sz.height * scale));
        NSRect frame = NSMakeRect(round(NSMidX(vis) - w / 2.0), round(NSMidY(vis) - h / 2.0), w, h);
        fjPin(img, frame);
    });
}
