//go:build darwin

package attachment

/*
#cgo LDFLAGS: -framework ImageIO -framework CoreGraphics -framework CoreFoundation
#include <ImageIO/ImageIO.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <math.h>

static int decodeNativeThumb(const void *bytes, size_t length, int maxW, int maxH, int *origW, int *origH, unsigned char **outRGBA, int *outW, int *outH) {
	CFDataRef data = CFDataCreate(kCFAllocatorDefault, (const UInt8 *)bytes, (CFIndex)length);
	if (!data) return 0;
	CGImageSourceRef src = CGImageSourceCreateWithData(data, NULL);
	CFRelease(data);
	if (!src) return 0;
	if (CGImageSourceGetCount(src) == 0) {
		CFRelease(src);
		return 0;
	}

	int effW = 0, effH = 0;
	CFDictionaryRef props = CGImageSourceCopyPropertiesAtIndex(src, 0, NULL);
	if (props) {
		CFNumberRef pw = (CFNumberRef)CFDictionaryGetValue(props, kCGImagePropertyPixelWidth);
		CFNumberRef ph = (CFNumberRef)CFDictionaryGetValue(props, kCGImagePropertyPixelHeight);
		CFNumberRef po = (CFNumberRef)CFDictionaryGetValue(props, kCGImagePropertyOrientation);
		int w = 0, h = 0, orient = 1;
		if (pw) CFNumberGetValue(pw, kCFNumberIntType, &w);
		if (ph) CFNumberGetValue(ph, kCFNumberIntType, &h);
		if (po) CFNumberGetValue(po, kCFNumberIntType, &orient);
		if (orient >= 5 && orient <= 8) {
			int tmp = w; w = h; h = tmp;
		}
		effW = w;
		effH = h;
		*origW = w;
		*origH = h;
		CFRelease(props);
	}

	// Compute exact longest-side target so ImageIO scales to fit (maxW, maxH)
	// in a single high-quality pass without triggering a blurry second rescale.
	int maxPixel = maxW > maxH ? maxW : maxH;
	if (effW > 0 && effH > 0) {
		double scaleW = (double)maxW / (double)effW;
		double scaleH = (double)maxH / (double)effH;
		double scale = scaleW < scaleH ? scaleW : scaleH;
		if (scale > 1.0) scale = 1.0;
		int maxDim = effW > effH ? effW : effH;
		int target = (int)ceil((double)maxDim * scale);
		if (target < 1) target = 1;
		maxPixel = target;
	}

	CFNumberRef maxNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &maxPixel);
	const void *keys[3] = {
		kCGImageSourceCreateThumbnailFromImageAlways,
		kCGImageSourceThumbnailMaxPixelSize,
		kCGImageSourceCreateThumbnailWithTransform
	};
	const void *vals[3] = {
		kCFBooleanTrue,
		maxNum,
		kCFBooleanTrue
	};
	CFDictionaryRef opts = CFDictionaryCreate(
		kCFAllocatorDefault, keys, vals, 3,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);
	CFRelease(maxNum);
	if (!opts) {
		CFRelease(src);
		return 0;
	}

	CGImageRef img = CGImageSourceCreateThumbnailAtIndex(src, 0, opts);
	CFRelease(opts);
	CFRelease(src);
	if (!img) return 0;

	int tw = (int)CGImageGetWidth(img);
	int th = (int)CGImageGetHeight(img);
	if (tw <= 0 || th <= 0 || tw > maxPixel+4 || th > maxPixel+4) {
		CGImageRelease(img);
		return 0;
	}
	size_t bufSize = (size_t)tw * (size_t)th * 4;
	unsigned char *buf = (unsigned char *)calloc(1, bufSize);
	if (!buf) {
		CGImageRelease(img);
		return 0;
	}
	CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
	if (!cs) {
		free(buf);
		CGImageRelease(img);
		return 0;
	}
	CGContextRef ctx = CGBitmapContextCreate(
		buf, (size_t)tw, (size_t)th, 8, (size_t)tw * 4, cs,
		kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big
	);
	CGColorSpaceRelease(cs);
	if (!ctx) {
		free(buf);
		CGImageRelease(img);
		return 0;
	}
	CGContextSetInterpolationQuality(ctx, kCGInterpolationHigh);
	CGContextDrawImage(ctx, CGRectMake(0, 0, tw, th), img);
	CGContextRelease(ctx);
	CGImageRelease(img);

	*outRGBA = buf;
	*outW = tw;
	*outH = th;
	if (*origW <= 0 || *origH <= 0) {
		*origW = tw;
		*origH = th;
	}
	return 1;
}
*/
import "C"

import (
	"image"
	"unsafe"

	"golang.org/x/image/draw"
)

// decodeScaledNative uses macOS ImageIO subsampled thumbnail decoding so high-megapixel
// photos (24MP-100MP JPEGs or HEICs) never allocate a full-resolution bitmap in Go RAM.
func decodeScaledNative(data []byte, maxW, maxH int) (*image.RGBA, image.Point, bool) {
	if len(data) == 0 || maxW <= 0 || maxH <= 0 {
		return nil, image.Point{}, false
	}
	var origW, origH, outW, outH C.int
	var ptr *C.uchar
	ok := C.decodeNativeThumb(unsafe.Pointer(&data[0]), C.size_t(len(data)), C.int(maxW), C.int(maxH), &origW, &origH, &ptr, &outW, &outH)
	if ok == 0 || ptr == nil {
		return nil, image.Point{}, false
	}
	defer C.free(unsafe.Pointer(ptr))

	ow, oh := int(origW), int(origH)
	if ow <= 0 || oh <= 0 || ow > maxPixels/oh {
		return nil, image.Point{}, false
	}
	tw, th := int(outW), int(outH)
	rgba := image.NewRGBA(image.Rect(0, 0, tw, th))
	src := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), tw*th*4)
	copy(rgba.Pix, src)

	// Guard against 1-2px rounding overflow only; use CatmullRom to preserve text sharpness.
	if tw > maxW || th > maxH {
		scale := min(float64(maxW)/float64(tw), float64(maxH)/float64(th))
		nw, nh := max(1, int(float64(tw)*scale)), max(1, int(float64(th)*scale))
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		draw.CatmullRom.Scale(dst, dst.Bounds(), rgba, rgba.Bounds(), draw.Src, nil)
		rgba = dst
	}
	return rgba, image.Pt(ow, oh), true
}
