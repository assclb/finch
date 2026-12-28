#import "bridge.h"

static NSString *const prefs = @"FeijianScreenshotStyle";
static void setStyle(int color, int width, int fill) {
    fjEvent(8, color, width + 100 * fill, NULL);
    [NSUserDefaults.standardUserDefaults setObject:@[ @(color), @(width), @(fill) ] forKey:prefs];
}
void fjLoadStyle(void) {
    NSArray *style = [NSUserDefaults.standardUserDefaults arrayForKey:prefs];
    if (style.count == 3)
        setStyle([style[0] intValue], [style[1] intValue], [style[2] boolValue]);
}
void fjChoose(int tag) {
    FJState s = fjState();
    if (tag < 7)
        s.color = tag;
    else if (tag == 20)
        s.fill = !s.fill;
    else
        s.width = tag - 10;
    setStyle(s.color, s.width, s.fill);
}
// Keep the symbol and title together. AppKit's borderless image-left cell
// otherwise puts all the spare width between them, right up to the edges.
@interface FJActionButton : NSButton
@property BOOL hovered;
@end

@implementation FJActionButton
- (NSSize)intrinsicContentSize {
    return NSMakeSize(2 * 12 + 14 + 6 + ceil(self.attributedTitle.size.width), 32);
}
- (void)drawRect:(NSRect)dirty {
    BOOL primary = self.tag == 19;
    NSColor *fill = primary ? NSColor.systemBlueColor : [NSColor.systemTealColor colorWithAlphaComponent:.14];
    [fill setFill];
    NSBezierPath *shape = [NSBezierPath bezierPathWithRoundedRect:self.bounds xRadius:7 yRadius:7];
    [shape fill];
    if (self.highlighted || self.hovered) {
        [(self.highlighted ? [NSColor colorWithWhite:0 alpha:.16] : [NSColor colorWithWhite:1 alpha:.1]) setFill];
        [shape fill];
    }
    NSAttributedString *title = self.attributedTitle;
    CGFloat x = round((NSWidth(self.bounds) - ceil(title.size.width) - 20) / 2);
    CGFloat mid = NSMidY(self.bounds);
    NSSize size = self.image.size;
    NSRect icon = NSMakeRect(round(x + (14 - size.width) / 2), round(mid - size.height / 2),
                             size.width, size.height);
    [self.image drawInRect:icon fromRect:NSZeroRect operation:NSCompositingOperationSourceOver
                  fraction:1 respectFlipped:YES hints:nil];
    [title drawAtPoint:NSMakePoint(x + 20, round(mid - title.size.height / 2))];
}
@end

void fjButtonHover(NSButton *button, BOOL hovered) {
    if ([button isKindOfClass:FJActionButton.class]) {
        ((FJActionButton *)button).hovered = hovered;
        button.needsDisplay = YES;
    } else {
        button.layer.borderColor = [NSColor colorWithWhite:1 alpha:.8].CGColor;
        button.layer.borderWidth = hovered ? 1 : 0;
    }
}

static NSArray<NSString *> *fjToolbarIconNames(void) {
    return @[
        @"cursorarrow",
        @"rectangle",
        @"oval",
        @"arrow.up.right",
        @"line.diagonal",
        @"pencil",
        @"textformat",
        @"checkerboard.rectangle",
        @"square.grid.3x3.fill",
        @"1.circle",
        @"circle.fill",
        @"arrow.uturn.backward",
        @"arrow.uturn.forward",
        @"trash",
        @"text.viewfinder",
        @"pin.fill",
        @"square.and.arrow.down",
        @"doc.on.doc",
        @"xmark",
        @"checkmark"
    ];
}

// Touch SF Symbols once on a background queue after startup so CoreGlyphs
// catalog loading never stalls the first screenshot overlay presentation.
void fjWarmToolbarIcons(void) {
    for (NSString *name in fjToolbarIconNames())
        (void)[NSImage imageWithSystemSymbolName:name accessibilityDescription:nil];
}

NSView *fjBar(NSView *owner, int mode) {
    NSView *bar = fjStrip();
    NSArray *icons = fjToolbarIconNames();
    NSArray *names = @[
        @"移动标注或选区",
        @"矩形",
        @"椭圆",
        @"箭头",
        @"直线",
        @"画笔",
        @"文字",
        @"马赛克画笔",
        @"矩形马赛克",
        @"序号",
        @"颜色、粗细、字号与填充",
        @"撤销 ⌘Z",
        @"重做 ⇧⌘Z",
        @"删除所选标注",
        @"提取文字",
        @"固定到屏幕",
        @"另存为 PNG",
        @"复制图片 ⌘C",
        @"取消 Esc",
        mode == 1 ? @"插入草稿" : @"完成"
    ];
    CGFloat x = 6, y = 6, maxX = 0;
    for (int i = 0; i < names.count; i++) {
        if (i == 17 && mode == 0)
            continue;
        if (i == 10 || i == 11 || i == 14 || i == 18)
            x += 5;
        if (i == 11 && owner.bounds.size.width < 866) {
            maxX = x;
            y = 41;
            x = 6;
        }
        NSImage *icon = [NSImage imageWithSystemSymbolName:icons[i] accessibilityDescription:names[i]];
        if (!icon)
            icon = [NSImage imageWithSystemSymbolName:@"scribble" accessibilityDescription:names[i]];
        NSButton *b;
        CGFloat width = 32;
        if (i == 15 || i == 19) {
            b = [[FJActionButton alloc] initWithFrame:NSZeroRect];
            b.target = owner;
            b.action = @selector(action:);
            NSString *title = i == 19 && mode == 0 ? @"复制" : names[i];
            NSColor *ink = i == 19 ? NSColor.whiteColor : NSColor.systemTealColor;
            NSImageSymbolConfiguration *config =
                [NSImageSymbolConfiguration configurationWithPointSize:12 weight:NSFontWeightSemibold];
            b.image = [icon imageWithSymbolConfiguration:[config configurationByApplyingConfiguration:
                [NSImageSymbolConfiguration configurationWithPaletteColors:@[ ink ]]]];
            b.attributedTitle = [[NSAttributedString alloc] initWithString:title attributes:@{
                NSFontAttributeName : [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold],
                NSForegroundColorAttributeName : ink
            }];
            width = b.intrinsicContentSize.width;
            x += 4;
        } else {
            b = [NSButton buttonWithImage:icon target:owner action:@selector(action:)];
        }
        b.bordered = NO;
        [b setAccessibilityLabel:names[i]];
        b.tag = i;
        b.toolTip = i == 15 ? @"固定到屏幕 ⌘P" : names[i];
        b.wantsLayer = YES;
        b.layer.cornerRadius = 7;
        b.frame = NSMakeRect(x, y, width, 32);
        [bar addSubview:b];
        x += width + (i == 15 ? 5 : 1);
    }
    bar.frame = NSMakeRect(0, 0, MAX(x, maxX) + 5, y + 38);
    return bar;
}
void fjPosition(NSView *bar, FJState s) {
    NSRect area = fjRect(s.area);
    bar.hidden = s.dragging || NSIsEmptyRect(area);
    if (bar.hidden)
        return;
    NSSize bounds = bar.superview.bounds.size, size = bar.frame.size;
    CGFloat y = NSMaxY(area) + 10;
    if (y + size.height + 6 > bounds.height) {
        y = NSMinY(area) - size.height - 10;
        if (y < 6)
            y = bounds.height - size.height - 10;
    }
    [bar setFrameOrigin:NSMakePoint(MAX(6, MIN(bounds.width - 6, NSMaxX(area)) - size.width), y)];
    for (NSButton *b in bar.subviews) {
        int tag = (int)b.tag;
        if ([b isKindOfClass:FJActionButton.class])
            continue;
        NSColor *bg = tag == s.tool ? [NSColor colorWithSRGBRed:.19 green:.41 blue:.92 alpha:.9]
                                    : NSColor.clearColor;
        b.layer.backgroundColor = bg.CGColor;
        b.contentTintColor = tag == 10 ? fjColor(s.color) : NSColor.whiteColor;
        if (tag == 13)
            b.enabled = s.selected;
        if (tag == 11)
            b.enabled = s.canUndo;
        if (tag == 12)
            b.enabled = s.canRedo;
        if (tag == 10)
            b.enabled = s.tool != 8;
        b.alphaValue = b.enabled ? 1 : .38;
    }
}
