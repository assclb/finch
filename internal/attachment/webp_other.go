//go:build !darwin

package attachment

import (
	"errors"
	"image"
	"time"
)

type Frame struct {
	Image    *image.RGBA
	Duration time.Duration
}

type WebPAnimation struct{}

func OpenAnimatedWebP([]byte, int) (*WebPAnimation, error) {
	return nil, errors.New("animated webp decoding requires macOS")
}

func (*WebPAnimation) Next() (Frame, error) { return Frame{}, errors.New("unsupported") }
func (*WebPAnimation) Rewind() error        { return nil }
func (*WebPAnimation) Close() error         { return nil }
