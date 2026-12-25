package desktop

import (
	"strings"

	"finch/internal/im"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

type globalSearch struct {
	filters                  storage.Filters
	showFilters              bool
	term                     string
	tab                      int
	cursor                   int
	rev                      uint64
	loaded                   bool
	err                      error
	page                     storage.SearchPage
	cursors                  []*storage.Cursor
	selectedChat, selectedID string
	remote                   remoteSearchState
}

func (a *App) searchPanel(c *ui.Context, submitted bool) {
	pal := colors(c)
	q := &a.sidebar.lookup
	term := strings.TrimSpace(a.sidebar.query)
	rev := a.db.Revision()
	if term != q.term || rev != q.rev {
		remote := q.remote
		if term != q.term {
			remote = remoteSearchState{gen: remote.gen + 1}
		}
		*q = globalSearch{term: term, tab: q.tab, rev: rev, filters: q.filters, showFilters: q.showFilters, remote: remote}
	}
	ui.Row(c).Height(46).Shrink(0).PaddingX(10).Gap(2).AlignItems(ui.Center).Children(func() {
		for i, label := range []string{"综合", "消息", "文件", "图片"} {
			b := ui.ButtonBase(c.Key(label)).Height(27).Grow(1).Center().Label(label).Radius(6).Selected(i == q.tab)
			color := pal.muted
			if b.Hovered() {
				b.Background(pal.hover)
			}
			if q.tab == i {
				color = pal.controlText
				b.Background(pal.selected)
			}
			b.Children(func() { ui.Text(c, label).FontSize(13).FontWeight(550).TextColor(color) })
			if b.Clicked() && i != q.tab {
				*q = globalSearch{term: term, tab: i, rev: rev, filters: q.filters, showFilters: q.showFilters, remote: q.remote}
			}
		}
		if tool(c, "筛选记录", "line.3.horizontal.decrease.circle", q.showFilters) {
			q.showFilters = !q.showFilters
			if !q.showFilters {
				q.filters = storage.Filters{}
				q.loaded = false
				q.cursors = nil
			}
		}
	})
	if q.showFilters {
		old := q.filters
		ui.Column(c).Padding(0, 14, 8).Gap(5).Children(func() {
			for _, field := range []struct {
				title string
				v     *string
			}{{"会话名称", &q.filters.Chat}, {"发件人", &q.filters.Sender}, {"日期 YYYY-MM-DD", &q.filters.Date}} {
				ui.TextInputBase(c.Key(field.title), field.v).Label(field.title).Placeholder(field.title).Padding(6, 9).Radius(6).FontSize(13).Background(pal.search)
			}
		})
		if old != q.filters {
			q.loaded = false
			q.cursors = nil
		}
	}
	if !q.loaded {
		var edge *storage.Cursor
		if n := len(q.cursors); n > 0 {
			edge = q.cursors[n-1]
		}
		kind := [...]int{0, 0, im.FileMessage, im.ImageMessage}[q.tab]
		q.page, q.err = a.db.SearchFiltered(term, kind, edge, 20, q.filters)
		q.loaded = true
	}
	var chats []storage.ChatSummary
	var contacts []colleague
	if q.tab == 0 && len(q.cursors) == 0 && !q.showFilters {
		for _, row := range a.chats {
			p := a.people[row.ID]
			if contains(p.name, term) || contains(p.draft, term) {
				chats = append(chats, row)
			}
		}
	}
	if a.live == nil && q.tab == 0 && len(q.cursors) == 0 && !q.showFilters {
		for _, who := range directory {
			if who.matches(term) && who.chat != "notes" {
				contacts = append(contacts, who)
			}
		}
	}
	a.scheduleRemoteSearch(c, term, submitted)
	visibleContacts := contacts[:min(len(contacts), 4)]
	var visibleHits []storage.Hit
	for _, hit := range q.page.Hits {
		if a.people[hit.ChatID] != nil {
			visibleHits = append(visibleHits, hit)
		}
	}
	remotePeople, remoteGroups, remoteMsgs := a.partitionRemoteResults()
	totalResults := len(chats) + len(visibleContacts) + len(visibleHits) + len(remotePeople) + len(remoteGroups) + len(remoteMsgs)
	if totalResults == 0 {
		q.cursor = 0
	} else {
		if q.cursor < 0 {
			q.cursor = totalResults - 1
		} else if q.cursor >= totalResults {
			q.cursor = 0
		}
	}
	if submitted && totalResults > 0 {
		idx := q.cursor
		switch {
		case idx < len(chats):
			a.choose(chats[idx].ID)
			a.input.composer.Focus(c)
		case idx < len(chats)+len(visibleContacts):
			a.startDirect(visibleContacts[idx-len(chats)])
		case idx < len(chats)+len(visibleContacts)+len(visibleHits):
			a.openHit(visibleHits[idx-len(chats)-len(visibleContacts)])
		default:
			ridx := idx - len(chats) - len(visibleContacts) - len(visibleHits)
			switch {
			case ridx < len(remotePeople):
				a.openRemoteResult(remotePeople[ridx])
			case ridx < len(remotePeople)+len(remoteGroups):
				a.openRemoteResult(remoteGroups[ridx-len(remotePeople)])
			default:
				a.openRemoteResult(remoteMsgs[ridx-len(remotePeople)-len(remoteGroups)])
			}
		}
	}
	cursorOffset := 0
	ui.Scroll(c.Key(struct {
		Term      string
		Tab, Page int
	}{term, q.tab, len(q.cursors)})).Grow(1).MinHeight(0).Padding(0, 8, 10).Gap(2).Children(func() {
		if len(chats) > 0 {
			searchHeader(c, "会话")
			for _, row := range chats {
				if cursorOffset == q.cursor && totalResults > 0 {
					ui.Box(c.Key("sel-chat-"+row.ID)).Radius(9).Background(pal.selected).Children(func() {
						a.chatRow(c.Key(row.ID), row)
					})
				} else {
					a.chatRow(c.Key(row.ID), row)
				}
				cursorOffset++
			}
		}
		if len(contacts) > 0 {
			searchHeader(c, "联系人")
			for _, who := range visibleContacts {
				if cursorOffset == q.cursor && totalResults > 0 {
					ui.Box(c.Key("sel-who-"+who.id)).Radius(8).Background(pal.selected).Children(func() {
						a.personRow(c, who, false)
					})
				} else {
					a.personRow(c, who, false)
				}
				cursorOffset++
			}
			if len(contacts) > 4 && action(c, "查看全部 "+number(len(contacts))+" 位联系人") {
				a.selectPanel("通讯录")
				a.pane.query = term
			}
		}
		switch {
		case q.err != nil && q.filters.Date != "":
			searchHeader(c, "请填写有效日期，如 2026-12-12")
		case q.err != nil:
			searchHeader(c, "本地搜索失败")
		case len(visibleHits) > 0:
			searchHeader(c, "本地聊天记录")
			for _, hit := range visibleHits {
				a.hitRow(c.Key(messageRef{hit.ChatID, hit.ID}), hit, cursorOffset == q.cursor && totalResults > 0)
				cursorOffset++
			}
		case len(chats) == 0 && len(contacts) == 0 && !q.remote.loading && len(q.remote.items) == 0:
			searchHeader(c, "没有找到匹配的本地记录")
		}
		a.renderRemoteSearch(c, term, cursorOffset, q.cursor)
	})
	if len(q.cursors) > 0 || q.page.Older != nil {
		ui.Row(c).Height(38).Shrink(0).Center().Gap(12).Children(func() {
			if len(q.cursors) > 0 && tool(c, "上一页结果", "chevron.left", false) {
				q.cursors = q.cursors[:len(q.cursors)-1]
				q.loaded = false
			}
			ui.Text(c, "第 "+number(len(q.cursors)+1)+" 页").TextColor(pal.muted).FontSize(12)
			if q.page.Older != nil && tool(c, "下一页结果", "chevron.right", false) {
				q.cursors = append(q.cursors, q.page.Older)
				q.loaded = false
			}
		})
	}
}

func searchHeader(c *ui.Context, label string) {
	pal := colors(c)
	ui.Text(c, label).FontSize(12).FontWeight(550).TextColor(pal.muted).Margin(6, 10, 4)
}

func (a *App) openHit(hit storage.Hit) {
	if a.people[hit.ChatID] == nil {
		return
	}
	if err := a.open(hit.ChatID); err != nil {
		a.problem = "未找到本地消息"
		return
	}
	a.chat.jump = hit.ID
	a.sidebar.lookup.selectedChat, a.sidebar.lookup.selectedID = hit.ChatID, hit.ID
}

func (a *App) hitRow(c *ui.Context, h storage.Hit, focused bool) {
	pal := colors(c)
	p := a.people[h.ChatID]
	name := p.name
	if p.members > 1 && h.Sender != "" {
		name += " · " + h.Sender
	}
	preview := strings.Join(strings.Fields(h.Preview), " ")
	b := ui.ButtonBase(c).Height(66).Shrink(0).Radius(8).Padding(0, 10).Label("定位 " + name + " " + preview)
	if focused || (a.sidebar.lookup.selectedChat == h.ChatID && a.sidebar.lookup.selectedID == h.ID && a.active == h.ChatID) {
		b.Background(pal.selected)
	} else if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).Gap(10).Children(func() {
			a.chatAvatar(c, h.ChatID, 33, b.InViewMargin(68))
			ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, name).MinWidth(0).Grow(1).MaxLines(1).FontSize(13).FontWeight(600).TextColor(pal.ink)
					ui.Text(c, a.stamp(h.Created)).FontSize(11).TextColor(pal.muted).Shrink(0)
				})
				ui.RichText(c, marked(preview, a.sidebar.lookup.term, pal.blue)...).FontSize(12.5).TextColor(pal.muted).MaxLines(1)
			})
		})
	})
	if b.Clicked() {
		a.openHit(h)
	}
}

func marked(s, term string, highlight ui.Color) []ui.Span {
	before, after, ok := strings.Cut(s, term)
	if !ok {
		return []ui.Span{{Text: s}}
	}
	return []ui.Span{{Text: before}, {Text: term, Color: highlight, Weight: 650}, {Text: after}}
}
