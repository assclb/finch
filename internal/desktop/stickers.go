package desktop

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type stickerSource interface {
	Stickers(context.Context) ([]protocol.Sticker, error)
	draftSender
}

type stickerLibrary struct {
	remote                  []protocol.Sticker
	recent                  []string
	recentEmoji             []string
	cacheDir                string
	cachedAt                time.Time
	syncedAt                time.Time
	retryAfter              time.Time
	loaded, loading, failed bool
	lastTab                 string
	local                   []*localAsset
	shelf                   spool
	previews                thumbnails
	motion                  stickerMotion
	list                    ui.ListState
	emojiList               ui.ListState
	hoverKey                string
	hoverSince              time.Time
	hoverBounds             ui.Rect
}

func (a *App) loadStickers() {
	s := &a.stickers
	if s.loading {
		return
	}
	if !s.retryAfter.IsZero() && time.Now().Before(s.retryAfter) {
		return
	}
	if s.loaded && (s.syncedAt.IsZero() && a.live == nil || !s.syncedAt.IsZero() && time.Since(s.syncedAt) < stickerSyncInterval) {
		return
	}
	s.loaded = true
	if a.live == nil {
		return
	}
	src, ok := a.live.api.(stickerSource)
	if !ok {
		return
	}
	if s.previews.maxConcurrent <= 0 {
		s.previews.maxConcurrent = 6
	}
	if s.previews.limit <= 0 {
		s.previews.limit = stickerThumbMemLimit
	}
	s.loading = true
	l := a.live
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		list, err := src.Stickers(ctx)
		return func() {
			s.loading = false
			s.failed = err != nil
			if err == nil {
				s.retryAfter = time.Time{}
				s.remote = list
				s.syncedAt = time.Now()
				s.cachedAt = s.syncedAt
				s.saveIndex()
			} else {
				s.retryAfter = time.Now().Add(15 * time.Second)
			}
		}
	})
}

func (a *App) sendSticker(item protocol.Sticker) {
	id := a.active
	if a.live == nil || !a.live.canSend(id) || item.Key == "" {
		return
	}
	if _, ok := a.live.api.(stickerSource); !ok {
		return
	}
	t := a.live.inbox[id]
	if t.sending {
		return
	}
	t.sending, t.warning = true, ""
	a.stickers.rememberRecent("cloud-" + item.Key)
	a.stickers.hoverKey = ""
	a.input.dismissPicker()
	a.input.stickerKey = ""
	a.dispatch(t, &t.stickerAttempt, protocol.Draft{Sticker: item}, nil, func(result sendResult) {
		t.sending, t.warning = false, result.failure
		if result.failure != "" || id != a.active {
			return
		}
		if result.cacheErr != nil || a.reloadTimeline(false) != nil {
			t.warning = "表情包已发送，请刷新查看"
		}
	})
}

func (a *App) sendLocalSticker(file *localAsset) {
	if file == nil {
		return
	}
	a.stickers.rememberRecent("local-" + file.ref.Key)
	a.stickers.hoverKey = ""
	a.input.dismissPicker()
	a.input.stickerKey = ""
	if a.live == nil {
		a.attach([]string{file.path}, nil, false)
		return
	}
	id := a.active
	if !a.live.canSend(id) {
		return
	}
	if _, ok := a.live.api.(mediaSender); !ok {
		return
	}
	t := a.live.inbox[id]
	if t == nil || t.sending {
		return
	}
	copySrc := *file
	budget := maxSessionBytes - a.media.used
	if budget <= 0 {
		t.warning = errLimit.Error()
		return
	}
	t.sending, t.warning = true, ""
	l := a.live
	l.job(func() func() {
		in, err := copySrc.open()
		var snap *localAsset
		if err == nil {
			defer in.Close()
			snap, err = a.media.spool.snapshot(cmp.Or(copySrc.ref.Name, "表情包.png"), in, false, budget)
		}
		return func() {
			if err != nil || snap == nil {
				t.sending = false
				t.warning = "表情包读取失败，请重试"
				return
			}
			a.media.add(snap)
			a.dispatch(t, &t.stickerAttempt, protocol.Draft{Attachment: &snap.ref}, snap, func(result sendResult) {
				t.sending, t.warning = false, result.failure
				if result.failure != "" {
					a.media.remove(snap.ref.Key)
					return
				}
				if id != a.active {
					return
				}
				if result.cacheErr != nil || a.reloadTimeline(false) != nil {
					t.warning = "表情包已发送，请刷新查看"
				}
			})
		}
	})
}

// Reuse downloaded images. Only offer items the user can identify.
func (a *App) availableStickers() ([]protocol.Sticker, map[string]*localAsset) {
	if len(a.stickers.remote) == 0 {
		return nil, nil
	}
	cached := map[string]*localAsset{}
	for _, files := range a.media.remote {
		for key, f := range files {
			if f.ref.Image {
				cached[key] = f
			}
		}
	}
	var list []protocol.Sticker
	for _, s := range a.stickers.remote {
		if s.Title != "" || publicAvatar(s.Thumbnail) || cached[s.Key] != nil {
			list = append(list, s)
		}
	}
	return list, cached
}

type stickerEntry struct {
	key      string
	name     string
	section  string
	file     *localAsset
	item     protocol.Sticker
	isRecent bool
}

type stickerGridRow struct {
	header string
	items  []stickerEntry
}

func (a *App) buildStickerRows(cols int, remote []protocol.Sticker, query string) []stickerGridRow {
	s := &a.stickers
	query = strings.TrimSpace(query)
	matches := func(name string, f *localAsset) bool {
		if query == "" {
			return true
		}
		if f != nil && contains(f.ref.Name, query) {
			return true
		}
		return contains(name, query)
	}
	localByKey := make(map[string]*localAsset, len(s.local))
	localEntries := make([]stickerEntry, 0, len(s.local))
	for i, f := range s.local {
		k := "local-" + f.ref.Key
		localByKey[k] = f
		name := "本机表情 " + number(i+1)
		if !matches(name, f) {
			continue
		}
		localEntries = append(localEntries, stickerEntry{
			key:     k,
			name:    name,
			section: "local",
			file:    f,
		})
	}
	cloudByKey := make(map[string]stickerEntry, len(remote))
	cloudEntries := make([]stickerEntry, 0, len(remote))
	for i, item := range remote {
		k := "cloud-" + item.Key
		name := cmp.Or(item.Title, "飞书表情 "+number(i+1))
		e := stickerEntry{
			key:     k,
			name:    name,
			section: "cloud",
			item:    item,
		}
		cloudByKey[k] = e
		if !matches(name, nil) {
			continue
		}
		cloudEntries = append(cloudEntries, e)
	}
	var recentEntries []stickerEntry
	if query == "" {
		for _, k := range s.recent {
			if f := localByKey[k]; f != nil {
				recentEntries = append(recentEntries, stickerEntry{
					key:      k,
					name:     "最近表情",
					section:  "recent",
					file:     f,
					isRecent: true,
				})
			} else if e, ok := cloudByKey[k]; ok {
				e.section = "recent"
				e.isRecent = true
				recentEntries = append(recentEntries, e)
			}
		}
	}

	sectionCount := 0
	if len(recentEntries) > 0 {
		sectionCount++
	}
	if len(localEntries) > 0 {
		sectionCount++
	}
	if len(cloudEntries) > 0 {
		sectionCount++
	}

	var rows []stickerGridRow
	appendSection := func(title string, entries []stickerEntry) {
		if len(entries) == 0 {
			return
		}
		if sectionCount > 1 {
			rows = append(rows, stickerGridRow{header: title})
		}
		for i := 0; i < len(entries); i += cols {
			end := min(len(entries), i+cols)
			rows = append(rows, stickerGridRow{items: entries[i:end]})
		}
	}
	appendSection("最近使用", recentEntries)
	appendSection("本机表情", localEntries)
	appendSection("飞书收藏", cloudEntries)
	return rows
}

func (a *App) stickerPicker(c *ui.Context) {
	a.loadStickers()
	pal := colors(c)
	s := &a.stickers
	avail := max(float32(280), a.chat.width-70)
	cols := max(4, int((avail+4)/76))
	gap := float32(4)
	if cols > 1 {
		gap = min(float32(14), max(float32(4), (avail-float32(cols)*72)/float32(cols-1)))
	}
	remote, cached := a.availableStickers()
	query := strings.TrimSpace(a.input.pickerQuery)
	rows := a.buildStickerRows(cols, remote, query)
	count := len(s.local) + len(remote)

	if count == 0 || len(rows) == 0 {
		label := "添加常用图片或 GIF，保存到本机表情包"
		if query != "" && count > 0 {
			label = "没有匹配的表情包"
		} else if s.loading {
			label = "正在读取飞书表情包…"
		} else if len(s.remote) > 0 {
			label = "当前站点没有提供收藏图片地址"
		} else if s.failed {
			label = "暂时无法读取飞书表情包，可使用本机图片"
		}
		ui.Column(c).Grow(1).MinHeight(0).Center().Children(func() {
			ui.Text(c, label).FontSize(13).TextColor(pal.muted).Margin(8)
		})
	} else {
		var (
			hovered      bool
			hoverEntry   stickerEntry
			hoverImg     *ui.Bitmap
			hoverBounds  ui.Rect
		)
		s.list.Key = func(i int) any {
			r := rows[i]
			if r.header != "" {
				return "hdr-" + r.header
			}
			if len(r.items) > 0 {
				return "row-" + r.items[0].section + "-" + r.items[0].key
			}
			return i
		}
		ui.List(c.Key("sticker-grid"), &s.list, len(rows), func(i int) {
			r := rows[i]
			if r.header != "" {
				ui.Text(c, r.header).FontSize(11.5).FontWeight(550).TextColor(pal.muted).Padding(4, 2, 2, 4)
				return
			}
			ui.Row(c).Gap(gap).Padding(2, 0).Children(func() {
				for _, entry := range r.items {
					var img *ui.Bitmap
					if entry.file != nil {
						img = a.media.thumb(entry.file)
					} else if f := cached[entry.item.Key]; f != nil {
						img = a.media.thumb(f)
					} else {
						img = s.previews.get(a.live, entry.item.Thumbnail, true)
					}
					ready := entry.file != nil || img != nil || entry.item.Title != ""
					canSendNow := entry.file != nil || (a.live != nil && a.live.canSend(a.active) && !a.live.inbox[a.active].sending)
					tileKey := entry.section + "-" + entry.key
					b := ui.ButtonBase(c.Key(tileKey)).Disabled(!ready).Label(entry.name).Tooltip(entry.name).Size(72, 72).Radius(8).Center().Clip().KeepFocus()
					if b.Hovered() {
						b.Background(pal.hover)
						if ready {
							hovered = true
							hoverEntry = entry
							hoverImg = img
							hoverBounds = b.Bounds()
						}
					}
					b.ContextMenu(func(menu *ui.Menu) {
						if entry.file != nil {
							if menu.Item("直接发送").Chosen() {
								a.sendLocalSticker(entry.file)
							}
							if a.canAttach() && menu.Item("加入草稿").Chosen() {
								a.attach([]string{entry.file.path}, nil, false)
								a.input.dismissPicker()
							}
							if menu.Item("移除本机表情").Chosen() {
								a.removeSticker(entry.file)
							}
						} else {
							if canSendNow && menu.Item("发送表情包").Chosen() {
								a.sendSticker(entry.item)
							}
							if entry.isRecent && menu.Item("从最近使用移除").Chosen() {
								s.recent = slices.DeleteFunc(s.recent, func(v string) bool { return v == entry.key })
								s.saveIndex()
							}
						}
					})
					b.Children(func() {
						if img != nil {
							ui.Image(c, img).Size(64, 64).Fit(ui.Contain)
						} else {
							text := entry.name
							if entry.file == nil && entry.item.Title == "" {
								text = "加载中…"
								if v := s.previews.entries[entry.item.Thumbnail]; v != nil && !v.pending && !v.retry.IsZero() {
									text = "加载失败"
								}
							}
							ui.Text(c, text).MaxWidth(66).MaxLines(2).FontSize(11).TextColor(pal.muted)
						}
					})
					if ready && canSendNow && b.Clicked() {
						if entry.file != nil {
							a.sendLocalSticker(entry.file)
						} else {
							a.sendSticker(entry.item)
						}
					}
				}
			})
		}).Grow(1).MinHeight(0).Basis(0)

		if hovered {
			if s.hoverKey != hoverEntry.key {
				s.hoverKey = hoverEntry.key
				s.hoverSince = c.Now()
			}
			s.hoverBounds = hoverBounds
			elapsed := c.Now().Sub(s.hoverSince)
			const hoverDelay = 220 * time.Millisecond
			if elapsed < hoverDelay {
				c.After(hoverDelay - elapsed)
			} else if !a.hidden && hoverBounds.W > 0 {
				a.renderStickerHoverPreview(c, hoverEntry, hoverImg, cached[hoverEntry.item.Key], hoverBounds)
			}
		} else {
			s.hoverKey = ""
		}
	}

	ui.Row(c).Height(28).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
		if a.canAttach() && tool(c, "添加本机表情", "plus", false) {
			a.addSticker(nil)
		}
		if a.live != nil && !s.loading && tool(c, "刷新表情包", "arrow.clockwise", false) {
			s.loaded = false
			s.syncedAt = time.Time{}
			for _, v := range s.previews.entries {
				v.retry = time.Time{}
			}
			s.hoverKey = ""
		}
		if len(remote) > 0 || s.failed && count > 0 {
			label := "飞书收藏 " + number(len(remote))
			if s.failed {
				label = "刷新失败"
			} else if s.loading {
				label = "正在同步…"
			}
			ui.Text(c, label).FontSize(12).TextColor(pal.muted)
		}
		ui.Spacer(c)
		if count > 0 {
			ui.Text(c, "单击发送 · 悬停预览").FontSize(11.5).TextColor(pal.muted)
		}
	})
}

func (a *App) renderStickerHoverPreview(c *ui.Context, entry stickerEntry, img *ui.Bitmap, cachedAsset *localAsset, anchor ui.Rect) {
	pal := colors(c)
	s := &a.stickers
	winW, winH := c.Size()
	const boxSize = float32(136)
	x := anchor.X + (anchor.W-boxSize)/2
	y := anchor.Y - boxSize - 8
	if x < 12 {
		x = 12
	}
	if x+boxSize > winW-12 {
		x = max(12, winW-boxSize-12)
	}
	if y < 12 {
		y = min(winH-boxSize-12, anchor.Y+anchor.H+8)
	}
	src := entry.file
	if src == nil {
		src = cachedAsset
	}
	player := s.motion.preview(c, entry.key, src, entry.item.Original, s.rawDir(), s.previews.client)
	ui.Overlay(c, func() {
		ui.Column(c.Key("sticker-hover-preview")).Absolute().Left(x).Top(y).Size(boxSize, boxSize).
			Center().Padding(8).Radius(12).Background(pal.canvas).Border(1, pal.rule).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .18)).Children(func() {
			if player != nil {
				ui.Video(c, player).Size(118, 118).Fit(ui.Contain)
			} else if img != nil {
				ui.Image(c, img).Size(118, 118).Fit(ui.Contain)
			} else {
				ui.Text(c, entry.name).FontSize(12).TextColor(pal.muted).MaxLines(2)
			}
		})
	})
}
