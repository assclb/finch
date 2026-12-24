// Package attachment handles image data independently of the desktop and transport.
package attachment

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxPixels        = 100_000_000
	maxPreviewSide   = 8192
	maxPreviewPixels = 16_000_000
	nativeThumbAbove = 2_000_000
)

var ErrPicture = errors.New("图片无法解码或超过 1 亿像素，请用回形针作为文件发送")

// Thumbnail returns the source size separately so a decoder never mutates
// the live message or attachment while another goroutine renders it.
func Thumbnail(in io.ReadSeeker) (*image.RGBA, image.Point, error) {
	return decode(in, 480, 320)
}

// StickerPreview preserves the entire frame, including tall and wide captions.
func StickerPreview(in io.ReadSeeker) (*image.RGBA, error) {
	img, _, err := decode(in, 144, 144)
	return img, err
}

func previewBounds(srcW, srcH int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return maxPreviewSide, maxPreviewSide
	}
	scale := 1.0
	if srcW > maxPreviewSide {
		scale = min(scale, float64(maxPreviewSide)/float64(srcW))
	}
	if srcH > maxPreviewSide {
		scale = min(scale, float64(maxPreviewSide)/float64(srcH))
	}
	if pixels := float64(srcW) * float64(srcH) * scale * scale; pixels > maxPreviewPixels {
		scale *= math.Sqrt(maxPreviewPixels / pixels)
	}
	if scale >= 1.0 {
		return srcW, srcH
	}
	return max(1, int(math.Round(float64(srcW)*scale))), max(1, int(math.Round(float64(srcH)*scale)))
}

// Preview decodes an image for full-screen viewing, preserving 1:1 native
// pixels for Retina/4K and tall screenshots up to 16 MP / 8192 px per side
// while safely downsampling huge camera photos (24MP-100MP).
func Preview(in io.ReadSeeker) (*image.RGBA, error) {
	w, h := maxPreviewSide, maxPreviewSide
	if cfg, _, err := image.DecodeConfig(in); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		w, h = previewBounds(cfg.Width, cfg.Height)
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := decode(in, w, h)
	return img, err
}

func decode(in io.ReadSeeker, w, h int) (*image.RGBA, image.Point, error) {
	cfg, _, err := image.DecodeConfig(in)
	if err != nil {
		// Fallback to native ImageIO decoder for formats Go stdlib does not decode (e.g. HEIC).
		if _, seekErr := in.Seek(0, io.SeekStart); seekErr == nil {
			if raw, readErr := io.ReadAll(io.LimitReader(in, 64<<20)); readErr == nil {
				if img, size, ok := decodeScaledNative(raw, w, h); ok {
					return img, size, nil
				}
			}
		}
		return nil, image.Point{}, ErrPicture
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels/cfg.Height {
		return nil, image.Point{}, ErrPicture
	}
	if _, err = in.Seek(0, io.SeekStart); err != nil {
		return nil, image.Point{}, err
	}
	// Subsample high-megapixel photos natively only when downscaling is actually
	// needed (e.g. thumbnails or 24MP/48MP photos), avoiding resampling crisp screenshots.
	needsScale := cfg.Width > w || cfg.Height > h
	if needsScale && cfg.Width*cfg.Height > nativeThumbAbove {
		if raw, readErr := io.ReadAll(io.LimitReader(in, 64<<20)); readErr == nil {
			if img, size, ok := decodeScaledNative(raw, w, h); ok {
				return img, size, nil
			}
			in = bytes.NewReader(raw)
		} else {
			return nil, image.Point{}, readErr
		}
	}
	src, _, err := image.Decode(in)
	if err != nil {
		return nil, image.Point{}, err
	}
	size := image.Pt(cfg.Width, cfg.Height)
	scale := min(1.0, float64(w)/float64(cfg.Width), float64(h)/float64(cfg.Height))
	if scale == 1 {
		if rgba, ok := src.(*image.RGBA); ok {
			return rgba, size, nil
		}
		b := src.Bounds()
		dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
		return dst, size, nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(math.Round(float64(cfg.Width)*scale))), max(1, int(math.Round(float64(cfg.Height)*scale)))))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst, size, nil
}

// ClipboardPNG preserves original PNG bytes and converts other formats at
// their original dimensions, independently of the scaled display image.
func ClipboardPNG(in io.Reader, mime string) ([]byte, error) {
	if mime == "image/png" {
		return io.ReadAll(in)
	}
	src, _, err := image.Decode(in)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err = png.Encode(&buf, src); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DisplayPNG returns PNG bytes bounded to (maxW, maxH) and the 16MP preview
// budget for OCR or floating native preview windows, preserving crisp Retina
// PNG screenshots untouched while guarding against 48MP memory spikes.
func DisplayPNG(in io.ReadSeeker, mime string, maxW, maxH int) ([]byte, error) {
	if cfg, _, err := image.DecodeConfig(in); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		pw, ph := previewBounds(cfg.Width, cfg.Height)
		maxW, maxH = min(maxW, pw), min(maxH, ph)
		if cfg.Width <= maxW && cfg.Height <= maxH {
			if _, err = in.Seek(0, io.SeekStart); err == nil && mime == "image/png" {
				return io.ReadAll(in)
			}
		}
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := decode(in, maxW, maxH)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err = png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GIF decoding retains every frame. Inspect the container before DecodeAll
// and fall back to a still thumbnail above the frame or pixel budget.
func AnimatedGIF(b []byte) bool {
	if len(b) < 13 || string(b[:3]) != "GIF" {
		return false
	}
	u := func(i int) int { return int(binary.LittleEndian.Uint16(b[i:])) }
	palette := func(flag byte) int {
		if flag&128 != 0 {
			return 6 << int(flag&7)
		}
		return 0
	}
	pixels := u(6) * u(8)
	if pixels == 0 || pixels > 2_000_000 {
		return false
	}
	frames := 0
	for i := 13 + palette(b[10]); i < len(b); {
		switch b[i] {
		case 0x3b:
			return frames > 1
		case 0x21:
			i += 2
		case 0x2c:
			if i+10 >= len(b) {
				return false
			}
			frames++
			if frames > 300 || frames*pixels > 24_000_000 || u(i+5)*u(i+7) > pixels {
				return false
			}
			i += 11 + palette(b[i+9])
		default:
			return false
		}
		for i < len(b) {
			n := int(b[i])
			i += n + 1
			if n == 0 {
				break
			}
		}
	}
	return false
}
