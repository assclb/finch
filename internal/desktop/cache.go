package desktop

import (
	"image"
	"image/png"
	"os"
	"slices"

	"finch/internal/attachment"
	"github.com/egoist/mygo/ui"
)

// Pixel bytes are an estimate for decoded images only. Neither original
// attachments nor database pages count towards this budget.
const thumbBudget = 8 << 20

func bitmapBytes(img *ui.Bitmap) int64 {
	w, h := img.Size()
	return int64(w) * int64(h) * 4
}

func (m *mediaSession) thumbBytes() int64 {
	var n int64
	for _, img := range m.thumbs {
		n += bitmapBytes(img)
	}
	return n
}

// Only small, pre-scaled thumbnails are read during layout.
func (m *mediaSession) thumb(f *localAsset) *ui.Bitmap {
	key := f.ref.Key
	if i := slices.Index(m.order, key); i >= 0 {
		m.order = append(slices.Delete(m.order, i, i+1), key)
		return m.thumbs[key]
	}
	var img image.Image
	var err error
	if f.path == "" {
		in, _ := f.open()
		img, _, err = attachment.Thumbnail(in)
		in.Close()
	} else {
		in, e := os.Open(f.path + ".png")
		if e != nil {
			if os.IsNotExist(e) {
				m.rebuildThumb(f)
			}
			return nil
		}
		img, err = png.Decode(in)
		in.Close()
	}
	if err != nil {
		return nil
	}
	if m.thumbs == nil {
		m.thumbs = make(map[string]*ui.Bitmap)
	}
	bitmap := ui.NewBitmap(img)
	used := m.thumbBytes() + bitmapBytes(bitmap)
	for len(m.order) > 0 && (len(m.order) >= 20 || used > thumbBudget) {
		used -= bitmapBytes(m.thumbs[m.order[0]])
		delete(m.thumbs, m.order[0])
		m.order = m.order[1:]
	}
	m.order = append(m.order, key)
	m.thumbs[key] = bitmap
	return m.thumbs[key]
}

func (a *App) KeepInBackground() bool { return a.prefs.Background }

func (a *App) ShowPreview() { a.hidden = false }
func (a *App) HidePreview() {
	a.hidden = true
	a.voice.stop()
	a.media.auto.cancel()
	a.preview = 0
	a.closeViewer()
	a.TrimImages()
}

// TrimImages is called on the UI thread. Active transfers and full-size
// previews keep ownership of their own buffers until finished.
func (a *App) TrimImages() {
	a.media.thumbs = nil
	a.media.order = nil
	for key, v := range a.icons.entries {
		if !v.pending {
			delete(a.icons.entries, key)
		}
	}
	for key, v := range a.stickers.previews.entries {
		if !v.pending {
			delete(a.stickers.previews.entries, key)
		}
	}
	a.media.motion.stopAll()
	a.stickers.motion.stop()
	a.roster.trim()
	a.customEmoji.trimBitmaps()
	installedEmoji().releaseSheet()
}

func (a *App) cacheSettings(c *ui.Context) {
	pal := colors(c)
	size := a.media.thumbBytes()
	avatars := 0
	for _, icon := range a.icons.entries {
		if icon.bitmap != nil {
			size += bitmapBytes(icon.bitmap)
			avatars++
		}
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			label := "图片缓存约 " + sizeLabel(size)
			if a.live != nil {
				label += " · 头像 " + number(avatars) + " 张"
			}
			ui.Text(c, label).FontSize(14).TextColor(pal.ink)
			ui.Spacer(c)
			if action(c, "清理图片缓存") {
				a.TrimImages()
			}
		})
		ui.Text(c, "仅释放内存中的缩略图和头像，保留聊天记录、草稿和原件。").FontSize(12).TextColor(pal.muted)
	})
}
