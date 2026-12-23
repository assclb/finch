package attachment

import (
	"bytes"
	"encoding/binary"
	"io"
)

var (
	pngSig  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	riffSig = []byte("RIFF")
	webpSig = []byte("WEBP")
)

// AnimatedPNG reports whether b is a bounded multi-frame APNG (acTL chunk with >1 frames).
func AnimatedPNG(b []byte) bool {
	if len(b) < 33 || !bytes.Equal(b[:8], pngSig) {
		return false
	}
	var w, h uint32
	for off := 8; off+12 <= len(b); {
		length := int(binary.BigEndian.Uint32(b[off : off+4]))
		if length < 0 || off+12+length > len(b) {
			return false
		}
		typ := string(b[off+4 : off+8])
		data := b[off+8 : off+8+length]
		switch typ {
		case "IHDR":
			if len(data) < 8 {
				return false
			}
			w = binary.BigEndian.Uint32(data[0:4])
			h = binary.BigEndian.Uint32(data[4:8])
			if w == 0 || h == 0 || uint64(w)*uint64(h) > 2_000_000 {
				return false
			}
		case "acTL":
			if len(data) < 8 {
				return false
			}
			frames := binary.BigEndian.Uint32(data[0:4])
			if frames <= 1 || frames > 300 {
				return false
			}
			if w > 0 && h > 0 && uint64(frames)*uint64(w)*uint64(h) > 24_000_000 {
				return false
			}
			return true
		case "IDAT", "IEND":
			return false
		}
		off += 12 + length
	}
	return false
}

// AnimatedWebP reports whether b is an animated WebP container (VP8X animation flag or ANIM chunk).
func AnimatedWebP(b []byte) bool {
	if len(b) < 20 || !bytes.Equal(b[:4], riffSig) || !bytes.Equal(b[8:12], webpSig) {
		return false
	}
	for off := 12; off+8 <= len(b); {
		fourcc := string(b[off : off+4])
		size := int(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		if size < 0 || off+8+size > len(b) {
			return false
		}
		switch fourcc {
		case "VP8X":
			if size >= 1 && b[off+8]&0x02 != 0 {
				return true
			}
		case "ANIM":
			return true
		case "VP8 ", "VP8L":
			return false
		}
		step := size + (size & 1)
		off += 8 + step
	}
	return false
}

// IsAnimated reports whether b contains a supported animated image (GIF, APNG, or Animated WebP).
func IsAnimated(b []byte) bool {
	return AnimatedGIF(b) || AnimatedPNG(b) || AnimatedWebP(b)
}

// MightBeAnimated does a cheap prefix check before reading a full file into memory.
func MightBeAnimated(head []byte) bool {
	if len(head) >= 3 && string(head[:3]) == "GIF" {
		return true
	}
	if len(head) >= 8 && bytes.Equal(head[:8], pngSig) {
		return bytes.Contains(head, []byte("acTL"))
	}
	if len(head) >= 12 && bytes.Equal(head[:4], riffSig) && bytes.Equal(head[8:12], webpSig) {
		return AnimatedWebP(head) || bytes.Contains(head, []byte("ANIM"))
	}
	return false
}

// ReadAnimated reads an animated image up to limit bytes only if its header indicates animation.
// Returns (nil, nil) for static images like JPEG, plain PNG, or plain WebP.
func ReadAnimated(in io.ReadSeeker, limit int64) ([]byte, error) {
	var head [4096]byte
	n, err := io.ReadFull(in, head[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if n == 0 || !MightBeAnimated(head[:n]) {
		return nil, nil
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit || !IsAnimated(data) {
		return nil, nil
	}
	return data, nil
}
