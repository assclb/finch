package desktop

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"finch/internal/attachment"
	"github.com/egoist/mygo/ui"
)

func writeThumb(path string, img image.Image) error {
	file, err := os.OpenFile(path+".png", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	err = enc.Encode(file, img)
	if e := file.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(path + ".png")
	}
	return err
}

func thumbSize(f *localAsset) int64 {
	if f.path != "" && f.ref.Image {
		if stat, e := os.Lstat(f.path + ".png"); e == nil && stat.Mode().IsRegular() {
			return stat.Size()
		}
	}
	return 0
}

// Rebuild at most one visible thumbnail at a time. The worker owns its
// decoder and never mutates a live attachment or a UI bitmap.
func (m *mediaSession) rebuildThumb(f *localAsset) {
	if m.rebuilding != nil || m.done != nil || f.noThumb || m.items[f.ref.Key] != f {
		return
	}
	done := make(chan func(), 1)
	m.rebuilding = done
	copyOfFile := *f
	wake := m.wake
	go func() {
		in, err := copyOfFile.open()
		if err == nil {
			var pixels *image.RGBA
			pixels, _, err = attachment.Thumbnail(in)
			in.Close()
			if err == nil {
				err = writeThumb(copyOfFile.path, pixels)
			}
		}
		done <- func() {
			if m.items[f.ref.Key] != f {
				if err == nil {
					_ = os.Remove(copyOfFile.path + ".png")
				}
				return
			}
			f.thumbSize = thumbSize(f)
			f.noThumb = f.thumbSize == 0
		}
		if wake != nil {
			wake()
		}
	}()
}

func (a *App) pruneOrphanMedia() int64 {
	m := &a.media
	if !m.spool.persistent || m.spool.dir == "" {
		return 0
	}
	dir := filepath.Clean(m.spool.dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	keep := make(map[string]bool, len(m.items)*2)
	for _, f := range m.items {
		if f.path != "" && filepath.Dir(f.path) == dir {
			base := filepath.Base(f.path)
			keep[base] = true
			keep[base+".png"] = true
		}
	}
	var freed int64
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "item-") || !entry.Type().IsRegular() || keep[name] {
			continue
		}
		var size int64
		if info, err := entry.Info(); err == nil {
			size = info.Size()
		}
		if err := os.Remove(filepath.Join(dir, name)); err == nil {
			freed += size
		}
	}
	return freed
}

func (a *App) diskCacheBytes() int64 {
	var total int64
	for _, f := range a.media.items {
		total += f.thumbSize
		if f.downloaded {
			total += f.ref.Size
		}
	}
	total += a.stickers.diskCacheBytes()
	return total
}

// Only downloads created in this session and generated thumbnails are
// replaceable. Never walk or delete unregistered files in the spool.
func (a *App) clearDiskCache() {
	m := &a.media
	if m.done != nil || m.rebuilding != nil || a.display.asset != nil {
		return
	}
	m.auto.cancel()
	before := a.diskCacheBytes()
	protected := map[*localAsset]bool{}
	for _, p := range a.people {
		for _, f := range p.attachments {
			protected[f] = true
		}
		for _, td := range p.topicDrafts {
			for _, f := range td.attachments {
				protected[f] = true
			}
			for _, f := range td.pendingFiles {
				protected[f] = true
			}
		}
	}
	if a.live != nil {
		for _, t := range a.live.inbox {
			if t.batch != nil {
				for _, f := range t.batch.files {
					protected[f] = true
				}
			}
		}
	}
	for _, f := range m.items {
		if f.path == "" || filepath.Dir(f.path) != filepath.Clean(m.spool.dir) || !strings.HasPrefix(filepath.Base(f.path), "item-") {
			continue
		}
		if f.thumbSize > 0 {
			if e := os.Remove(f.path + ".png"); e == nil || os.IsNotExist(e) {
				f.thumbSize = 0
			}
		}
		if !f.downloaded || protected[f] || f.thumbSize != 0 {
			continue
		}
		if e := os.Remove(f.path); e != nil && !os.IsNotExist(e) {
			continue
		}
		for key, files := range m.remote {
			for k, asset := range files {
				if asset == f {
					delete(files, k)
				}
			}
			if len(files) == 0 {
				delete(m.remote, key)
			}
		}
		m.forget(f)
	}
	a.TrimImages()
	a.clearOpenCache()
	_ = a.stickers.clearDiskCache()
	var orphans int64
	if a.live != nil {
		orphans = a.pruneOrphanMedia()
	}
	after := a.diskCacheBytes()
	m.cleanup = "已释放 " + sizeLabel((before-after)+orphans)
	if after > 0 {
		m.cleanup += "，部分文件仍在使用或无法清理"
	}
}

func (a *App) diskCacheSettings(c *ui.Context) {
	pal := colors(c)
	m := &a.media
	size := a.diskCacheBytes()
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "可清理附件缓存 "+sizeLabel(size)).FontSize(14).TextColor(pal.ink)
			ui.Spacer(c)
			if m.done != nil || m.rebuilding != nil {
				ui.Text(c, "附件处理中…").FontSize(12).TextColor(pal.muted)
			} else if size > 0 && action(c, "清理附件缓存") {
				a.clearDiskCache()
			}
		})
		hint := "清理磁盘缩略图和下载副本。保留草稿、已发原件和另存文件。"
		if m.cleanup != "" {
			hint = m.cleanup + "。" + hint
		}
		ui.Text(c, hint).FontSize(12).TextColor(pal.muted)
	})
}
