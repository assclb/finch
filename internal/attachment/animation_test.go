package attachment

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"testing"
)

func TestAnimatedDetectors(t *testing.T) {
	// Static PNG is not animated.
	var staticPNG bytes.Buffer
	_ = png.Encode(&staticPNG, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if AnimatedPNG(staticPNG.Bytes()) || IsAnimated(staticPNG.Bytes()) || MightBeAnimated(staticPNG.Bytes()) {
		t.Fatal("static PNG misclassified as animated")
	}

	// Synthetic APNG header: PNG signature + IHDR + acTL (2 frames) + IDAT.
	var apng bytes.Buffer
	apng.Write(pngSig)
	writeChunk := func(typ string, payload []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(payload)))
		apng.Write(lenBuf[:])
		apng.WriteString(typ)
		apng.Write(payload)
		apng.Write([]byte{0, 0, 0, 0}) // dummy CRC
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], 16)
	binary.BigEndian.PutUint32(ihdr[4:8], 16)
	writeChunk("IHDR", ihdr)
	actl := make([]byte, 8)
	binary.BigEndian.PutUint32(actl[0:4], 2)
	writeChunk("acTL", actl)
	writeChunk("IDAT", []byte{1})
	if !AnimatedPNG(apng.Bytes()) || !IsAnimated(apng.Bytes()) || !MightBeAnimated(apng.Bytes()) {
		t.Fatal("APNG not detected")
	}

	// Synthetic Animated WebP header: RIFF + WEBP + VP8X (anim flag 0x02).
	webp := make([]byte, 30)
	copy(webp[0:4], "RIFF")
	binary.LittleEndian.PutUint32(webp[4:8], 22)
	copy(webp[8:12], "WEBP")
	copy(webp[12:16], "VP8X")
	binary.LittleEndian.PutUint32(webp[16:20], 10)
	webp[20] = 0x02 // animation flag
	if !AnimatedWebP(webp) || !IsAnimated(webp) || !MightBeAnimated(webp) {
		t.Fatal("Animated WebP not detected")
	}
	// Clear animation flag -> static WebP.
	webp[20] = 0x00
	if AnimatedWebP(webp) || IsAnimated(webp) || MightBeAnimated(webp) {
		t.Fatal("static WebP misclassified as animated")
	}

	// ReadAnimated reads animated GIF and skips static PNG.
	var animGIF bytes.Buffer
	pal := color.Palette{color.Black, color.White}
	f1 := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	_ = gif.EncodeAll(&animGIF, &gif.GIF{Image: []*image.Paletted{f1, f2}, Delay: []int{10, 10}})
	got, err := ReadAnimated(bytes.NewReader(animGIF.Bytes()), 1<<20)
	if err != nil || len(got) == 0 {
		t.Fatalf("ReadAnimated failed for GIF: len=%d err=%v", len(got), err)
	}
	gotStatic, err := ReadAnimated(bytes.NewReader(staticPNG.Bytes()), 1<<20)
	if err != nil || gotStatic != nil {
		t.Fatalf("ReadAnimated should skip static PNG: len=%d err=%v", len(gotStatic), err)
	}
}
