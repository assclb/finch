#import "bridge.h"

NSColor *fjColor(int n) {
    static const int palette[] = {0xff4949, 0xffb31c, 0x23c67d, 0x2784ff, 0xa965ff, 0xffffff, 0x141518};
    int rgb = palette[n >= 0 && n < 7 ? n : 0];
    return [NSColor colorWithSRGBRed:(rgb >> 16) / 255.
                               green:((rgb >> 8) & 255) / 255.
                                blue:(rgb & 255) / 255.
                               alpha:1];
}

// The preview and the flattened PNG share the same drawing code.
static NSImage *base;
static NSImage *pixels;
void fjPaint(NSImage *source) {
    if (source != base) {
        base = source;
        pixels = nil;
    }
}
static void obscured(NSBezierPath *shape) {
    if (!pixels) {
        NSSize s = base.size;
        NSInteger w = MAX(1, ceil(s.width / 10)), h = MAX(1, ceil(s.height / 10));
        NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                                                                        pixelsWide:w
                                                                        pixelsHigh:h
                                                                     bitsPerSample:8
                                                                   samplesPerPixel:4
                                                                          hasAlpha:YES
                                                                          isPlanar:NO
                                                                    colorSpaceName:NSDeviceRGBColorSpace
                                                                       bytesPerRow:0
                                                                      bitsPerPixel:0];
        [NSGraphicsContext saveGraphicsState];
        NSGraphicsContext.currentContext = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
        [base drawInRect:NSMakeRect(0, 0, w, h)];
        [NSGraphicsContext restoreGraphicsState];
        pixels = [[NSImage alloc] initWithSize:s];
        rep.size = s;
        [pixels addRepresentation:rep];
    }
    [shape addClip];
    NSGraphicsContext.currentContext.imageInterpolation = NSImageInterpolationNone;
    [pixels drawInRect:NSMakeRect(0, 0, base.size.width, base.size.height)
              fromRect:NSZeroRect
             operation:NSCompositingOperationCopy
              fraction:1
        respectFlipped:YES
                 hints:nil];
}
void fjMark(int tool, int color, int width, int fill, int *points, int count, char *text) {
    [NSGraphicsContext saveGraphicsState];
    NSPoint a = NSMakePoint(points[0], points[1]),
            b = NSMakePoint(points[2 * count - 2], points[2 * count - 1]);
    NSRect r = NSMakeRect(MIN(a.x, b.x), MIN(a.y, b.y), fabs(b.x - a.x), fabs(b.y - a.y));
    NSColor *ink = fjColor(color);
    [ink set];
    if (tool == 6 || tool == 9) {
        BOOL badge = tool == 9;
        CGFloat size = 12 + 4 * width;
        NSString *s = [NSString stringWithUTF8String:text];
        NSDictionary *attrs = @{
            NSFontAttributeName : [NSFont systemFontOfSize:badge ? size * .7 : size
                                                    weight:NSFontWeightSemibold],
            NSForegroundColorAttributeName : badge ? (color == 5 ? NSColor.blackColor : NSColor.whiteColor)
                                                   : ink
        };
        if (badge) {
            NSSize dim = [s sizeWithAttributes:attrs];
            CGFloat rad = MAX(size * .58, dim.width * .5 + 4);
            [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(a.x - rad, a.y - rad, 2 * rad, 2 * rad)] fill];
            a.x -= dim.width / 2;
            a.y -= dim.height / 2;
        }
        [s drawAtPoint:a withAttributes:attrs];
    } else if (tool == 7) {
        CGMutablePathRef path = CGPathCreateMutable();
        CGPathMoveToPoint(path, NULL, a.x, a.y);
        for (int i = 1; i < count; i++)
            CGPathAddLineToPoint(path, NULL, points[i * 2], points[i * 2 + 1]);
        CGPathRef region =
            CGPathCreateCopyByStrokingPath(path, NULL, width * 8 + 8, kCGLineCapRound, kCGLineJoinRound, 0);
        CGContextRef c = NSGraphicsContext.currentContext.CGContext;
        CGContextAddPath(c, region);
        CGContextClip(c);
        CGPathRelease(path);
        CGPathRelease(region);
        obscured([NSBezierPath bezierPathWithRect:NSMakeRect(0, 0, base.size.width, base.size.height)]);
    } else if (tool == 8) {
        obscured([NSBezierPath bezierPathWithRect:r]);
    } else {
        NSBezierPath *p;
        if (tool <= 2) {
            p = tool == 2 ? [NSBezierPath bezierPathWithOvalInRect:r] : [NSBezierPath bezierPathWithRect:r];
            if (tool == 0) {
                [NSColor.systemBlueColor set];
                CGFloat dash[] = {4, 3};
                [p setLineDash:dash count:2 phase:0];
                width = 1;
            }
        } else {
            p = [NSBezierPath bezierPath];
            [p moveToPoint:a];
            for (int i = 1; i < count; i++)
                [p lineToPoint:NSMakePoint(points[i * 2], points[i * 2 + 1])];
        }
        p.lineWidth = width;
        p.lineCapStyle = NSLineCapStyleRound;
        p.lineJoinStyle = NSLineJoinStyleRound;
        if (fill && (tool == 1 || tool == 2))
            [p fill];
        else
            [p stroke];
    }
    [NSGraphicsContext restoreGraphicsState];
}

NSImage *fjFlatten(NSRect area, CGFloat scale) {
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                                                                    pixelsWide:round(area.size.width * scale)
                                                                    pixelsHigh:round(area.size.height * scale)
                                                                 bitsPerSample:8
                                                               samplesPerPixel:4
                                                                      hasAlpha:YES
                                                                      isPlanar:NO
                                                                colorSpaceName:NSDeviceRGBColorSpace
                                                                   bytesPerRow:0
                                                                  bitsPerPixel:0];
    rep.size = area.size;
    [NSGraphicsContext saveGraphicsState];
    NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
    CGContextTranslateCTM(ctx.CGContext, -area.origin.x, NSMaxY(area));
    CGContextScaleCTM(ctx.CGContext, 1, -1);
    NSGraphicsContext.currentContext = [NSGraphicsContext graphicsContextWithCGContext:ctx.CGContext
                                                                               flipped:YES];
    [base drawInRect:NSMakeRect(0, 0, base.size.width, base.size.height)
              fromRect:NSZeroRect
             operation:NSCompositingOperationCopy
              fraction:1
        respectFlipped:YES
                 hints:nil];
    fjDraw(0);
    [NSGraphicsContext restoreGraphicsState];
    NSImage *result = [[NSImage alloc] initWithSize:area.size];
    [result addRepresentation:rep];
    return result;
}
