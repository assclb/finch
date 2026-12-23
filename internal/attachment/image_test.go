package attachment_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"finch/internal/attachment"
)

func TestDecodeSizes(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2560, 1280))); err != nil {
		t.Fatal(err)
	}
	reader := func() *bytes.Reader { return bytes.NewReader(buf.Bytes()) }
	thumb, source, err := attachment.Thumbnail(reader())
	if err != nil || source != image.Pt(2560, 1280) || thumb.Bounds().Size() != image.Pt(480, 240) {
		t.Fatal(source, err)
	}
	preview, err := attachment.Preview(reader())
	if err != nil || preview.Bounds().Size() != image.Pt(2048, 1024) {
		t.Fatal("preview size", err)
	}
	raw, err := attachment.ClipboardPNG(reader(), "image/png")
	if err != nil || !bytes.Equal(raw, buf.Bytes()) {
		t.Fatal("changed PNG", err)
	}
	if _, err := attachment.Preview(bytes.NewReader(buf.Bytes()[:10])); !errors.Is(err, attachment.ErrPicture) {
		t.Fatal("truncated image", err)
	}
}

func TestClipboardAndAnimation(t *testing.T) {
	var buf bytes.Buffer
	small := image.NewRGBA(image.Rect(0, 0, 31, 17))
	if err := jpeg.Encode(&buf, small, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := attachment.ClipboardPNG(&buf, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	out, err := png.Decode(bytes.NewReader(raw))
	if err != nil || out.Bounds() != small.Bounds() {
		t.Fatal("jpeg dimensions", err)
	}
	pic := image.NewPaletted(image.Rect(0, 0, 10, 10), color.Palette{color.Black, color.White})
	buf.Reset()
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{pic, pic}, Delay: []int{5, 5}}); err != nil {
		t.Fatal(err)
	}
	if !attachment.AnimatedGIF(buf.Bytes()) || attachment.AnimatedGIF(buf.Bytes()[:16]) {
		t.Fatal("animation detection")
	}
}

func TestHighMegapixelPhonePhoto(t *testing.T) {
	// Standard iPhone 24MP photo is 5712x4284 (24,470,208 pixels), slightly above 24,000,000.
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 5712, 4284)), &jpeg.Options{Quality: 20}); err != nil {
		t.Fatal(err)
	}
	thumb, src, err := attachment.Thumbnail(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("Thumbnail failed on 24.47MP JPEG: %v", err)
	}
	if src != image.Pt(5712, 4284) || thumb.Bounds().Dx() > 480 || thumb.Bounds().Dy() > 320 {
		t.Fatalf("unexpected thumb result: src=%v thumb=%v", src, thumb.Bounds().Size())
	}
	preview, err := attachment.Preview(bytes.NewReader(buf.Bytes()))
	if err != nil || preview.Bounds().Dx() > 2048 || preview.Bounds().Dy() > 1536 {
		t.Fatalf("Preview failed on 24.47MP JPEG: err=%v size=%v", err, preview)
	}
}
