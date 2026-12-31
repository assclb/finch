package desktop

import (
	"strconv"
	"strings"

	"finch/internal/im"
	"finch/internal/im/storage"

	"github.com/egoist/mygo/ui"
)

// Only scan the visible prefix, even for multi-megabyte pasted messages.
func previewText(text string) string {
	// Older cached replies can still contain the wire tags. Decode before truncation.
	if strings.Contains(text[:min(len(text), 480)], "<at ") {
		text = im.MentionText(text)
	}
	if len(text) > 120 {
		n := 0
		for i := range text {
			if n == 120 {
				return text[:i] + "…"
			}
			n++
		}
	}
	return text
}

func sidebarMessage(m im.Message) im.Message {
	m.Content = previewText(m.Content)
	m.Record, m.Buttons, m.Attachment, m.Card, m.Share = nil, nil, nil, nil, nil
	runs := m.Fragments
	m.Fragments = nil
	for _, r := range runs {
		if r.Start >= len(m.Content) {
			break
		}
		if (r.Emotion != "" || (m.Type == im.SystemMessage && r.MentionID != "")) && r.End <= len(m.Content) {
			m.Fragments = append(m.Fragments, r)
		}
	}
	return m
}

func number(n int) string { return strconv.Itoa(n) }

func (a *App) side(c *ui.Context, width float32) {
	pal := colors(c)
	ui.Column(c).Width(width).Shrink(0).Background(pal.sidebar).Children(func() {
		// Reserve the left side for the native macOS window controls.
		ui.Row(c).Height(52).Shrink(0).PaddingStart(76).AlignItems(ui.Center).Gap(6).DragWindow().Children(func() {
			ui.Spacer(c)
			ui.Image(c, appMark).Size(21, 21).Shrink(0).Label(AppName)
			ui.Text(c, AppName).FontWeight(700).FontSize(16)
			ui.Spacer(c)
			if a.canManageGroups() && tool(c, "新建群聊", "plus.bubble", a.pane.name == "新建群聊") {
				a.selectPanel("新建群聊")
			}
			if tool(c, "我的收藏", "bookmark", a.pane.name == "我的收藏") {
				a.selectPanel("我的收藏")
			}
			if tool(c, "偏好设置", "gearshape", a.pane.name == "偏好设置") {
				a.selectPanel("偏好设置")
			}
		})
		submitted := false
		ui.Row(c).MarginX(14).Height(34).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Height(34).MinWidth(0).Grow(1).PaddingX(10).Gap(7).AlignItems(ui.Center).Background(pal.search).Radius(8).Border(1, pal.rule).Children(func() {
				symbol(c, "magnifyingglass", 14, pal.muted)
				hint := "搜人、会话、消息"
				if a.live != nil {
					hint = "搜人、群聊或消息"
				}
				input := ui.TextInputBase(c.Key("search"), &a.sidebar.query).Bind(&a.sidebar.searchField).MinWidth(0).Grow(1).FontSize(13).Label("搜索会话").Placeholder(hint).PlaceholderColor(pal.muted)
				input.OnTextKey(func(k ui.TextKey) bool {
					if strings.TrimSpace(a.sidebar.query) == "" {
						return false
					}
					switch k.Key {
					case ui.KeyUp:
						a.sidebar.lookup.cursor--
						c.Invalidate()
						return true
					case ui.KeyDown:
						a.sidebar.lookup.cursor++
						c.Invalidate()
						return true
					}
					return false
				})
				if a.sidebar.query != "" {
					if tool(c, "清除搜索", "xmark.circle.fill", false) {
						a.sidebar.query = ""
					}
				} else {
					ui.Text(c, "⌘ K").FontSize(11).TextColor(pal.muted)
				}
				submitted = input.Submitted()
			})
			if a.live != nil {
				toolButton(c, "会话列表操作", "ellipsis.circle", false).Menu(a.inboxMenu)
			} else if tool(c, "通讯录", "person.crop.circle.badge.plus", a.pane.name == "通讯录") {
				a.selectPanel("通讯录")
			}
		})
		if !a.drafts.retry.IsZero() {
			ui.Text(c, "草稿保存失败，正在重试").FontSize(12).TextColor(pal.danger).MarginX(15).MarginY(3)
		}
		if strings.TrimSpace(a.sidebar.query) != "" {
			a.searchPanel(c, submitted)
		} else {
			gen := a.sidebar.lookup.remote.gen
			if a.sidebar.lookup.term != "" || a.sidebar.lookup.remote.loading || len(a.sidebar.lookup.remote.items) > 0 {
				gen++
			}
			a.sidebar.lookup = globalSearch{remote: remoteSearchState{gen: gen}}
			a.conversations(c, width)
		}
		if a.botReplyGate {
			ui.Row(c).Height(32).Shrink(0).PaddingX(16).Gap(7).AlignItems(ui.Center).Background(pal.selected).BorderWidth(1, 0, 0, 0).BorderColor(pal.rule).Children(func() {
				ui.Box(c).Size(7, 7).Radius(4).Shrink(0).Background(ui.Hex("#2fa866"))
				ui.Text(c, "AI 值守已开启").FontSize(12).FontWeight(600).TextColor(pal.ink).MinWidth(0).MaxLines(1)
				ui.Spacer(c)
				closeBtn := ui.ButtonBase(c.Key("bot-gate-off")).Label("关闭 AI 值守").Height(22).PaddingX(8).Radius(5).Shrink(0)
				if closeBtn.Hovered() {
					closeBtn.Background(pal.hover)
				}
				closeBtn.Children(func() {
					ui.Text(c, "关闭").FontSize(11.5).FontWeight(550).TextColor(pal.blue)
				})
				if closeBtn.Clicked() {
					a.SetBotReplyGate(false)
				}
			})
		}
		ui.Row(c).Height(52).Shrink(0).PaddingX(18).Gap(10).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.rule).Children(func() {
			if l := a.live; l != nil {
				name := l.account.Name
				if name == "" {
					name = "我"
				}
				a.clickableSelfAvatar(c, "sidebar-self", 28)
				ui.Text(c, name).FontSize(13).FontWeight(550).MaxLines(1).MinWidth(0)
				ui.Spacer(c)
				status := "飞书 · 只读"
				if l.canSend(a.active) {
					status = "飞书 · 在线"
				}
				if l.streaming && !l.online {
					status = "飞书 · 重连中"
				}
				if l.problem != "" {
					status = "连接异常"
				}
				if l.listing {
					status = "连接中…"
				}
				ui.Text(c, status).Shrink(0).MaxLines(1).FontSize(12).TextColor(pal.muted).Tooltip(l.problem)
				if l.writeBlocked && a.OpenLogin != nil {
					if tool(c, "重新登录", "person.crop.circle.badge.exclamationmark", false) {
						a.OpenLogin()
					}
				}
				if tool(c, "刷新会话", "arrow.clockwise", false) {
					a.list("")
				}
				return
			}
			a.selfAvatar(c, 28)
			ui.Text(c, "我").FontSize(13).FontWeight(550)
			ui.Spacer(c)
			if a.OpenLogin != nil {
				ui.Text(c, "离线预览").FontSize(12).TextColor(pal.muted)
				b := ui.ButtonBase(c).Label("登录飞书").Tooltip("用飞书手机 App 扫码，登录后收发真实消息").Height(28).Radius(7).PaddingX(8).Background(pal.control).Center()
				if b.Hovered() {
					b.Background(pal.controlHover)
				}
				b.Children(func() { ui.Text(c, "登录飞书").TextColor(pal.blue).FontSize(12).FontWeight(550) })
				if b.Clicked() {
					a.OpenLogin()
				}
				return
			}
			symbol(c, "externaldrive", 13, pal.muted)
			ui.Text(c, "离线预览").FontSize(12).TextColor(pal.muted).MarginStart(-4).Tooltip("本机合成会话")
		})
	})
}

func (a *App) filters(c *ui.Context) {
	pal := colors(c)
	type filterTab struct {
		id    int
		label string
	}
	tabs := []filterTab{
		{allFilter, "全部"},
		{unreadFilter, "未读"},
	}
	if a.hasUnreadMention() || a.sidebar.filter == mentionFilter {
		tabs = append(tabs, filterTab{mentionFilter, "@我"})
	}
	tabs = append(tabs,
		filterTab{groupFilter, "群聊"},
		filterTab{pinnedFilter, "置顶"},
	)
	if a.live != nil {
		tabs = append(tabs, filterTab{directFilter, "单聊"})
	}
	tabs = append(tabs, filterTab{draftFilter, "草稿"})
	ui.Row(c).Height(46).Shrink(0).PaddingX(10).Gap(2).AlignItems(ui.Center).Children(func() {
		for _, item := range tabs {
			tab := ui.ButtonBase(c.Key(item.id)).Height(27).Grow(1).Center().Label(item.label).Radius(6).Selected(item.id == a.sidebar.filter)
			col := pal.muted
			if item.id == mentionFilter {
				col = pal.draft
			}
			if tab.Hovered() {
				tab.Background(pal.hover)
			}
			if item.id == a.sidebar.filter {
				tab.Background(pal.selected)
				col = pal.controlText
			}
			tab.Children(func() { ui.Text(c, item.label).FontSize(13).FontWeight(550).TextColor(col) })
			if tab.Clicked() {
				if a.sidebar.filter != item.id {
					a.sidebar.filter = item.id
					a.sidebar.list = ui.ListState{}
				}
			}
		}
	})
}

func (a *App) chatRow(c *ui.Context, chat storage.ChatSummary) {
	pal := colors(c)
	p := a.people[chat.ID]
	tf := a.threadFeedOf(chat.ID)
	active := chat.ID == a.active
	menu := a.chatMenu(chat.ID)
	if tf != nil {
		active = a.isThreadFeedActive(chat.ID)
		menu = a.threadFeedMenu(chat.ID)
	}
	b := ui.ButtonBase(c).Height(64).Shrink(0).Padding(0, 10).Radius(9).Label(p.name).Selected(active).ContextMenu(menu)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	if active {
		b.Background(pal.selected)
	}
	preview := chat.Last.Content
	if a.live == nil {
		preview = previewText(preview)
	}
	nearby := b.InViewMargin(68)
	if chat.Last.ID == "" {
		preview = "单聊"
		if p.members > 1 {
			preview = "群聊"
		}
	} else if chat.Last.Type == im.SystemMessage && !chat.Last.Removed {
		if a.live != nil && nearby {
			for _, f := range chat.Last.Fragments {
				if f.MentionID != "" {
					a.sidebar.senders = append(a.sidebar.senders, f.MentionID)
				}
			}
		}
		preview = a.systemMessageText(chat.Last)
	} else if p.members > 1 && chat.Last.Type != im.SystemMessage {
		m := chat.Last
		if a.live == nil {
			preview = a.senderName(m) + "  " + preview
		} else {
			if nearby && m.Direction == "in" && m.From != "" && m.From != "0" {
				a.sidebar.senders = append(a.sidebar.senders, m.From)
			}
			if name := a.resolvedSender(m); name != "" {
				preview = name + "：" + preview
			}
		}
	}
	draft := false
	if !active {
		if kind, text := p.pendingMessage(); kind != "" {
			draft, preview = true, text
			if len(p.attachments) > 0 {
				preview = "[附件] " + preview
			}
		} else if text := p.firstTopicPreview(); text != "" {
			draft, preview = true, "话题 · "+text
		}
	}
	if a.live != nil {
		t := a.live.inbox[chat.ID]
		if t.reading {
			preview = "正在标记已读…"
			draft = false
		} else if t.readError != "" {
			preview = t.readError
			draft = false
		}
	}
	b.Children(func() {
		ui.Row(c).Fill().Gap(11).AlignItems(ui.Center).Children(func() {
			a.chatAvatar(c, chat.ID, 39, nearby)
			ui.Column(c).MinWidth(0).Grow(1).Gap(5).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					if tf != nil {
						ui.Box(c).Padding(1, 5).Radius(4).Shrink(0).Background(pal.selected).Children(func() {
							ui.Text(c, "话题").FontSize(10.5).FontWeight(600).TextColor(pal.blue)
						})
					}
					ui.Text(c, p.name).MinWidth(0).FontSize(14).FontWeight(600).TextColor(pal.ink).MaxLines(1)
					if p.external {
						ui.Box(c).Padding(1, 4).Radius(4).Shrink(0).Background(pal.selected).Children(func() {
							ui.Text(c, "外部").FontSize(10.5).FontWeight(600).TextColor(pal.blue)
						})
					}
					if p.muted {
						symbol(c, "bell.slash", 11, pal.muted)
					}
					if a.pinned(chat.ID) && a.sidebar.filter != allFilter {
						symbol(c, "pin.fill", 10, pal.blue)
					}
					ui.Spacer(c)
					if chat.Last.Created > 0 {
						ui.Text(c, a.stamp(chat.Last.Created)).TextColor(pal.muted).FontSize(11).Shrink(0)
					}
				})
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					if p.latestMention() != "" {
						ui.Text(c, "@我").FontSize(12).FontWeight(600).TextColor(pal.draft).Shrink(0)
					}
					if draft {
						ui.Text(c, "草稿").TextColor(pal.draft).FontSize(12)
					}
					last := chat.Last
					if draft {
						last.Fragments = nil
					} else if a.live != nil {
						a.drawThreadReactions(c, a.live.inbox[chat.ID], last)
					}
					emojiPreview(c, preview, last).FontSize(12.5).TextColor(pal.muted).MaxLines(1).Grow(1).MinWidth(0).Basis(0)
					if p.unread > 0 {
						label := number(p.unread)
						if p.unread > 999 {
							label = "999+"
						}
						bg := pal.primary
						if p.muted {
							bg = pal.muted
						}
						ui.Box(c).Height(17).MinWidth(17).PaddingX(5).Shrink(0).Radius(9).Center().Background(bg).Children(func() { ui.Text(c, label).FontSize(11).FontWeight(600).TextColor(white) })
					}
				})
			})
		})
	})
	if b.Clicked() {
		a.choose(chat.ID)
	}
}

func (a *App) conversations(c *ui.Context, width float32) {
	pal := colors(c)
	if a.sidebar.filter == allFilter {
		a.pinShelf(c, width)
	}
	a.filters(c)
	if a.sidebar.filter == draftFilter {
		a.draftList(c)
		return
	}
	rows := a.visible()
	if a.sidebar.filter == pinnedFilter {
		a.pinStatus(c)
	}
	if a.sidebar.filter == pinnedFilter && len(rows) > 0 {
		ui.Scroll(c.Key("pins")).Grow(1).MinHeight(0).Children(func() { a.pinGrid(c, width, a.pinIDs(), false) })
		return
	}
	if len(rows) == 0 {
		if a.live == nil || !a.live.listing && a.live.problem == "" {
			label := "没有匹配的会话"
			if a.sidebar.filter == pinnedFilter {
				label = "暂无置顶会话"
			} else if a.sidebar.filter == mentionFilter {
				label = "暂无未读 @我 消息"
			}
			if a.live == nil && a.sidebar.filter == unreadFilter && a.sidebar.query == "" {
				label = "未读消息已清空"
			}
			ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(13).TextColor(pal.muted).MarginY(24)
			})
		}
		return
	}
	hasMore := a.live != nil && a.live.next != "" && !a.live.listing
	total := len(rows)
	if hasMore {
		total++
	}
	ui.List(c.Key("chat-list-"+number(a.sidebar.filter)), &a.sidebar.list, total, func(i int) {
		if i < len(rows) {
			chat := rows[i]
			ui.Box(c.Key(chat.ID)).Padding(0, 8, 2).Children(func() {
				a.chatRow(c, chat)
			})
			return
		}
		b := ui.ButtonBase(c.Key("more-chats")).Label("加载更多会话").Height(36).Shrink(0).Center()
		b.Children(func() { ui.Text(c, "加载更多会话").FontSize(13).TextColor(pal.blue) })
		if b.Clicked() {
			a.list(a.live.next)
		}
	}).Grow(1).MinHeight(0).Basis(0)
}
