package desktop

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type attachmentList struct {
	revision    uint64
	list        ui.ListState
	tab         int // 0=全部附件, 1=图片, 2=文件
	grid        bool
	gridTouched bool
	cloudGen    uint64
	cloudChat   string
	cloudTab    int
	cloudLoaded bool
	cloudBusy   bool
	cloudErr    string
	cloudNext   string
	cloudMore   bool
	cloudItems  []im.Message
}

func (a *App) loadLibrary() {
	a.pane.library.revision = a.db.Revision()
	rows, err := a.db.Attachments(a.active)
	if err != nil {
		a.problem = "无法加载会话附件"
	}
	a.pane.files = rows
}

func (a *App) attachmentTitle(m im.Message) string {
	if m.Attachment.Name != "" {
		return m.Attachment.Name
	}
	if f := a.asset(m); f != nil && f.ref.Name != "" {
		return f.ref.Name
	}
	if m.Attachment.Image {
		if m.Type != im.ImageMessage {
			return "内嵌图片"
		}
		return "图片"
	}
	return "文件"
}

func (a *App) canCloudLibrary() bool {
	if a.live == nil || a.active == "" || isThreadFeedID(a.active) {
		return false
	}
	_, okS := a.live.api.(chatMessageSearcher)
	_, okM := a.live.api.(messageLookup)
	return okS && okM
}

func (a *App) loadCloudLibrary(lib *attachmentList, appendMode bool) {
	if !a.canCloudLibrary() || lib.cloudBusy {
		return
	}
	if !appendMode || lib.cloudChat != a.active || lib.cloudTab != lib.tab {
		lib.cloudGen++
		lib.cloudChat = a.active
		lib.cloudTab = lib.tab
		lib.cloudNext = ""
		lib.cloudMore = false
		lib.cloudItems = nil
		appendMode = false
	}
	gen := lib.cloudGen
	searcher := a.live.api.(chatMessageSearcher)
	lookup := a.live.api.(messageLookup)
	chatID := a.active
	tab := lib.tab
	token := ""
	if appendMode {
		token = lib.cloudNext
	}
	var types []int32
	switch tab {
	case 1:
		types = []int32{im.ImageMessage}
	case 2:
		types = []int32{im.FileMessage}
	default:
		types = []int32{im.ImageMessage, im.FileMessage}
	}
	existing := make(map[string]bool, len(a.pane.files)+len(lib.cloudItems))
	for _, m := range a.pane.files {
		existing[m.ID] = true
	}
	for _, m := range lib.cloudItems {
		existing[m.ID] = true
	}
	lib.cloudBusy = true
	lib.cloudErr = ""
	l := a.live
	pane := a.pane
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 12*time.Second)
		defer cancel()
		page, err := searcher.SearchChatMessages(ctx, protocol.ChatSearchFilter{
			ChatID:       chatID,
			MessageTypes: types,
			PageToken:    token,
			PageSize:     15,
		})
		if err != nil {
			return func() {
				if a.pane != pane || lib.cloudGen != gen {
					return
				}
				lib.cloudBusy = false
				lib.cloudLoaded = true
				lib.cloudErr = "云端附件加载失败"
			}
		}
		// Hydrate hits that are not yet cached locally with bounded 4-way concurrency.
		hits := page.Hits
		hydrated := make([][]im.Message, len(hits))
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for i, hit := range hits {
			if hit.MessageID == "" || existing[hit.MessageID] {
				continue
			}
			wg.Add(1)
			go func(idx int, h protocol.ChatSearchHit) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				m, e := lookup.MessageByID(ctx, h.MessageID)
				if e != nil || m.ID == "" || m.Removed || (m.ChatID != "" && m.ChatID != chatID) {
					return
				}
				if m.ChatID == "" {
					m.ChatID = chatID
				}
				if m.SenderName == "" && h.SenderName != "" {
					m.SenderName = h.SenderName
				}
				if m.Created == 0 {
					m.Created = h.Created
				}
				if m.Attachment != nil {
					hydrated[idx] = append(hydrated[idx], m)
					return
				}
				for _, run := range m.Fragments {
					if run.Photo != nil {
						cp := m
						photo := *run.Photo
						cp.Attachment = &photo
						hydrated[idx] = append(hydrated[idx], cp)
					}
				}
			}(i, hit)
		}
		wg.Wait()
		var fetched []im.Message
		for _, batch := range hydrated {
			fetched = append(fetched, batch...)
		}
		return func() {
			if a.pane != pane || lib.cloudGen != gen {
				return
			}
			lib.cloudBusy = false
			lib.cloudLoaded = true
			lib.cloudMore = page.HasMore && page.NextToken != ""
			lib.cloudNext = page.NextToken
			if !appendMode {
				lib.cloudItems = nil
			}
			seen := make(map[string]bool, len(lib.cloudItems))
			for _, m := range lib.cloudItems {
				seen[m.ID+":"+m.Attachment.Key] = true
			}
			for _, m := range fetched {
				if a.live != nil && a.live.recalled[ref(m)] {
					continue
				}
				k := m.ID + ":" + m.Attachment.Key
				if !seen[k] {
					seen[k] = true
					lib.cloudItems = append(lib.cloudItems, m)
				}
			}
		}
	})
}

func (a *App) mergedLibraryItems(lib *attachmentList) []im.Message {
	if len(lib.cloudItems) == 0 {
		return a.pane.files
	}
	out := make([]im.Message, 0, len(a.pane.files)+len(lib.cloudItems))
	seen := make(map[string]bool, len(a.pane.files)+len(lib.cloudItems))
	for _, m := range a.pane.files {
		if m.Attachment == nil {
			continue
		}
		k := m.ID + ":" + m.Attachment.Key
		if !seen[k] {
			seen[k] = true
			out = append(out, m)
		}
	}
	for _, m := range lib.cloudItems {
		if m.Attachment == nil {
			continue
		}
		k := m.ID + ":" + m.Attachment.Key
		if !seen[k] {
			seen[k] = true
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(x, y im.Message) int {
		if c := cmp.Compare(y.Created, x.Created); c != 0 {
			return c
		}
		return cmp.Compare(y.ID, x.ID)
	})
	return out
}

func (a *App) locateLibraryMessage(m im.Message) {
	if _, err := a.db.Get(m.ChatID, m.ID); err == nil {
		a.selectPanel("")
		a.locate(m)
		return
	}
	a.selectPanel("")
	a.jumpToCloudMessage(m.ChatID, m.ID, false)
}

func (a *App) libraryView(c *ui.Context) {
	pal := colors(c)
	pane := a.pane
	lib := &pane.library
	if lib.revision != a.db.Revision() {
		a.loadLibrary()
	}
	if lib.cloudChat != a.active || lib.cloudTab != lib.tab {
		lib.cloudGen++
		lib.cloudChat = a.active
		lib.cloudTab = lib.tab
		lib.cloudBusy = false
		lib.cloudLoaded = false
		lib.cloudErr = ""
		lib.cloudNext = ""
		lib.cloudMore = false
		lib.cloudItems = nil
	}
	input := ui.TextInputBase(c.Key("files"), &a.pane.query).Label("筛选列表").Placeholder("搜索文件名、发送人或原消息").Padding(10).FontSize(14).Background(pal.sidebar).Radius(8)
	if input.Changed() {
		lib.list = ui.ListState{}
	}
	allItems := a.mergedLibraryItems(lib)
	ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
		for i, label := range []string{"全部附件", "图片", "文件"} {
			b := ui.ButtonBase(c.Key(i)).Label(label).Height(28).PaddingX(12).Radius(7)
			col := pal.muted
			if lib.tab == i {
				b.Background(pal.selected)
				col = pal.blue
			} else if b.Hovered() {
				b.Background(pal.hover)
			}
			b.Children(func() { ui.Text(c, label).FontSize(13).FontWeight(550).TextColor(col) })
			if b.Clicked() && lib.tab != i {
				lib.tab = i
				if i == 1 && !lib.gridTouched {
					lib.grid = true
				}
				lib.list = ui.ListState{}
			}
		}
		if lib.tab == 1 {
			modeLabel, modeIcon := "列表视图", "list.bullet"
			if !lib.grid {
				modeLabel, modeIcon = "宫格视图", "square.grid.2x2"
			}
			if tool(c, modeLabel, modeIcon, lib.grid) {
				lib.grid = !lib.grid
				lib.gridTouched = true
				lib.list = ui.ListState{}
			}
		}
		ui.Spacer(c)
		if lib.cloudBusy {
			ui.Text(c, "加载云端中…").FontSize(12).TextColor(pal.blue)
		} else {
			if a.canCloudLibrary() && !lib.cloudLoaded {
				b := ui.ButtonBase(c.Key("cloud-lib-load")).Label("加载云端历史").Height(26).PaddingX(9).Radius(6).Background(pal.control)
				if b.Hovered() {
					b.Background(pal.controlHover)
				}
				b.Children(func() { ui.Text(c, "云端历史").FontSize(12).FontWeight(550).TextColor(pal.blue) })
				if b.Clicked() {
					a.loadCloudLibrary(lib, false)
				}
			}
			ui.Text(c, "共 "+number(len(allItems))+" 项").FontSize(12).TextColor(pal.muted)
		}
	})
	a.media.download.bar(c, "下载")
	if a.problem != "" {
		ui.Text(c, a.problem).FontSize(13).TextColor(pal.danger)
	}
	if lib.cloudErr != "" {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, lib.cloudErr).FontSize(12).TextColor(pal.danger)
			if action(c, "重试云端加载") {
				a.loadCloudLibrary(lib, false)
			}
		})
	}
	var filtered []im.Message
	query := strings.TrimSpace(a.pane.query)
	for _, m := range allItems {
		if lib.tab == 1 && !m.Attachment.Image || lib.tab == 2 && m.Attachment.Image {
			continue
		}
		if query != "" && !contains(a.attachmentTitle(m)+" "+a.senderName(m)+" "+m.Content, query) {
			continue
		}
		filtered = append(filtered, m)
	}
	if len(filtered) == 0 {
		if lib.cloudBusy {
			ui.Text(c, "正在拉取云端附件…").FontSize(13).TextColor(pal.muted).AlignSelf(ui.Center).MarginY(24)
			return
		}
		ui.Column(c).Center().Gap(10).MarginY(24).Children(func() {
			ui.Text(c, "暂无匹配的附件").FontSize(13).TextColor(pal.muted)
			if a.canCloudLibrary() && !lib.cloudLoaded && action(c, "从云端拉取历史附件") {
				a.loadCloudLibrary(lib, false)
			} else if lib.cloudMore && action(c, "加载更多云端附件") {
				a.loadCloudLibrary(lib, true)
			}
		})
		return
	}
	if lib.tab == 1 && lib.grid {
		cols := max(2, int((a.chat.width-48)/185))
		rowsCount := (len(filtered) + cols - 1) / cols
		ui.List(c.Key("grid"), &lib.list, rowsCount, func(row int) {
			start := row * cols
			end := min(len(filtered), start+cols)
			ui.Row(c.Key(row)).Gap(10).Padding(0, 0, 10, 0).Children(func() {
				for j := start; j < end; j++ {
					a.libraryGridCard(c, filtered[j])
				}
				for j := end - start; j < cols; j++ {
					ui.Box(c).Grow(1).Basis(0)
				}
			})
		}).Grow(1).MinHeight(0).Basis(0)
	} else {
		ui.List(c.Key(lib.tab), &lib.list, len(filtered), func(i int) {
			a.libraryRow(c, filtered[i])
		}).Grow(1).MinHeight(0).Basis(0)
	}
	if lib.cloudMore && !lib.cloudBusy {
		ui.Row(c).Justify(ui.Center).Padding(6, 0, 0).Children(func() {
			if action(c, "加载更多云端附件") {
				a.loadCloudLibrary(lib, true)
			}
		})
	}
}

func (a *App) libraryGridCard(c *ui.Context, m im.Message) {
	pal := colors(c)
	f := a.asset(m)
	ui.Column(c.Key("card-"+m.ID+"-"+m.Attachment.Key)).Grow(1).Basis(0).MinWidth(0).Radius(10).
		Background(pal.sidebar).Border(1, pal.rule).Clip().Children(func() {
		previewLabel := "下载附件 " + m.ID
		if f != nil {
			previewLabel = "查看附件 " + m.ID
		}
		thumb := ui.ButtonBase(c.Key("thumb-"+m.ID)).Label(previewLabel).Height(112).WidthPercent(100).Center().Background(pal.canvas)
		if thumb.Hovered() {
			thumb.Background(pal.hover)
		}
		thumb.Children(func() {
			if f != nil {
				if img := a.media.thumb(f); img != nil {
					ui.Image(c, img).Fill().Fit(ui.Cover)
					return
				}
				symbol(c, "photo", 28, pal.blue)
				return
			}
			ui.Column(c).Center().Gap(4).Children(func() {
				symbol(c, "arrow.down.circle", 24, pal.blue)
				ui.Text(c, "点击下载").FontSize(11).TextColor(pal.muted)
			})
		})
		if thumb.Clicked() {
			if f != nil {
				a.showAsset(f)
			} else if a.live != nil {
				if source, ok := a.live.api.(mediaSource); ok {
					a.download(source, m)
				}
			}
		}
		ui.Row(c).Padding(6, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, a.attachmentTitle(m)).FontSize(12).FontWeight(550).TextColor(pal.ink).MaxLines(1)
				ui.Text(c, a.senderName(m)+" · "+a.stamp(m.Created)).FontSize(11).TextColor(pal.muted).MaxLines(1)
			})
			if tool(c, "查看来源 "+m.ID, "arrow.turn.up.left", false) {
				a.locateLibraryMessage(m)
				return
			}
			if f != nil && tool(c, "保存附件 "+m.ID, "square.and.arrow.down", false) {
				a.saveAsset(f)
			}
		})
	})
}

func (a *App) libraryRow(c *ui.Context, m im.Message) {
	pal := colors(c)
	f := a.asset(m)
	size := m.Attachment.Size
	icon := "doc.text"
	if m.Attachment.Image {
		icon = "photo"
	}
	if f != nil {
		size = f.ref.Size
	}
	info := a.senderName(m) + "  ·  " + a.stamp(m.Created)
	if size > 0 {
		info += "  ·  " + sizeLabel(size)
	}
	ui.Row(c).Height(68).Gap(6).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule).Children(func() {
		file := ui.ButtonBase(c).Label("查看来源 " + m.ID).Tooltip("定位原消息").Height(58).Grow(1).MinWidth(0).PaddingX(6).Radius(8).AlignItems(ui.Center).Gap(12).Justify(ui.Start)
		if file.Hovered() {
			file.Background(pal.hover)
		}
		file.Children(func() {
			ui.Box(c).Size(44, 44).Radius(8).Clip().Background(pal.sidebar).Center().Shrink(0).Children(func() {
				if f != nil && f.ref.Image {
					if img := a.media.thumb(f); img != nil {
						ui.Image(c, img).Fill().Fit(ui.Cover)
						return
					}
				}
				symbol(c, icon, 21, pal.blue)
			})
			ui.Column(c).MinWidth(0).Gap(5).Grow(1).Children(func() {
				ui.Text(c, a.attachmentTitle(m)).MaxLines(1).FontSize(14).FontWeight(550).TextColor(pal.ink)
				ui.Text(c, info).MaxLines(1).FontSize(12).TextColor(pal.muted)
			})
		})
		if file.Clicked() {
			a.locateLibraryMessage(m)
			return
		}
		if f != nil {
			if tool(c, "查看附件 "+m.ID, "eye", false) {
				a.showAsset(f)
			}
			if tool(c, "保存附件 "+m.ID, "square.and.arrow.down", false) {
				a.saveAsset(f)
			}
		} else if a.live != nil {
			if source, ok := a.live.api.(mediaSource); ok && tool(c, "下载附件 "+m.ID, "arrow.down.circle", false) {
				a.download(source, m)
			}
		}
	})
}
