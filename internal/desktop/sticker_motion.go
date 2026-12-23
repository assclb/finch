package desktop

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/egoist/mygo/ui"
)

// A single hover/preview owns the decoder. Never put decoded animations in
// the thumbnail cache or keep a player running behind the closed panel.
type stickerMotion struct {
	key     string
	visible bool
	cancel  context.CancelFunc
	done    chan ui.VideoDecoder
	player  *ui.VideoPlayer
}

func (m *stickerMotion) stop() {
	if m.cancel != nil {
		m.cancel()
	}
	if m.done != nil {
		select {
		case dec := <-m.done:
			closeVideoDecoder(dec)
		default:
		}
	}
	if m.player != nil {
		m.player.Close()
	}
	*m = stickerMotion{}
}

func (m *stickerMotion) endFrame() {
	if !m.visible && m.key != "" {
		m.stop()
	}
	m.visible = false
}

func (m *stickerMotion) preview(c *ui.Context, key string, file *localAsset, raw, rawDir string, client *http.Client) *ui.VideoPlayer {
	if file == nil && raw == "" {
		return nil
	}
	if key != m.key {
		m.stop()
		m.key = key
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan ui.VideoDecoder, 1)
		m.cancel, m.done = cancel, done
		var src localAsset
		if file != nil {
			src = *file
		}
		go func() {
			dec := stickerGIF(ctx, src, raw, rawDir, client)
			if ctx.Err() != nil {
				closeVideoDecoder(dec)
				dec = nil
			}
			done <- dec
		}()
	}
	m.visible = true
	if m.done != nil {
		select {
		case decoder := <-m.done:
			m.done = nil
			if decoder != nil {
				if player, err := ui.NewVideoPlayer(decoder); err == nil {
					m.player = player.SetLoop(true)
				} else {
					closeVideoDecoder(decoder)
				}
			}
		default:
			c.After(35 * time.Millisecond)
		}
	}
	return m.player
}

func stickerGIF(ctx context.Context, file localAsset, raw, rawDir string, client *http.Client) ui.VideoDecoder {
	var data []byte
	var err error
	if file.path != "" {
		in, e := file.open()
		if e != nil {
			return nil
		}
		defer in.Close()
		data, err = io.ReadAll(io.LimitReader(in, autoImageLimit+1))
	} else if cached, ok := readStickerRaw(rawDir, raw); ok {
		data = cached
	} else {
		if client == nil {
			client = imageClient
		}
		data, err = imageBytes(ctx, client, raw, autoImageLimit)
		if err == nil && ctx.Err() == nil && len(data) > 0 && len(data) <= autoImageLimit {
			writeStickerRaw(rawDir, raw, data)
		}
	}
	if err != nil || ctx.Err() != nil || len(data) == 0 || len(data) > autoImageLimit {
		return nil
	}
	return decodeAnimation(data, 200)
}
