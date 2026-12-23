#pragma once
#include <stdint.h>
typedef struct {
    int x, y, w, h;
} FJBox;
typedef struct {
    int tool, color, width, fill, selected, dragging, canUndo, canRedo;
    FJBox area;
} FJState;
int fjPinCount(void);
int fjAllowed(void);
void fjStart(uintptr_t window, int hide, int mode);
void fjRecognizeData(const void *bytes, int len);
void fjPinData(const void *bytes, int len);
void fjMark(int tool, int color, int width, int fill, int *points, int count, char *text);
#ifdef __OBJC__
#import <Cocoa/Cocoa.h>
#import "_cgo_export.h"
void fjPin(NSImage *image, NSRect frame);
void fjCopy(NSImage *image);
void fjSave(NSImage *image);
void fjRecognize(NSImage *image, BOOL copy);
void fjAlert(NSString *s);
void fjShow(NSImage *image, NSScreen *screen, int mode);
NSColor *fjColor(int n);
NSImage *fjFlatten(NSRect area, CGFloat scale);
void fjLoadStyle(void);
NSView *fjStrip(void);
NSView *fjStyles(NSView *owner);
void fjLayoutStyles(NSView *strip, NSView *bar, FJState s, BOOL show);
NSCursor *fjCursor(int zone);
void fjChoose(int);
NSView *fjBar(NSView *, int);
void fjButtonHover(NSButton *, BOOL);
void fjPosition(NSView *, FJState);
void fjPaint(NSImage *source);
static inline NSRect fjRect(FJBox b) { return NSMakeRect(b.x, b.y, b.w, b.h); }
void fjPreview(NSImage *source, NSRect bounds, int mode, NSPoint pointer, NSString *hint, CGFloat scale);
#endif
