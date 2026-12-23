package desktop

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"sync/atomic"
	"testing"

	"finch/internal/im/protocol"
)

type customEmojiTestAPI struct {
	*savedFeed
	metaCalls     atomic.Int32
	downloadCalls atomic.Int32
	failDownload  atomic.Bool
	pngBytes      []byte
}

func (c *customEmojiTestAPI) Reactions(_ context.Context, _ protocol.Chat, _ []string) (map[string][]protocol.Reaction, error) {
	return map[string][]protocol.Reaction{
		"dog": {{
			Kind:   "7308665723713552388",
			Count:  1,
			People: []string{"u1"},
		}},
	}, nil
}

func (c *customEmojiTestAPI) EmojiResources(_ context.Context, keys []string) (map[string]protocol.EmojiResource, error) {
	c.metaCalls.Add(1)
	out := make(map[string]protocol.EmojiResource, len(keys))
	for _, k := range keys {
		if k == "7308665723713552388" {
			out[k] = protocol.EmojiResource{
				Key:        k,
				Text:       "还得是你！",
				ImageKey:   "v3_005q_custom_badge",
				Width:      170,
				Height:     32,
				UseFileAPI: true,
			}
		}
	}
	return out, nil
}

func (c *customEmojiTestAPI) DownloadEmojiResource(_ context.Context, _ protocol.EmojiResource) ([]byte, error) {
	c.downloadCalls.Add(1)
	if c.failDownload.Load() {
		return nil, errors.New("network error")
	}
	return c.pngBytes, nil
}

func wideBadgePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: 255, G: 200, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCustomEmojiReactionResolvesAndTrims(t *testing.T) {
	const emojiKey = "7308665723713552388"
	api := &customEmojiTestAPI{
		savedFeed: &savedFeed{},
		pngBytes:  wideBadgePNG(t, 170, 32),
	}
	a, tt := connected(t, api)
	t.Cleanup(a.CloseMedia)
	tt.SetSize(960, 645)
	waitJobs(t, a, tt, 0)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	tt.Frame()

	e := a.customEmoji.entries[emojiKey]
	if e == nil || e.bitmap == nil {
		t.Fatalf("expected custom emoji bitmap to load, got %+v", e)
	}
	if e.width != 170 || e.height != 32 {
		t.Fatalf("expected 170x32 aspect preserved, got %dx%d", e.width, e.height)
	}
	if got := a.customEmojiLabel(emojiKey); got != "[还得是你！]" {
		t.Fatalf("expected resolved Chinese label, got %q", got)
	}
	if _, ok := tt.Find("添加回应 [还得是你！]"); !ok {
		t.Fatal("expected reaction button label to reflect resolved custom emoji name")
	}
	if api.metaCalls.Load() != 1 || api.downloadCalls.Load() != 1 {
		t.Fatalf("expected 1 meta + 1 download call, got meta=%d dl=%d", api.metaCalls.Load(), api.downloadCalls.Load())
	}

	// TrimImages releases decoded bitmap while retaining resolved metadata.
	a.TrimImages()
	if e.bitmap != nil {
		t.Fatal("TrimImages did not release custom emoji bitmap")
	}
	if e.res.Text != "还得是你！" || e.res.ImageKey != "v3_005q_custom_badge" {
		t.Fatalf("TrimImages should preserve resolved metadata, got %+v", e.res)
	}

	// Re-rendering after trim only re-downloads image bytes (0 extra cmd=143 calls).
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if api.metaCalls.Load() != 1 || api.downloadCalls.Load() != 2 {
		t.Fatalf("expected metadata reuse after trim, got meta=%d dl=%d", api.metaCalls.Load(), api.downloadCalls.Load())
	}

	// When image download fails, label fallback stays readable and retries are throttled.
	a.TrimImages()
	api.failDownload.Store(true)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	tt.Frame()
	tt.Frame()
	if api.downloadCalls.Load() != 3 {
		t.Fatalf("expected failed download to be throttled without spin-loop, got dl=%d", api.downloadCalls.Load())
	}
	if got := a.customEmojiLabel(emojiKey); got != "[还得是你！]" {
		t.Fatalf("expected text fallback to stay readable on download error, got %q", got)
	}
}
