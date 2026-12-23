package desktop

import (
	"bytes"
	"context"
	"time"

	"finch/internal/attachment"
	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

const maxCustomEmojiCache = 64

type customEmojiSource interface {
	EmojiResources(context.Context, []string) (map[string]protocol.EmojiResource, error)
	DownloadEmojiResource(context.Context, protocol.EmojiResource) ([]byte, error)
}

type customEmojiEntry struct {
	res      protocol.EmojiResource
	bitmap   *ui.Bitmap
	width    int
	height   int
	loading  bool
	failedAt time.Time
}

type customEmojiCache struct {
	entries map[string]*customEmojiEntry
	order   []string
}

func (c *customEmojiCache) trimBitmaps() {
	for _, e := range c.entries {
		if e != nil && !e.loading {
			e.bitmap = nil
		}
	}
}

func (a *App) customEmojiLabel(key string) string {
	if e := a.customEmoji.entries[key]; e != nil && e.res.Text != "" {
		return "[" + e.res.Text + "]"
	}
	return im.Emoji(key)
}

func (a *App) ensureCustomEmoji(key string) *customEmojiEntry {
	if a.live == nil || key == "" {
		return nil
	}
	src, ok := a.live.api.(customEmojiSource)
	if !ok {
		return nil
	}
	if a.customEmoji.entries == nil {
		a.customEmoji.entries = make(map[string]*customEmojiEntry)
	}
	e := a.customEmoji.entries[key]
	if e != nil {
		if e.bitmap != nil || e.loading {
			return e
		}
		if !e.failedAt.IsZero() && time.Since(e.failedAt) < 5*time.Minute {
			return e
		}
	} else {
		if len(a.customEmoji.entries) >= maxCustomEmojiCache && len(a.customEmoji.order) > 0 {
			evict := a.customEmoji.order[0]
			a.customEmoji.order = a.customEmoji.order[1:]
			delete(a.customEmoji.entries, evict)
		}
		e = &customEmojiEntry{}
		a.customEmoji.entries[key] = e
		a.customEmoji.order = append(a.customEmoji.order, key)
	}
	e.loading = true
	e.failedAt = time.Time{}
	l := a.live
	cachedRes := e.res
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		res := cachedRes
		if res.ImageKey == "" {
			got, err := src.EmojiResources(ctx, []string{key})
			if err == nil {
				if found, ok := got[key]; ok {
					res = found
				}
			}
		}
		var bitmap *ui.Bitmap
		var w, h int
		if res.ImageKey != "" && !res.Deleted {
			if raw, err := src.DownloadEmojiResource(ctx, res); err == nil && len(raw) > 0 {
				if img, _, err := attachment.Thumbnail(bytes.NewReader(raw)); err == nil && img != nil {
					b := img.Bounds()
					w, h = b.Dx(), b.Dy()
					bitmap = ui.NewBitmap(img)
				}
			}
		}
		return func() {
			if a.live != l {
				return
			}
			cur := a.customEmoji.entries[key]
			if cur == nil {
				return
			}
			cur.loading = false
			if res.Key != "" {
				cur.res = res
			}
			if bitmap != nil {
				cur.bitmap = bitmap
				cur.width, cur.height = w, h
				cur.failedAt = time.Time{}
			} else {
				cur.failedAt = time.Now()
			}
		}
	})
	return e
}

func (a *App) drawEmoji(c *ui.Context, key string, size float32) {
	if img := installedEmoji().icon(key); img != nil {
		ui.Image(c, img).Size(size, size).Fit(ui.Contain).Label(im.Emoji(key))
		return
	}
	if e := a.ensureCustomEmoji(key); e != nil {
		if e.bitmap != nil {
			w := size
			bw, bh := e.width, e.height
			if bw <= 0 || bh <= 0 {
				bw, bh = e.res.Width, e.res.Height
			}
			if bw > 0 && bh > 0 {
				w = min(size*6, max(size, size*float32(bw)/float32(bh)))
			}
			ui.Image(c, e.bitmap).Size(w, size).Fit(ui.Contain).Label(a.customEmojiLabel(key))
			return
		}
		if e.res.Text != "" {
			ui.Text(c, "["+e.res.Text+"]").FontSize(size * 0.78).MaxLines(1).MaxWidth(96)
			return
		}
	}
	ui.Text(c, im.Emoji(key)).FontSize(size * 0.87).MaxLines(1).MaxWidth(80)
}
