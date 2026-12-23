package desktop

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"finch/internal/attachment"
)

// Keep the source raster and encoding outside the measured operation.
func BenchmarkMedia4K(b *testing.B) {
	path := filepath.Join(b.TempDir(), "screen.png")
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 3840, 2160))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(i/4), byte(i/img.Stride), byte(i/(img.Stride*8)), 255
	}
	if err = png.Encode(f, img); err != nil {
		b.Fatal(err)
	}
	if err = f.Close(); err != nil {
		b.Fatal(err)
	}
	var a App
	defer a.CloseMedia()
	b.Run("Import", func(b *testing.B) {
		for b.Loop() {
			asset, err := a.media.spool.importOne(path, nil, false, maxObjectBytes)
			if err != nil {
				b.Fatal(err)
			}
			if asset.ref.Width != 3840 || asset.ref.Height != 2160 {
				b.Fatal("source size")
			}
			asset.discard()
		}
	})
	asset, err := a.media.spool.importOne(path, nil, false, maxObjectBytes)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Preview", func(b *testing.B) {
		for b.Loop() {
			in, err := asset.open()
			if err != nil {
				b.Fatal(err)
			}
			pixels, err := attachment.Preview(in)
			in.Close()
			if err != nil || pixels.Bounds().Size() != image.Pt(2048, 1152) {
				b.Fatal("preview size", err)
			}
		}
	})
}
