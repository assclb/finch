#import "bridge.h"

// Keep the style controls inside the overlay, including in full-screen Spaces.
@interface FJStrip : NSView
@end
@implementation FJStrip
- (void)mouseDown:(NSEvent *)event {
}
- (void)mouseDragged:(NSEvent *)event {
}
- (void)mouseUp:(NSEvent *)event {
}
@end

NSView *fjStrip(void) {
    NSView *bar = [[FJStrip alloc] initWithFrame:NSMakeRect(0, 0, 1, 44)];
    bar.wantsLayer = YES;
    bar.layer.backgroundColor = [NSColor colorWithWhite:.12 alpha:.98].CGColor;
    bar.layer.cornerRadius = 10;
    bar.layer.borderColor = [NSColor colorWithWhite:1 alpha:.18].CGColor;
    bar.layer.borderWidth = 1;
    bar.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    return bar;
}

NSView *fjStyles(NSView *owner) {
    NSView *strip = fjStrip();
    NSArray *names = @[
        @"红色", @"橙色", @"绿色", @"蓝色", @"紫色", @"白色", @"黑色", @"细线 / 小字", @"中线 / 中字",
        @"粗线 / 大字", @"填充"
    ];
    for (int i = 0; i < names.count; i++) {
        NSButton *b = [NSButton buttonWithTitle:@"" target:owner action:@selector(choose:)];
        b.tag = i < 7 ? i : i == 10 ? 20 : i == 7 ? 11 : i == 8 ? 13 : 16;
        b.bordered = NO;
        b.toolTip = names[i];
        [b setAccessibilityLabel:names[i]];
        b.wantsLayer = YES;
        b.layer.cornerRadius = 6;
        if (i == 10) {
            b.title = @"填充";
            b.font = [NSFont systemFontOfSize:12];
        } else {
            CGFloat d = i < 7 ? 16 : i == 7 ? 5 : i == 8 ? 9 : 14;
            b.image = [NSImage imageWithSize:NSMakeSize(20, 20)
                                     flipped:NO
                              drawingHandler:^BOOL(NSRect r) {
                                  [i < 7 ? fjColor(i) : NSColor.whiteColor setFill];
                                  NSBezierPath *circle = [NSBezierPath
                                      bezierPathWithOvalInRect:NSInsetRect(r, (20 - d) / 2, (20 - d) / 2)];
                                  [circle fill];
                                  if (i == 6) {
                                      [NSColor.grayColor set];
                                      [circle stroke];
                                  }
                                  return YES;
                              }];
            b.imagePosition = NSImageOnly;
        }
        [strip addSubview:b];
    }
    return strip;
}
void fjLayoutStyles(NSView *strip, NSView *bar, FJState s, BOOL show) {
    strip.hidden = !show || bar.hidden;
    if (strip.hidden)
        return;
    CGFloat x = 6;
    for (NSButton *b in strip.subviews) {
        NSInteger k = b.tag;
        b.hidden = (k == 20 && s.tool != 1 && s.tool != 2) || (k < 7 && s.tool == 7);
        if (b.hidden)
            continue;
        BOOL on = k < 7 ? k == s.color : k == 20 ? s.fill : k == 10 + s.width;
        b.layer.backgroundColor = (on ? [NSColor colorWithWhite:1 alpha:.22] : NSColor.clearColor).CGColor;
        b.layer.borderColor = [NSColor colorWithWhite:1 alpha:.66].CGColor;
        b.layer.borderWidth = on ? 1 : 0;
        CGFloat w = k == 20 ? 44 : 28;
        if (k == 11 && x > 6)
            x += 7;
        b.frame = NSMakeRect(x, 5, w, 28);
        x += w + 2;
    }
    CGFloat w = x + 4;
    NSSize bounds = bar.superview.bounds.size;
    CGFloat y = NSMaxY(bar.frame) + 4;
    if (y + 42 > bounds.height || NSMaxY(bar.frame) < s.area.y)
        y = NSMinY(bar.frame) - 42;
    if (y < 4)
        y = NSMaxY(bar.frame) + 4;
    CGFloat center = NSMinX(bar.frame) + NSMidX([bar.subviews objectAtIndex:s.tool ?: 10].frame);
    strip.frame = NSMakeRect(MAX(6, MIN(bounds.width - w - 6, center - w / 2)), y, w, 38);
}

NSCursor *fjCursor(int zone) {
    switch (zone) {
    case 1:
        return NSCursor.IBeamCursor;
    case 2:
        return NSCursor.openHandCursor;
    case 8:
    case 16:
        return NSCursor.resizeLeftRightCursor;
    case 32:
    case 64:
        return NSCursor.resizeUpDownCursor;
    case 40:
    case 80:
    case 48:
    case 72: {
        static NSCursor *diagonal[2];
        int n = zone == 40 || zone == 80;
        if (!diagonal[n]) {
            NSImage *icon = [NSImage imageWithSystemSymbolName:n ? @"arrow.up.left.and.arrow.down.right"
                                                                 : @"arrow.up.right.and.arrow.down.left"
                                      accessibilityDescription:nil];
            if (!icon)
                return NSCursor.crosshairCursor;
            diagonal[n] =
                [[NSCursor alloc] initWithImage:icon
                                        hotSpot:NSMakePoint(icon.size.width / 2, icon.size.height / 2)];
        }
        return diagonal[n];
    }
    }
    return NSCursor.crosshairCursor;
}
