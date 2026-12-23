#import "bridge.h"
#import <QuartzCore/QuartzCore.h>

@interface FJOverlay : NSPanel
@end
@implementation FJOverlay
- (BOOL)canBecomeKeyWindow {
    return YES;
}
@end
static FJOverlay *overlay;

@interface FJCanvas : NSView <NSTextFieldDelegate>
@property(strong) NSImage *source;
@property(strong) NSView *bar, *styles;
@property BOOL styleOpen;
@property(weak) NSButton *hovered;
@property(strong) NSTextField *input;
@property int mode;
@property NSPoint pointer;
@property NSPoint anchor;
@end

@implementation FJCanvas
- (BOOL)isFlipped {
    return YES;
}
- (BOOL)acceptsFirstResponder {
    return YES;
}
- (BOOL)acceptsFirstMouse:(NSEvent *)e {
    return YES;
}
- (BOOL)needsPanelToBecomeKey {
    return YES;
}
- (void)resetCursorRects {
    [self addCursorRect:self.bounds cursor:NSCursor.crosshairCursor];
}
- (void)refresh {
    FJState state = fjState();
    fjPosition(self.bar, state);
    fjLayoutStyles(self.styles, self.bar, state, self.styleOpen && state.tool != 8);
    [self updatePointer:self.pointer];
    self.needsDisplay = YES;
}
- (void)commitLabel {
    if (!self.input)
        return;
    NSTextField *field = self.input;
    self.input = nil;
    field.delegate = nil;
    fjEvent(3, self.anchor.x, self.anchor.y, (char *)field.stringValue.UTF8String);
    [field removeFromSuperview];
    [self.window makeFirstResponder:self];
    [self refresh];
}
- (BOOL)control:(NSControl *)control textView:(NSTextView *)textView doCommandBySelector:(SEL)selector {
    if (selector != @selector(cancelOperation:))
        return NO;
    self.input.stringValue = @"";
    [self commitLabel];
    return YES;
}
- (void)controlTextDidEndEditing:(NSNotification *)note {
    [self commitLabel];
}
- (void)mouseMoved:(NSEvent *)e {
    self.pointer = [self convertPoint:e.locationInWindow fromView:nil];
    [self updatePointer:self.pointer];
    if (!fjState().area.w)
        self.needsDisplay = YES;
}
- (void)updatePointer:(NSPoint)p {
    NSButton *hover = nil;
    BOOL controls = NO;
    for (NSView *bar in @[ self.bar, self.styles ]) {
        if (bar.hidden || !NSPointInRect(p, bar.frame))
            continue;
        controls = YES;
        for (NSButton *b in bar.subviews)
            if (!b.hidden && b.enabled && NSPointInRect([bar convertPoint:p fromView:self], b.frame)) {
                hover = b;
                break;
            }
    }
    if (hover != self.hovered) {
        fjButtonHover(self.hovered, NO);
        self.hovered = hover;
        fjButtonHover(hover, YES);
        fjLayoutStyles(self.styles, self.bar, fjState(), !self.styles.hidden);
        self.needsDisplay = YES;
    }
    NSCursor *cursor = controls ? (hover ? NSCursor.pointingHandCursor : NSCursor.arrowCursor)
                                : fjCursor(fjEvent(13, p.x, p.y, NULL));
    [cursor set];
}
- (void)mouseDown:(NSEvent *)e {
    [self commitLabel];
    NSPoint p = [self convertPoint:e.locationInWindow fromView:nil];
    self.pointer = p;
    FJState state = fjState();
    if (e.clickCount == 2 && state.tool == 0 && NSPointInRect(p, fjRect(state.area))) {
        [self finish:19];
        return;
    }
    if (fjEvent(0, p.x, p.y, NULL)) {
        self.anchor = p;
        CGFloat w = MIN(330, self.bounds.size.width - p.x);
        self.input = [[NSTextField alloc]
            initWithFrame:NSMakeRect(MIN(p.x, self.bounds.size.width - 110), p.y, MAX(w, 100), 46)];
        self.input.delegate = self;
        self.input.font = [NSFont systemFontOfSize:12 + 4 * state.width weight:NSFontWeightSemibold];
        self.input.textColor = fjColor(state.color);
        self.input.backgroundColor = [NSColor colorWithWhite:.28 alpha:.88];
        self.input.placeholderString = @"输入文字";
        [self addSubview:self.input];
        [self.window makeFirstResponder:self.input];
    }
    [self refresh];
}
- (void)mouseDragged:(NSEvent *)e {
    self.pointer = [self convertPoint:e.locationInWindow fromView:nil];
    fjEvent((e.modifierFlags & NSEventModifierFlagShift) ? 11 : 1, self.pointer.x, self.pointer.y, NULL);
    [self refresh];
}
- (void)mouseUp:(NSEvent *)e {
    NSPoint p = [self convertPoint:e.locationInWindow fromView:nil];
    fjEvent((e.modifierFlags & NSEventModifierFlagShift) ? 12 : 2, p.x, p.y, NULL);
    if (self.mode == 2 && fjState().area.w)
        [self finish:14];
    else
        [self refresh];
}
- (void)rightMouseDown:(NSEvent *)e {
    if (self.input) {
        self.input.stringValue = @"";
        [self commitLabel];
        return;
    }
    if (fjEvent(10, 0, 0, NULL)) {
        self.styleOpen = NO;
        [self refresh];
    } else
        [self finish:18];
}
- (void)keyDown:(NSEvent *)e {
    BOOL cmd = e.modifierFlags & NSEventModifierFlagCommand;
    if (e.keyCode >= 123 && e.keyCode <= 126) {
        int step = (e.modifierFlags & NSEventModifierFlagShift) ? 10 : 1;
        fjEvent(9, e.keyCode < 125 ? (e.keyCode == 124 ? step : -step) : 0,
                e.keyCode >= 125 ? (e.keyCode == 125 ? step : -step) : 0, NULL);
        [self refresh];
    } else if (e.keyCode == 53) {
        if (fjState().dragging) {
            fjEvent(10, 0, 0, NULL);
            [self refresh];
        } else
            [self finish:18];
    } else if (e.keyCode == 36 || e.keyCode == 76)
        [self finish:19];
    else if (cmd && e.keyCode == 8)
        [self finish:17];
    else if (cmd && e.keyCode == 1)
        [self finish:16];
    else if (cmd && e.keyCode == 35)
        [self finish:15];
    else if (cmd && e.keyCode == 6) {
        fjEvent((e.modifierFlags & NSEventModifierFlagShift) ? 5 : 4, 0, 0, NULL);
        [self refresh];
    } else if (e.keyCode == 51 || e.keyCode == 117) {
        fjEvent(6, 0, 0, NULL);
        [self refresh];
    } else
        [super keyDown:e];
}
- (BOOL)performKeyEquivalent:(NSEvent *)event {
    if (!self.input && (event.modifierFlags & NSEventModifierFlagCommand) &&
        (event.keyCode == 8 || event.keyCode == 1 || event.keyCode == 35 || event.keyCode == 6)) {
        [self keyDown:event];
        return YES;
    }
    return [super performKeyEquivalent:event];
}
- (void)choose:(NSMenuItem *)sender {
    fjChoose((int)sender.tag);
    [self refresh];
}
- (void)action:(NSButton *)sender {
    [self commitLabel];
    int k = (int)sender.tag;
    if (k < 10) {
        fjEvent(7, k, 0, NULL);
        self.styleOpen = fjState().tool != 0;
    } else if (k == 10)
        self.styleOpen = !self.styleOpen;
    else if (k < 14)
        fjEvent(k - 7, 0, 0, NULL);
    else {
        [self finish:k];
        return;
    }
    [self.window makeFirstResponder:self];
    [self refresh];
}
- (void)finish:(int)action {
    if (!overlay)
        return;
    [self commitLabel];
    NSRect area = fjRect(fjState().area);
    if (action != 18 && NSIsEmptyRect(area))
        return;
    NSRect frame = overlay.frame;
    NSRect target = NSMakeRect(frame.origin.x + area.origin.x, NSMaxY(frame) - NSMaxY(area), area.size.width,
                               area.size.height);
    NSImage *result = action == 18 ? nil : fjFlatten(area, overlay.backingScaleFactor);
    int mode = self.mode;
    FJOverlay *win = overlay;
    overlay = nil;
    fjPaint(nil);
    self.source = nil;
    self.hovered = nil;
    self.layer.contents = nil;
    // Shrink and flush the backing store before closing so QuartzCore releases
    // the full-screen Whippet IOSurface instead of caching it in-process.
    [win orderOut:nil];
    win.contentView = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 1, 1)];
    [win setFrame:NSMakeRect(0, 0, 1, 1) display:YES];
    [CATransaction flush];
    [win close];
    win = nil;
    NSData *data = nil;
    if (action == 19 && mode == 1) {
        NSBitmapImageRep *bitmap = (NSBitmapImageRep *)result.representations.firstObject;
        data = [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
    }
    int inserted = fjFinish((void *)data.bytes, (int)data.length);
    if (action == 19 && mode == 1 && !inserted) {
        fjCopy(result);
        fjAlert(@"当前会话无法插入截图，图片已复制到剪贴板。");
    }
    if (action == 15)
        fjPin(result, target);
    else if (action == 16)
        fjSave(result);
    else if (action == 14)
        fjRecognize(result, mode == 2);
    else if (action == 17 || (action == 19 && mode == 0))
        fjCopy(result);
}
- (void)drawRect:(NSRect)dirty {
    fjPreview(self.source, self.bounds, self.mode, self.pointer, self.hovered.toolTip,
              self.window.backingScaleFactor);
}
@end

void fjShow(NSImage *image, NSScreen *screen, int mode) {
    fjLoadStyle();
    fjPaint(image);
    overlay =
        [[FJOverlay alloc] initWithContentRect:screen.frame
                                     styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                       backing:NSBackingStoreBuffered
                                         defer:NO];
    overlay.releasedWhenClosed = NO;
    overlay.colorSpace = NSColorSpace.sRGBColorSpace;
    overlay.depthLimit = NSWindowDepthTwentyfourBitRGB;
    overlay.level = NSScreenSaverWindowLevel;
    overlay.acceptsMouseMovedEvents = YES;
    overlay.hidesOnDeactivate = NO;
    overlay.canHide = NO;
    overlay.hasShadow = NO;
    overlay.collectionBehavior =
        NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
    [overlay setFrame:screen.frame display:NO];
    FJCanvas *v = [[FJCanvas alloc] initWithFrame:NSMakeRect(0, 0, image.size.width, image.size.height)];
    v.wantsLayer = YES;
    v.layer.contentsFormat = kCAContentsFormatRGBA8Uint;
    v.source = image;
    v.mode = mode;
    overlay.contentView = v;
    v.pointer = [v convertPoint:overlay.mouseLocationOutsideOfEventStream fromView:nil];
    v.bar = fjBar(v, mode);
    v.styles = fjStyles(v);
    [v addSubview:v.styles];
    [v addSubview:v.bar];
    [v refresh];
    [overlay makeKeyAndOrderFront:nil];
    [overlay makeFirstResponder:v];
}
