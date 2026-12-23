//go:build darwin

package attachment

/*
#cgo LDFLAGS: -framework ImageIO -framework CoreGraphics -framework CoreFoundation
#include <ImageIO/ImageIO.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>

static CGImageSourceRef createImgSource(const void *bytes, size_t length) {
	CFDataRef data = CFDataCreate(kCFAllocatorDefault, (const UInt8 *)bytes, (CFIndex)length);
	if (!data) return NULL;
	CGImageSourceRef src = CGImageSourceCreateWithData(data, NULL);
	CFRelease(data);
	return src;
}

static size_t imgSourceCount(CGImageSourceRef src) {
	return CGImageSourceGetCount(src);
}

static double imgFrameDelaySeconds(CGImageSourceRef src, size_t idx) {
	double delay = 0.1;
	CFDictionaryRef props = CGImageSourceCopyPropertiesAtIndex(src, idx, NULL);
	if (!props) return delay;

	CFDictionaryRef sub = (CFDictionaryRef)CFDictionaryGetValue(props, kCGImagePropertyWebPDictionary);
	CFStringRef unclampedKey = kCGImagePropertyWebPUnclampedDelayTime;
	CFStringRef clampedKey = kCGImagePropertyWebPDelayTime;
	if (!sub) {
		sub = (CFDictionaryRef)CFDictionaryGetValue(props, kCGImagePropertyGIFDictionary);
		unclampedKey = kCGImagePropertyGIFUnclampedDelayTime;
		clampedKey = kCGImagePropertyGIFDelayTime;
	}
	if (!sub) {
		sub = (CFDictionaryRef)CFDictionaryGetValue(props, kCGImagePropertyPNGDictionary);
		unclampedKey = kCGImagePropertyAPNGUnclampedDelayTime;
		clampedKey = kCGImagePropertyAPNGDelayTime;
	}
	if (sub) {
		CFNumberRef num = (CFNumberRef)CFDictionaryGetValue(sub, unclampedKey);
		if (!num) num = (CFNumberRef)CFDictionaryGetValue(sub, clampedKey);
		double val = 0;
		if (num && CFNumberGetValue(num, kCFNumberDoubleType, &val) && val > 0) {
			delay = val;
		}
	}
	CFRelease(props);
	if (delay <= 0.011) {
		delay = 0.1;
	}
	return delay;
}

static int imgFrameSize(CGImageSourceRef src, size_t idx, int *outW, int *outH) {
	CGImageRef img = CGImageSourceCreateImageAtIndex(src, idx, NULL);
	if (!img) return 0;
	*outW = (int)CGImageGetWidth(img);
	*outH = (int)CGImageGetHeight(img);
	CGImageRelease(img);
	return (*outW > 0 && *outH > 0) ? 1 : 0;
}

static int imgDecodeFrameRGBA(CGImageSourceRef src, size_t idx, void *dst, int dstW, int dstH) {
	CGImageRef img = CGImageSourceCreateImageAtIndex(src, idx, NULL);
	if (!img) return 0;
	CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
	if (!cs) {
		CGImageRelease(img);
		return 0;
	}
	CGContextRef ctx = CGBitmapContextCreate(
		dst,
		(size_t)dstW,
		(size_t)dstH,
		8,
		(size_t)dstW * 4,
		cs,
		kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big
	);
	CGColorSpaceRelease(cs);
	if (!ctx) {
		CGImageRelease(img);
		return 0;
	}
	CGContextClearRect(ctx, CGRectMake(0, 0, dstW, dstH));
	CGContextSetInterpolationQuality(ctx, kCGInterpolationMedium);
	CGContextDrawImage(ctx, CGRectMake(0, 0, dstW, dstH), img);
	CGContextRelease(ctx);
	CGImageRelease(img);
	return 1;
}

static void releaseImgSource(CGImageSourceRef src) {
	if (src) CFRelease(src);
}
*/
import "C"

import (
	"errors"
	"image"
	"io"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

// Frame is a single decoded RGBA animation frame and its display duration.
type Frame struct {
	Image    *image.RGBA
	Duration time.Duration
}

// WebPAnimation decodes animated WebP (or any ImageIO multi-frame image) on demand,
// keeping only one reusable RGBA frame buffer in RAM.
type WebPAnimation struct {
	mu      sync.Mutex
	src     C.CGImageSourceRef
	cleanup runtime.Cleanup
	count   int
	index   int
	width   int
	height  int
	buf     *image.RGBA
}

// OpenAnimatedWebP opens an animated WebP byte slice using macOS ImageIO.
// maxEdge caps the decoded frame dimension (e.g. 240 for timeline stickers, 1024 for viewer).
func OpenAnimatedWebP(data []byte, maxEdge int) (*WebPAnimation, error) {
	if len(data) == 0 || !AnimatedWebP(data) {
		return nil, errors.New("not an animated webp")
	}
	src := C.createImgSource(unsafe.Pointer(&data[0]), C.size_t(len(data)))
	if src == 0 {
		return nil, errors.New("unable to open image source")
	}
	count := int(C.imgSourceCount(src))
	if count <= 1 || count > 300 {
		C.releaseImgSource(src)
		return nil, errors.New("invalid animated frame count")
	}
	var cw, ch C.int
	if C.imgFrameSize(src, 0, &cw, &ch) == 0 {
		C.releaseImgSource(src)
		return nil, errors.New("unable to inspect frame size")
	}
	w, h := int(cw), int(ch)
	if w <= 0 || h <= 0 || int64(w)*int64(h) > 4_000_000 {
		C.releaseImgSource(src)
		return nil, errors.New("frame dimensions out of bounds")
	}
	if maxEdge > 0 && (w > maxEdge || h > maxEdge) {
		scale := min(float64(maxEdge)/float64(w), float64(maxEdge)/float64(h))
		w = max(1, int(float64(w)*scale))
		h = max(1, int(float64(h)*scale))
	}
	anim := &WebPAnimation{
		src:    src,
		count:  count,
		width:  w,
		height: h,
		buf:    image.NewRGBA(image.Rect(0, 0, w, h)),
	}
	anim.cleanup = runtime.AddCleanup(anim, func(s C.CGImageSourceRef) {
		C.releaseImgSource(s)
	}, src)
	return anim, nil
}

// Close releases the underlying ImageIO CGImageSource immediately and
// idempotently so scrolling animated WebPs off-screen frees C heap promptly.
func (w *WebPAnimation) Close() error {
	w.mu.Lock()
	src := w.src
	if src == 0 {
		w.mu.Unlock()
		return nil
	}
	w.src = 0
	w.cleanup.Stop()
	w.buf = nil
	w.mu.Unlock()
	C.releaseImgSource(src)
	return nil
}

func (w *WebPAnimation) Next() (Frame, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.src == 0 || w.buf == nil {
		return Frame{}, io.EOF
	}
	if w.index >= w.count {
		return Frame{}, io.EOF
	}
	idx := C.size_t(w.index)
	w.index++
	ok := C.imgDecodeFrameRGBA(w.src, idx, unsafe.Pointer(&w.buf.Pix[0]), C.int(w.width), C.int(w.height))
	if ok == 0 {
		runtime.KeepAlive(w)
		return Frame{}, errors.New("webp frame decode failed")
	}
	secs := float64(C.imgFrameDelaySeconds(w.src, idx))
	runtime.KeepAlive(w)
	dur := time.Duration(secs * float64(time.Second))
	if dur <= 10*time.Millisecond {
		dur = 100 * time.Millisecond
	}
	return Frame{Image: w.buf, Duration: dur}, nil
}

func (w *WebPAnimation) Rewind() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.index = 0
	return nil
}
