package desktop

import (
	"context"
	"time"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

const autoImageLimit = 8 << 20

type imageRequest struct {
	id  messageRef
	key string
}

// Background previews never own the composer, progress bar or full-size viewer.
type automaticImages struct {
	current imageRequest
	task    *progress
	done    chan func()
	failed  map[imageRequest]bool
}

func (q *automaticImages) cancel() {
	if q.task != nil {
		q.task.stop()
	}
}

// Only rows laid out near the viewport get a placeholder. Check its previous
// bounds as a long post can contain many pictures below the visible portion.
func (a *App) autoImage(c *ui.Context, source mediaSource, m im.Message, bg ui.Color) bool {
	f := m.Attachment
	q := &a.media.auto
	key := imageRequest{ref(m), f.Key}
	budget := min(int64(autoImageLimit), maxSessionBytes-a.media.used)
	if f.Key == "" || m.Removed || budget <= 0 || f.Size > budget || q.failed[key] {
		return false
	}
	w, h := float32(164), float32(90)
	if f.Width > 0 && f.Height > 0 {
		scale := min(float32(1), 240/float32(f.Width), 160/float32(f.Height))
		w, h = max(28, float32(f.Width)*scale), max(28, float32(f.Height)*scale)
	}
	b := ui.Box(c.Key(key)).Size(w, h).Radius(10).Background(bg).Center()
	b.Children(func() { symbol(c, "photo", 20, colors(c).muted) })
	if q.done != nil || a.hidden || a.active != m.ChatID || a.media.done != nil || a.media.rebuilding != nil || a.display.asset != nil || a.live.ctx.Err() != nil {
		return true
	}
	r := b.Bounds()
	if r.H == 0 {
		c.After(16 * time.Millisecond)
		return true
	}
	_, height := c.Size()
	if r.Y+r.H <= 0 || r.Y >= height {
		return true
	}
	a.fetchImage(source, m, key, budget)
	// Virtual list rows may be built after View has scheduled its frame.
	c.After(50 * time.Millisecond)
	return true
}

func (a *App) fetchImage(source mediaSource, m im.Message, key imageRequest, budget int64) {
	q := &a.media.auto
	ctx, cancel := context.WithTimeout(a.live.ctx, 15*time.Second)
	task := newProgress(ctx, m.Attachment.Size)
	done := make(chan func(), 1)
	q.current, q.task, q.done = key, task, done
	go func() {
		f, err := a.media.spool.fetch(source, m, task, budget)
		done <- func() {
			defer cancel()
			defer task.stop()
			if err != nil || task.ctx.Err() != nil || a.active != m.ChatID || a.asset(m) != nil || a.live.recalled[key.id] {
				if f != nil {
					f.discard()
				}
				if task.ctx.Err() != context.Canceled && a.active == m.ChatID {
					if q.failed == nil {
						q.failed = make(map[imageRequest]bool)
					}
					q.failed[key] = true
				}
				return
			}
			f.downloaded = true
			a.media.add(f)
			a.bindAsset(m, f)
		}
		a.wakeMedia()
	}()
}
