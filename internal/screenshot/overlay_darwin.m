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
static FJOverlay *reusableOverlay;

static FJOverlay *makeOverlayShell(void) {
    FJOverlay *p =
        [[FJOverlay alloc] initWithContentRect:NSMakeRect(0, 0, 1, 1)
                                     styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                       backing:NSBackingStoreBuffered
                                         defer:YES];
    p.releasedWhenClosed = NO;
    p.animationBehavior = NSWindowAnimationBehaviorNone;
    p.depthLimit = NSWindowDepthTwentyfourBitRGB;
    p.level = NSScreenSaverWindowLevel;
    p.acceptsMouseMovedEvents = YES;
    p.hidesOnDeactivate = NO;
    p.canHide = NO;
    p.hasShadow = NO;
    p.collectionBehavior =
        NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
    return p;
}

void fjWarmOverlay(void) {
    if (!reusableOverlay && !overlay)
        reusableOverlay = makeOverlayShell();
}

// Tiny 84x84 magnifier view (~28 KB) cropping directly from CGImageRef without
// decoding or copying the full-screen image on CPU. Non-flipped so CGContextDrawImage
// renders CGImageRef right-side-up natively.
@interface FJLensView : NSView
@property(nonatomic) CGImageRef cgImage;
@property NSPoint pointer;
@property CGFloat imgScale;
@end

@implementation FJLensView
- (void)setCgImage:(CGImageRef)img {
    if (_cgImage == img)
        return;
    if (_cgImage)
        CGImageRelease(_cgImage);
    _cgImage = img ? CGImageRetain(img) : NULL;
}
- (void)dealloc {
    if (_cgImage) {
        CGImageRelease(_cgImage);
        _cgImage = NULL;
    }
}
- (NSView *)hitTest:(NSPoint)point {
    return nil;
}
- (void)drawRect:(NSRect)dirty {
    CGContextRef ctx = NSGraphicsContext.currentContext.CGContext;
    CGRect b = self.bounds;
    CGContextSetRGBFillColor(ctx, 0.08, 0.08, 0.08, 1.0);
    CGContextFillRect(ctx, b);
    if (_cgImage) {
        CGFloat s = self.imgScale > 0 ? self.imgScale : 2.0;
        CGFloat imgW = (CGFloat)CGImageGetWidth(_cgImage);
        CGFloat imgH = (CGFloat)CGImageGetHeight(_cgImage);
        CGRect want = CGRectMake((self.pointer.x - 10.0) * s, (self.pointer.y - 10.0) * s, 20.0 * s, 20.0 * s);
        CGRect clip = CGRectIntersection(want, CGRectMake(0, 0, imgW, imgH));
        if (!CGRectIsEmpty(clip)) {
            CGImageRef sub = CGImageCreateWithImageInRect(_cgImage, clip);
            if (sub) {
                CGFloat dx = (clip.origin.x - want.origin.x) / want.size.width * b.size.width;
                CGFloat dw = clip.size.width / want.size.width * b.size.width;
                CGFloat dh = clip.size.height / want.size.height * b.size.height;
                CGFloat topOff = (clip.origin.y - want.origin.y) / want.size.height * b.size.height;
                CGFloat dy = b.size.height - topOff - dh;
                CGContextSetInterpolationQuality(ctx, kCGInterpolationNone);
                CGContextDrawImage(ctx, CGRectMake(dx, dy, dw, dh), sub);
                CGImageRelease(sub);
            }
        }
    }
    CGContextSetRGBFillColor(ctx, 0.15, 0.52, 1.0, 1.0);
    CGContextFillRect(ctx, CGRectMake(floor(b.size.width / 2.0), 0, 1, b.size.height));
    CGContextFillRect(ctx, CGRectMake(0, floor(b.size.height / 2.0), b.size.width, 1));
    CGContextSetRGBStrokeColor(ctx, 1.0, 1.0, 1.0, 1.0);
    CGContextSetLineWidth(ctx, 2.0);
    CGContextStrokeRect(ctx, CGRectInset(b, 1.0, 1.0));
}
@end

// Lazy annotation canvas: only allocated if the user selects an annotation tool
// or has marks, keeping initial screenshot reveal at zero full-screen CPU bitmap.
@interface FJMarksView : NSView
@property NSRect clipArea;
@end

@implementation FJMarksView
- (BOOL)isFlipped {
    return YES;
}
- (BOOL)isOpaque {
    return NO;
}
- (NSView *)hitTest:(NSPoint)point {
    return nil;
}
- (void)drawRect:(NSRect)dirty {
    if (NSIsEmptyRect(self.clipArea))
        return;
    [NSGraphicsContext saveGraphicsState];
    NSRectClip(self.clipArea);
    fjDraw(1);
    [NSGraphicsContext restoreGraphicsState];
}
@end

// Compact caption pill (~20 KB) for selection dimensions / shortcut hint.
@interface FJBadgeView : NSView
@property(strong) NSTextField *label;
@property(copy) NSString *text;
@end

@implementation FJBadgeView
- (instancetype)initWithFrame:(NSRect)frame {
    if ((self = [super initWithFrame:frame])) {
        self.wantsLayer = YES;
        self.layer.backgroundColor = [NSColor colorWithWhite:.08 alpha:.88].CGColor;
        self.layer.cornerRadius = 6;
        NSTextField *tf = [NSTextField labelWithString:@""];
        tf.font = [NSFont monospacedDigitSystemFontOfSize:12 weight:NSFontWeightMedium];
        tf.textColor = NSColor.whiteColor;
        tf.backgroundColor = NSColor.clearColor;
        tf.drawsBackground = NO;
        tf.bordered = NO;
        tf.editable = NO;
        tf.selectable = NO;
        self.label = tf;
        [self addSubview:tf];
    }
    return self;
}
- (BOOL)isFlipped {
    return YES;
}
- (NSView *)hitTest:(NSPoint)point {
    return nil;
}
- (CGFloat)updateText:(NSString *)caption {
    if (![self.text isEqualToString:caption]) {
        self.text = caption;
        self.label.stringValue = caption;
        [self.label sizeToFit];
        NSSize sz = self.label.frame.size;
        self.label.frame = NSMakeRect(9, round((24 - sz.height) / 2.0), sz.width, sz.height);
    }
    return ceil(self.label.frame.size.width) + 18;
}
@end

// FJCanvas intentionally does NOT implement drawRect: so AppKit allocates ZERO
// full-screen CPU backing bitmap for it. Dimming mask, border, and handles are
// pure GPU CAShapeLayers; badge/lens are tiny views; marks are allocated lazily.
@interface FJCanvas : NSView <NSTextFieldDelegate>
@property(nonatomic) CGImageRef cgImage;
@property(strong) NSImage *source;
@property(strong) CAShapeLayer *maskLayer;
@property(strong) CAShapeLayer *borderLayer;
@property(strong) CAShapeLayer *handlesLayer;
@property(strong) FJBadgeView *badge;
@property(strong) FJLensView *lens;
@property(strong) FJMarksView *marksView;
@property(strong) NSView *bar, *styles;
@property BOOL styleOpen;
@property(weak) NSButton *hovered;
@property(strong) NSTextField *input;
@property int mode;
@property CGFloat imgScale;
@property NSPoint pointer;
@property NSPoint anchor;
@property NSRect lastChromeRect;
@property BOOL lastChromeHover;
@end

@implementation FJCanvas
- (void)setCgImage:(CGImageRef)img {
    if (_cgImage == img)
        return;
    if (_cgImage)
        CGImageRelease(_cgImage);
    _cgImage = img ? CGImageRetain(img) : NULL;
}
- (void)dealloc {
    if (_cgImage) {
        CGImageRelease(_cgImage);
        _cgImage = NULL;
    }
}
- (BOOL)isFlipped {
    return YES;
}
- (BOOL)isOpaque {
    return NO;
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
- (void)setupChrome {
    self.maskLayer = [CAShapeLayer layer];
    self.maskLayer.frame = self.bounds;
    self.maskLayer.fillRule = kCAFillRuleEvenOdd;
    self.maskLayer.fillColor = [NSColor colorWithWhite:0 alpha:.46].CGColor;
    [self.layer addSublayer:self.maskLayer];

    self.borderLayer = [CAShapeLayer layer];
    self.borderLayer.frame = self.bounds;
    self.borderLayer.fillColor = NULL;
    self.borderLayer.strokeColor = NSColor.systemBlueColor.CGColor;
    self.borderLayer.lineWidth = 1.5;
    [self.layer addSublayer:self.borderLayer];

    self.handlesLayer = [CAShapeLayer layer];
    self.handlesLayer.frame = self.bounds;
    self.handlesLayer.fillColor = NSColor.whiteColor.CGColor;
    self.handlesLayer.strokeColor = NSColor.systemBlueColor.CGColor;
    self.handlesLayer.lineWidth = 1.0;
    [self.layer addSublayer:self.handlesLayer];

    self.badge = [[FJBadgeView alloc] initWithFrame:NSMakeRect(0, 0, 120, 24)];
    [self addSubview:self.badge];

    self.lens = [[FJLensView alloc] initWithFrame:NSMakeRect(0, 0, 84, 84)];
    self.lens.cgImage = self.cgImage;
    self.lens.imgScale = self.imgScale;
    [self addSubview:self.lens];
}
- (void)ensureMarksView {
    if (self.marksView)
        return;
    FJMarksView *mv = [[FJMarksView alloc] initWithFrame:self.bounds];
    mv.wantsLayer = YES;
    mv.layer.opaque = NO;
    mv.layer.backgroundColor = NSColor.clearColor.CGColor;
    mv.layer.contentsFormat = kCAContentsFormatRGBA8Uint;
    self.marksView = mv;
    [self addSubview:mv positioned:NSWindowBelow relativeTo:self.badge];
}
- (void)ensureBars {
    if (self.bar)
        return;
    self.bar = fjBar(self, self.mode);
    self.styles = fjStyles(self);
    [self addSubview:self.styles];
    [self addSubview:self.bar];
    FJState state = fjState();
    fjPosition(self.bar, state);
    fjLayoutStyles(self.styles, self.bar, state, self.styleOpen && state.tool != 8);
}
- (void)syncChromeWithState:(FJState)state {
    NSRect bounds = self.bounds;
    NSRect r = fjRect(state.area);
    BOOL hover = NSIsEmptyRect(r);
    if (hover)
        r = fjRect(fjHover(self.pointer.x, self.pointer.y));

    [CATransaction begin];
    [CATransaction setDisableActions:YES];

    if (!NSEqualRects(r, self.lastChromeRect) || hover != self.lastChromeHover) {
        self.lastChromeRect = r;
        self.lastChromeHover = hover;

        CGMutablePathRef maskPath = CGPathCreateMutable();
        CGPathAddRect(maskPath, NULL, bounds);
        if (!NSIsEmptyRect(r))
            CGPathAddRect(maskPath, NULL, r);
        self.maskLayer.path = maskPath;
        CGPathRelease(maskPath);

        if (!NSIsEmptyRect(r)) {
            CGPathRef borderPath = CGPathCreateWithRect(r, NULL);
            self.borderLayer.path = borderPath;
            CGPathRelease(borderPath);
        } else {
            self.borderLayer.path = NULL;
        }

        if (!hover && !NSIsEmptyRect(r)) {
            CGMutablePathRef hPath = CGPathCreateMutable();
            for (int x = 0; x < 3; x++)
                for (int y = 0; y < 3; y++) {
                    if (x == 1 && y == 1)
                        continue;
                    CGRect hr = CGRectMake(NSMinX(r) + x * r.size.width / 2.0 - 3.0,
                                           NSMinY(r) + y * r.size.height / 2.0 - 3.0, 6.0, 6.0);
                    CGPathAddRect(hPath, NULL, hr);
                }
            self.handlesLayer.path = hPath;
            CGPathRelease(hPath);
            self.handlesLayer.hidden = NO;
        } else {
            self.handlesLayer.hidden = YES;
        }
    }

    NSString *caption =
        hover ? (self.mode == 2 ? @"框选后提取并复制文字 · Esc 取消" : @"拖动选区 · 单击选窗口 · Esc 取消")
              : [NSString stringWithFormat:@"%.0f × %.0f", r.size.width * self.imgScale,
                                           r.size.height * self.imgScale];
    NSString *hint = self.hovered.toolTip;
    if (hint && !hover)
        caption = [caption stringByAppendingFormat:@"   ·   %@", hint];
    CGFloat bw = [self.badge updateText:caption];
    self.badge.frame =
        NSMakeRect(MAX(6, MIN(NSMinX(r), bounds.size.width - bw - 5)), MAX(6, NSMinY(r) - 30), bw, 24);

    BOOL showLens = hover || (state.dragging && !state.tool);
    self.lens.hidden = !showLens;
    if (showLens) {
        NSPoint p = self.pointer;
        NSRect lf = NSMakeRect(p.x + (p.x + 110 > bounds.size.width ? -105 : 18),
                               p.y + (p.y + 110 > bounds.size.height ? -105 : 18), 84, 84);
        self.lens.frame = lf;
        self.lens.pointer = p;
        self.lens.needsDisplay = YES;
    }

    if (!hover && (state.tool != 0 || fjMarkCount() > 0)) {
        [self ensureMarksView];
        self.marksView.clipArea = r;
        self.marksView.hidden = NO;
        self.marksView.needsDisplay = YES;
    } else if (self.marksView) {
        self.marksView.hidden = YES;
    }

    [CATransaction commit];
}
- (void)refresh {
    FJState state = fjState();
    if (!NSIsEmptyRect(fjRect(state.area)))
        [self ensureBars];
    if (self.bar) {
        fjPosition(self.bar, state);
        fjLayoutStyles(self.styles, self.bar, state, self.styleOpen && state.tool != 8);
    }
    [self updatePointer:self.pointer];
    [self syncChromeWithState:state];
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
    FJState state = fjState();
    if (!state.area.w)
        [self syncChromeWithState:state];
}
- (void)updatePointer:(NSPoint)p {
    NSButton *hover = nil;
    BOOL controls = NO;
    NSArray *bars = self.bar && self.styles ? @[ self.bar, self.styles ] : @[];
    for (NSView *bar in bars) {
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
        FJState state = fjState();
        if (self.styles && self.bar)
            fjLayoutStyles(self.styles, self.bar, state, !self.styles.hidden);
        [self syncChromeWithState:state];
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
    self.cgImage = NULL;
    self.lens.cgImage = NULL;
    self.source = nil;
    self.hovered = nil;
    self.bar = nil;
    self.styles = nil;
    self.marksView = nil;
    self.layer.contents = nil;
    win.contentView.layer.contents = nil;
    // Shrink and flush the backing store before hiding so QuartzCore releases
    // the full-screen IOSurface immediately, while keeping the empty 1x1 shell
    // warm for the next capture.
    [win orderOut:nil];
    win.contentView = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 1, 1)];
    [win setFrame:NSMakeRect(0, 0, 1, 1) display:YES];
    [CATransaction flush];
    reusableOverlay = win;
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
@end

void fjShow(CGImageRef cgImage, NSImage *image, NSScreen *screen, int mode) {
    fjLoadStyle();
    fjPaint(image);
    overlay = reusableOverlay ?: makeOverlayShell();
    reusableOverlay = nil;
    overlay.colorSpace = screen.colorSpace ?: NSColorSpace.sRGBColorSpace;
    [overlay setFrame:screen.frame display:NO];
    // Bind the captured CGImage directly to a static GPU-backed root layer.
    // FJCanvas sits above it with ZERO full-screen CPU backing bitmap: dim mask,
    // border, and handles are pure GPU CAShapeLayers.
    NSRect bounds = NSMakeRect(0, 0, image.size.width, image.size.height);
    NSView *root = [[NSView alloc] initWithFrame:bounds];
    root.wantsLayer = YES;
    root.layer.opaque = YES;
    root.layer.contentsScale = screen.backingScaleFactor;
    root.layer.contentsGravity = kCAGravityResize;
    root.layer.contents = (__bridge id)cgImage;
    FJCanvas *v = [[FJCanvas alloc] initWithFrame:bounds];
    v.wantsLayer = YES;
    v.layer.opaque = NO;
    v.layer.backgroundColor = NSColor.clearColor.CGColor;
    v.cgImage = cgImage;
    v.source = image;
    v.mode = mode;
    v.imgScale = screen.backingScaleFactor;
    [root addSubview:v];
    overlay.contentView = root;
    [v setupChrome];
    v.pointer = [v convertPoint:overlay.mouseLocationOutsideOfEventStream fromView:nil];
    [v updatePointer:v.pointer];
    [v syncChromeWithState:fjState()];
    [overlay makeKeyAndOrderFront:nil];
    [overlay makeFirstResponder:v];
    // Commit the first frame immediately so show_ms measures true end-to-end
    // paint + GPU transaction submission with zero reveal animation delay.
    [overlay displayIfNeeded];
    [CATransaction flush];
    // Build the 31 hidden toolbar/style buttons right after the overlay is
    // already on screen so first-frame presentation stays instant.
    __weak FJCanvas *weakCanvas = v;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(80 * NSEC_PER_MSEC)),
                   dispatch_get_main_queue(), ^{
                       FJCanvas *canvas = weakCanvas;
                       if (canvas && overlay && canvas.window == overlay)
                           [canvas ensureBars];
                   });
}
