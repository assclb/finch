package desktop

import (
	"cmp"
	"context"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type chatMessageSearcher interface {
	SearchChatMessages(context.Context, protocol.ChatSearchFilter) (protocol.ChatSearchPage, error)
}

type chatCloudSearch struct {
	typeFilter  int // 0=全部 1=文字 2=图片 3=文件 4=富文本
	timeFilter  int // 0=不限 1=近7天 2=近30天 3=近90天
	senderID    string
	senderName  string
	pickSender  bool
	lastSig     string
	due         time.Time
	loading     bool
	errText     string
	hits        []protocol.ChatSearchHit
	nextToken   string
	hasMore     bool
}

func (s *chatCloudSearch) hasFilter() bool {
	return s.typeFilter != 0 || s.timeFilter != 0 || s.senderID != ""
}

func (s *chatCloudSearch) signature(chatID, query string) string {
	return chatID + "|" + strings.TrimSpace(query) + "|" + number(s.typeFilter) + "|" + number(s.timeFilter) + "|" + s.senderID
}

func (s *chatCloudSearch) buildFilter(chatID, query, token string, now time.Time) protocol.ChatSearchFilter {
	f := protocol.ChatSearchFilter{
		ChatID:    chatID,
		Query:     strings.TrimSpace(query),
		SenderID:  s.senderID,
		PageToken: token,
		PageSize:  15,
	}
	switch s.typeFilter {
	case 1:
		f.MessageTypes = []int32{4} // TEXT
	case 2:
		f.MessageTypes = []int32{5} // IMAGE
	case 3:
		f.MessageTypes = []int32{3} // FILE
	case 4:
		f.MessageTypes = []int32{2} // POST
	}
	switch s.timeFilter {
	case 1:
		f.StartTime = now.Add(-7 * 24 * time.Hour).Unix()
		f.EndTime = now.Unix()
	case 2:
		f.StartTime = now.Add(-30 * 24 * time.Hour).Unix()
		f.EndTime = now.Unix()
	case 3:
		f.StartTime = now.Add(-90 * 24 * time.Hour).Unix()
		f.EndTime = now.Unix()
	}
	return f
}

func (a *App) inChatSearchBar(c *ui.Context) {
	pal := colors(c)
	cs := &a.chat.cloudFind
	_, canCloud := a.liveChatSearcher()

	ui.Column(c).Shrink(0).Background(pal.sidebar).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule).Children(func() {
		ui.Row(c).Height(42).Shrink(0).PaddingX(24).AlignItems(ui.Center).Gap(10).Children(func() {
			symbol(c, "magnifyingglass", 13, pal.muted)
			hint := "查找当前会话已加载的消息"
			if canCloud {
				hint = "查找当前会话（支持本地与云端历史）"
			}
			ui.TextInputBase(c.Key("find"), &a.chat.find).Bind(&a.chat.findField).FontSize(14).Grow(1).
				Placeholder(hint).PlaceholderColor(pal.muted).AutoFocus().Label("查找消息")
			if tool(c, "关闭查找", "xmark", false) {
				a.chat.searching = false
				a.chat.find = ""
				a.chat.cloudFind = chatCloudSearch{}
			}
		})

		if !canCloud {
			return
		}

		// Filter strip: message type + time range + sender picker
		chip := func(key, label string, active bool) bool {
			b := ui.ButtonBase(c.Key(key)).Label(label).Height(24).PaddingX(8).Radius(6).Center()
			fg := pal.muted
			if active {
				b.Background(pal.selected)
				fg = pal.blue
			} else if b.Hovered() {
				b.Background(pal.hover)
				fg = pal.ink
			}
			b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(550).TextColor(fg) })
			return b.Clicked()
		}
		ui.Row(c).Padding(0, 24, 8, 24).Gap(5).AlignItems(ui.Center).Wrap().Children(func() {
			for idx, label := range []string{"全部", "文字", "图片", "文件", "富文本"} {
				if chip("cs-t-"+number(idx), label, cs.typeFilter == idx) {
					cs.typeFilter = idx
				}
			}
			ui.Box(c).Width(1).Height(14).Background(pal.rule).MarginX(3)
			for idx, label := range []string{"不限时间", "近7天", "近30天", "近90天"} {
				if chip("cs-d-"+number(idx), label, cs.timeFilter == idx) {
					cs.timeFilter = idx
				}
			}
			if p := a.people[a.active]; p != nil && p.members > 1 {
				ui.Box(c).Width(1).Height(14).Background(pal.rule).MarginX(3)
				senderLabel := "按发件人"
				if cs.senderName != "" {
					senderLabel = "发件人: " + cs.senderName
				}
				sb := ui.ButtonBase(c.Key("cs-sender")).Label(senderLabel).Height(24).PaddingX(8).Radius(6).Center()
				sfg := pal.muted
				if cs.senderID != "" || cs.pickSender {
					sb.Background(pal.selected)
					sfg = pal.blue
				} else if sb.Hovered() {
					sb.Background(pal.hover)
					sfg = pal.ink
				}
				sb.Children(func() { ui.Text(c, senderLabel).FontSize(12).FontWeight(550).TextColor(sfg) })
				if sb.Clicked() {
					cs.pickSender = !cs.pickSender
					if cs.pickSender {
						a.ensureChatRoster(a.active)
					}
				}
				if cs.pickSender {
					open := true
					ui.PopoverBase(c.Key("cs-sender-pop"), sb, &open, func(panel ui.Element) {
						panel.Width(220).MaxHeight(260).Margin(4, 0, 0, 0).Padding(8).Gap(3).Radius(10).
							Background(pal.canvas).Border(1, pal.rule).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16))
						ui.Scroll(c.Key("cs-sender-list")).Grow(1).MinHeight(0).Gap(2).Children(func() {
							rowBtn := func(id, label string) {
								rb := ui.ButtonBase(c.Key("css-"+id)).Label("筛选 " + label).Height(30).Shrink(0).PaddingX(8).Radius(6).Justify(ui.Start).AlignItems(ui.Center)
								if rb.Hovered() {
									rb.Background(pal.hover)
								}
								rb.Children(func() { ui.Text(c, label).FontSize(13).TextColor(pal.ink).MaxLines(1) })
								if rb.Clicked() {
									cs.senderID, cs.senderName = id, ""
									if id != "" {
										cs.senderName = label
									}
									open = false
								}
							}
							rowBtn("", "全部成员")
							for _, who := range a.groupMembers() {
								rowBtn(who.id, who.name)
							}
						})
					})
					if !open {
						cs.pickSender = false
					}
				}
			}
		})

		a.scheduleChatCloudSearch(c)

		// Cloud search results panel (bounded, cleared when closing search)
		if strings.TrimSpace(a.chat.find) != "" || cs.hasFilter() {
			a.chatCloudResults(c, cs)
		}
	})
}

func (a *App) liveChatSearcher() (chatMessageSearcher, bool) {
	if a.live == nil {
		return nil, false
	}
	s, ok := a.live.api.(chatMessageSearcher)
	return s, ok
}

func (a *App) scheduleChatCloudSearch(c *ui.Context) {
	cs := &a.chat.cloudFind
	q := strings.TrimSpace(a.chat.find)
	if q == "" && !cs.hasFilter() {
		cs.lastSig, cs.due, cs.loading, cs.hits, cs.hasMore, cs.nextToken, cs.errText = "", time.Time{}, false, nil, false, "", ""
		return
	}
	sig := cs.signature(a.active, q)
	if sig == cs.lastSig {
		return
	}
	now := c.Now()
	if cs.due.IsZero() {
		delay := 450 * time.Millisecond
		if q == "" {
			delay = 50 * time.Millisecond
		}
		cs.due = now.Add(delay)
		c.After(delay)
		return
	}
	if now.Before(cs.due) {
		c.After(cs.due.Sub(now))
		return
	}
	cs.lastSig = sig
	cs.due = time.Time{}
	a.runChatCloudSearch(sig, "", false)
}

func (a *App) runChatCloudSearch(sig, pageToken string, appendMode bool) {
	src, ok := a.liveChatSearcher()
	if !ok {
		return
	}
	cs := &a.chat.cloudFind
	chatID := a.active
	filter := cs.buildFilter(chatID, a.chat.find, pageToken, time.Now())
	cs.loading, cs.errText = true, ""
	l := a.live
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 12*time.Second)
		defer cancel()
		page, err := src.SearchChatMessages(ctx, filter)
		return func() {
			if a.active != chatID || a.chat.cloudFind.lastSig != sig {
				return
			}
			cs.loading = false
			if err != nil {
				cs.errText = "云端历史搜索失败，请稍后重试"
				return
			}
			if appendMode {
				cs.hits = append(cs.hits, page.Hits...)
			} else {
				cs.hits = page.Hits
			}
			cs.hasMore = page.HasMore && page.NextToken != ""
			cs.nextToken = page.NextToken
		}
	})
}

func (a *App) chatCloudResults(c *ui.Context, cs *chatCloudSearch) {
	pal := colors(c)
	ui.Column(c).Padding(6, 24, 10, 24).Gap(6).Background(pal.canvas).BorderWidth(1, 0, 0, 0).BorderColor(pal.rule).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			title := "云端历史记录"
			if len(cs.hits) > 0 {
				title += "（" + number(len(cs.hits)) + " 条）"
			}
			ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(pal.muted)
			if cs.loading {
				ui.Text(c, "搜索中…").FontSize(12).TextColor(pal.blue)
			}
			if cs.errText != "" {
				ui.Text(c, cs.errText).FontSize(12).TextColor(pal.danger)
			}
		})
		if len(cs.hits) == 0 {
			if !cs.loading && cs.errText == "" && cs.lastSig != "" {
				ui.Text(c, "云端未找到匹配的聊天记录").FontSize(12.5).TextColor(pal.muted)
			}
			return
		}
		ui.Scroll(c.Key("cs-hits")).MaxHeight(210).Gap(3).Children(func() {
			for _, hit := range cs.hits {
				sender := cmp.Or(hit.SenderName, a.members.people[hit.SenderID].Name, "成员")
				snippet := cmp.Or(strings.ReplaceAll(hit.Summary, "\n", " "), "[消息]")
				stamp := ""
				if hit.Created > 0 {
					stamp = time.Unix(hit.Created, 0).Format("01-02 15:04")
				}
				b := ui.ButtonBase(c.Key("cshit-"+hit.MessageID)).Label("定位消息 " + hit.MessageID).Height(44).Shrink(0).
					Padding(5, 8).Radius(7).Justify(ui.Start).AlignItems(ui.Center).Gap(10)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Text(c, sender).FontSize(12.5).FontWeight(600).TextColor(pal.ink).MaxLines(1)
							ui.Spacer(c)
							if stamp != "" {
								ui.Text(c, stamp).FontSize(11.5).TextColor(pal.muted)
							}
						})
						ui.Text(c, snippet).FontSize(12.5).TextColor(pal.muted).MaxLines(1)
					})
				})
				if b.Clicked() {
					a.jumpToCloudHit(hit)
				}
			}
			if cs.hasMore && !cs.loading && action(c, "加载更多云端结果") {
				a.runChatCloudSearch(cs.lastSig, cs.nextToken, true)
			}
		})
	})
}

func (a *App) jumpToCloudHit(hit protocol.ChatSearchHit) {
	chatID := cmp.Or(hit.ChatID, a.active)
	a.jumpToCloudMessage(chatID, hit.MessageID, true)
}

func (a *App) jumpToCloudMessage(chatID, msgID string, clearSearch bool) {
	if chatID == "" || msgID == "" {
		return
	}
	if m, err := a.db.Get(chatID, msgID); err == nil && m.ID != "" {
		if clearSearch {
			a.chat.searching = false
			a.chat.find = ""
			a.chat.cloudFind = chatCloudSearch{}
		}
		a.jumpToMessage(chatID, m.ID)
		return
	}
	if a.live == nil {
		return
	}
	lookup, ok := a.live.api.(messageLookup)
	if !ok {
		return
	}
	l := a.live
	var baseChat protocol.Chat
	hasChat := false
	if t := l.inbox[chatID]; t != nil {
		baseChat = t.chat
		hasChat = true
	}
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 12*time.Second)
		defer cancel()
		m, err := lookup.MessageByID(ctx, msgID)
		if err != nil || m.ID == "" {
			return func() {
				a.problem = "无法加载目标历史消息"
			}
		}
		if m.ChatID == "" {
			m.ChatID = chatID
		}
		if m.Scope == "" {
			m.Scope = "chat"
		}
		if m.Direction == "" {
			m.Direction = "in"
			if m.From == l.account.ID {
				m.Direction = "out"
			}
		}
		if hasChat && m.ChatType == 0 {
			m.ChatType = baseChat.Type
			m.ChatName = baseChat.Name
		}
		if m.ChatType == 0 {
			m.ChatType = im.Group
		}
		// Pull a surrounding 50-message context page around m.Position so the user
		// lands in real conversation context rather than an isolated message.
		var surrounding []im.Message
		if hasChat && !m.ThreadOnly && m.Position >= 0 && baseChat.ID != "" && (baseChat.Position > 0 || baseChat.HasMessages) {
			ctxChat := baseChat
			targetEnd := int32(m.Position) + 15
			if (baseChat.Position > 0 || baseChat.HasMessages) && targetEnd > baseChat.Position {
				targetEnd = baseChat.Position
			}
			ctxChat.Position = targetEnd
			ctxChat.HasMessages = true
			if page, histErr := l.api.History(ctx, ctxChat, ""); histErr == nil && len(page.Messages) > 0 {
				surrounding = page.Messages
			}
		}
		return func() {
			_ = a.retainChat(chatID)
			batch := make([]im.Message, 0, len(surrounding)+1)
			batch = append(batch, surrounding...)
			batch = append(batch, m)
			_, _ = a.syncHistory(batch)
			if clearSearch {
				a.chat.searching = false
				a.chat.find = ""
				a.chat.cloudFind = chatCloudSearch{}
			}
			a.jumpToMessage(chatID, m.ID)
		}
	})
}

func (a *App) jumpToMessage(chatID, msgID string) {
	if a.active != chatID {
		a.choose(chatID)
	}
	a.chat.jump = msgID
	a.chat.focused = msgID
	a.chat.highlightUntil = time.Now().Add(3 * time.Second)
	_ = a.reloadTimeline(false)
}
