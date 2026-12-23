package desktop

import (
	"strings"
	"time"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func (a *App) timeline(c *ui.Context) {
	pal := colors(c)
	a.history(c)
	rows := a.chat.rows
	unreadRoot := a.chat.unreadRoot()
	pending := a.pendingRows()
	if len(rows)+len(pending) == 0 {
		label := "没有找到相关消息"
		if a.live == nil && a.chat.match == "" {
			label = "还没有消息，发一句问候吧"
		}
		if a.live != nil && a.chat.match == "" {
			label = "暂无消息"
			if a.live.loading == a.active {
				label = "正在加载消息…"
			}
		}
		ui.Column(c).Grow(1).Center().Children(func() { ui.Text(c, label).TextColor(pal.muted) })
		return
	}
	a.chat.feed.Key = func(i int) any {
		if i >= len(rows) {
			return pending[i-len(rows)].draft.Key
		}
		return rows[i].ID
	}
	ui.List(c.Key(a.active), &a.chat.feed, len(rows)+len(pending), func(i int) {
		if i >= len(rows) {
			a.deliveryRow(c, pending[i-len(rows)])
			return
		}
		m := rows[i]
		t := time.Unix(m.Created, 0)
		joined := i > 0 && rows[i-1].Direction == m.Direction && rows[i-1].From == m.From && rows[i-1].SenderName == m.SenderName && m.Created-rows[i-1].Created < 180
		if a.topicRoot(m) || (i > 0 && a.topicRoot(rows[i-1])) ||
			m.Removed || m.Type == im.SystemMessage ||
			(i > 0 && (rows[i-1].Removed || rows[i-1].Type == im.SystemMessage)) {
			joined = false
		}
		ui.Column(c).Children(func() {
			if i == 0 || time.Unix(rows[i-1].Created, 0).Format("20060102") != t.Format("20060102") {
				joined = false
				day := dayLabel(t, time.Now(), "今天", "1 月 2 日")
				top := float32(2)
				if i > 0 {
					top = 16
				}
				ui.Text(c, day).FontSize(12).AlignSelf(ui.Center).TextColor(pal.muted).Margin(top, 0, 12)
			}
			if i > 0 && !joined {
				if a.prefs.Compact {
					ui.Box(c).Height(7)
				} else {
					ui.Box(c).Height(18)
				}
			}
			if joined {
				ui.Box(c).Height(7)
			}
			if m.ID == a.chat.firstUnread || m.ID == unreadRoot {
				ui.Text(c, "以下为未读消息").FontSize(11).TextColor(pal.blue).AlignSelf(ui.Center).MarginY(5)
			}
			a.message(c, m, joined)
		})
	}).Grow(1).MinHeight(0).Basis(0).Padding(16, 24, 20)
}

func (a *App) message(c *ui.Context, m im.Message, joined bool) {
	pal := colors(c)
	if m.Removed {
		text := "一条消息已撤回"
		if m.Direction == "out" {
			text = "你撤回了一条消息"
		}
		if a.canReeditRecall(m) {
			ui.Row(c).AlignSelf(ui.Center).AlignItems(ui.Center).Gap(6).MarginY(5).Children(func() {
				ui.Text(c, text).FontSize(12).TextColor(pal.muted)
				b := ui.ButtonBase(c.Key("reedit-"+m.ID)).Label("重新编辑").Padding(1, 5).Radius(4)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() { ui.Text(c, "重新编辑").FontSize(12).TextColor(pal.blue) })
				if b.Clicked() {
					a.reeditRecall(c, m)
				}
			})
			return
		}
		ui.Text(c, text).AlignSelf(ui.Center).MarginY(5).FontSize(12).TextColor(pal.muted)
		return
	}
	if m.Type == im.SystemMessage {
		ui.Text(c, a.systemMessageText(m)).AlignSelf(ui.Center).MaxWidth(max(a.chat.width-120, 220)).MarginY(5).FontSize(12).TextColor(pal.muted)
		return
	}
	mine := m.Direction == "out"
	align, bg := ui.Start, pal.incoming
	if mine {
		align, bg = ui.End, pal.outgoing
	}
	row := ui.Row(c).Gap(8).AlignItems(ui.Start).ContextMenu(a.menuFor(c, m))
	if m.ID == a.chat.focused {
		bg = pal.focusedMessage
	}
	row.Children(func() {
		if a.selection.multi && !m.Removed {
			chosen := false
			for _, v := range a.selection.rows {
				if ref(v) == ref(m) {
					chosen = true
					break
				}
			}
			icon := "circle"
			if chosen {
				icon = "checkmark.circle.fill"
			}
			if tool(c, "选择 "+m.ID, icon, chosen) {
				a.toggleSelection(m)
			}
		}
		if mine {
			ui.Spacer(c)
			a.messageActions(c, row, m)
		} else if !joined {
			a.senderAvatar(c, m, 35)
		} else {
			ui.Box(c).Width(35)
		}
		ui.Column(c).AlignItems(align).Gap(5).MinWidth(0).Children(func() {
			if !joined {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if !mine && a.people[m.ChatID].members > 1 {
						ui.Text(c, a.senderName(m)).FontWeight(550).FontSize(12.5).TextColor(pal.muted)
					}
					ui.Text(c, time.Unix(m.Created, 0).Format("15:04")).FontSize(11).TextColor(pal.muted)
				})
			}
			defer a.markers(c, m)
			if m.Parent != "" {
				a.citation(c, m)
			}
			space := a.chat.width - 220
			if a.chat.width <= 440 {
				space += 30
			}
			// Anchor to the bubble even when its quote or timestamp is wider.
			if !a.selection.multi && a.canShowReaders(m) {
				ui.Row(c).Gap(3).AlignItems(ui.End).MinWidth(0).Children(func() {
					a.readerButton(c, m)
					ui.Column(c).AlignItems(ui.End).Gap(5).MinWidth(0).Children(func() {
						a.bubble(c, m, bg, space-25)
					})
				})
			} else {
				a.bubble(c, m, bg, space)
			}
			if a.topicEligible(m) && a.chat.match == "" && m.IsTopicReply() {
				a.topicMarker(c, m, false)
			}
		})
		if !mine {
			a.messageActions(c, row, m)
		}
		if mine && !joined {
			a.clickableSelfAvatar(c, "msg-out-"+m.ID, 35)
		} else if mine {
			ui.Box(c).Width(35)
		}
	})
}

func (a *App) bubble(c *ui.Context, m im.Message, bg ui.Color, space float32) {
	if a.topicRoot(m) {
		a.topicCard(c, m, bg, min(float32(810), space))
		a.reactionBar(c, m)
		return
	}
	width := min(float32(560), a.chat.width*.73, space)
	if len(a.chat.responses.rows[m.ID]) > 0 && m.Type != im.CardMessage && m.Type != im.TranscriptMessage && m.Type != im.ImageMessage && m.Type != im.StickerMessage {
		ui.Column(c.Key("with-reactions")).MaxWidth(width).AlignItems(ui.Start).Gap(2).Padding(0, 0, 8).Radius(10).Background(bg).ContextMenu(a.menuFor(c, m)).Children(func() {
			a.messageBody(c, m, bg, width)
			ui.Column(c).MarginX(10).MaxWidth(width - 20).Children(func() { a.reactionBar(c, m) })
		})
	} else {
		a.messageBody(c, m, bg, width)
		if len(a.chat.responses.rows[m.ID]) > 0 || (a.live == nil && a.reactions[reactionKey(m)] != "") {
			ui.Column(c).Margin(2, 0, 0, 0).Children(func() { a.reactionBar(c, m) })
		}
	}
}

func (a *App) messageBody(c *ui.Context, m im.Message, bg ui.Color, width float32) {
	pal := colors(c)
	if m.Attachment != nil && a.messageAsset(c, m, bg) {
		return
	}
	if a.live == nil && m.Type == im.ImageMessage && m.Content == coverCaption {
		size := min(float32(190), (width-8)/2)
		ui.Row(c).Gap(8).Children(func() {
			for i, cover := range covers {
				b := ui.ButtonBase(c.Key(i)).Size(size, size*204/320).Radius(10).Clip().Label("放大封面 " + number(i+1))
				b.Children(func() { ui.Image(c, cover).Fill() })
				if m.ID == a.chat.focused {
					b.Border(3, pal.blue)
				}
				if b.Clicked() {
					a.preview = i + 1
				}
			}
		})
	} else {
		a.body(c, m, bg, width)
	}
}

func (a *App) messageActions(c *ui.Context, row ui.Element, m im.Message) {
	if a.selection.multi {
		return
	}
	if (m.Type == 4 || m.Type == 2) && (len(m.Content) >= 600 || strings.Count(m.Content, "\n") >= 6 || strings.Contains(m.Content, "```")) {
		align := ui.Start
		if m.Direction == "out" {
			align = ui.End
		}
		ui.Column(c).AlignItems(align).Shrink(0).Gap(5).Sticky().Top(10).Children(func() {
			copyFullText(c, m.Content)
			a.messageTools(c, row, m)
		})
		return
	}
	a.messageTools(c, row, m)
}

func copyFullText(c *ui.Context, text string) {
	pal := colors(c)
	b := ui.ButtonBase(c.Key("copy-message")).Label("复制全文").Tooltip("复制整条消息").Height(28).PaddingX(9).Gap(5).AlignItems(ui.Center).Radius(8).Border(1, pal.rule).Background(pal.canvas)
	until := ui.Local(b, "copied", func() time.Time { return time.Time{} })
	if b.Clicked() {
		c.Services().WriteClipboard(text)
		*until = c.Now().Add(1400 * time.Millisecond)
	}
	icon, label, col := "doc.on.doc", "复制全文", pal.muted
	if b.Hovered() {
		b.Background(pal.hover)
		col = pal.blue
	}
	if left := until.Sub(c.Now()); left > 0 {
		icon, label, col = "checkmark", "已复制", pal.blue
		c.After(left)
	}
	b.Children(func() {
		symbol(c, icon, 13, col)
		ui.Text(c, label).FontSize(12).TextColor(col)
	})
}

func (a *App) messageTools(c *ui.Context, row ui.Element, m im.Message) {
	pal := colors(c)
	bar := ui.Row(c).Gap(0).AlignSelf(ui.Center).Shrink(0).Radius(8).Border(1, pal.rule).Background(pal.canvas)
	if !row.Hovered() && !row.FocusWithin() {
		bar.Opacity(0)
	}
	bar.Children(func() {
		a.reactionButton(c, m)
		if m.Type != 6 && tool(c, "引用回复", "arrowshape.turn.up.left", false) {
			a.people[a.active].reply = m
			a.input.picker = ""
			a.input.composer.Focus(c)
		}
		if a.writable(m.ChatID) && !a.actionBusy(m) && a.chat.width > 440 && tool(c, "转发消息", "arrowshape.turn.up.right", false) {
			a.forwardOne(m)
		}
		if a.topicEligible(m) && a.chat.width > 580 && a.chat.match == "" && !a.topicRoot(m) && tool(c, "在话题中回复", "text.bubble", false) {
			a.openTopic(m)
		}
		if a.chat.match != "" && tool(c, "查看上下文", "text.alignleft", false) {
			a.locate(m)
		}
		toolButton(c, "更多操作", "ellipsis", false).Label("更多操作 " + m.ID).Menu(a.menuFor(c, m))
	})
}

func (a *App) lightbox(c *ui.Context, w, h float32) {
	pal := colors(c)
	if c.Shortcut(0, ui.KeyEscape) {
		a.preview = 0
		return
	}
	if c.Shortcut(0, ui.KeyLeft) || c.Shortcut(0, ui.KeyRight) {
		a.preview = 3 - a.preview
	}
	ui.Column(c).Fill().Background(pal.sidebar).Children(func() {
		ui.Row(c).Height(54).AlignItems(ui.Center).Padding(0, 18, 0, 90).DragWindow().Children(func() {
			ui.Text(c, "夏日海岸  ·  "+number(a.preview)+" / 2").FontWeight(600).TextColor(pal.ink)
			ui.Spacer(c)
			if a.media.done != nil {
				ui.Text(c, a.media.status).TextColor(pal.muted)
			}
			if a.problem != "" {
				ui.Text(c, a.problem).TextColor(pal.muted)
			}
			if tool(c, "复制图片", "doc.on.doc", false) || c.Shortcut(ui.Cmd, ui.KeyC) {
				if data, err := drawCover(a.preview - 1); err == nil {
					a.copyImage(c, &localAsset{ref: im.Attachment{Image: true, MIME: "image/png"}, sample: data})
				}
			}
			if tool(c, "另存为", "square.and.arrow.down", false) {
				data, err := drawCover(a.preview - 1)
				if err != nil {
					a.problem = "无法导出图片"
				} else {
					a.saveAsset(&localAsset{ref: im.Attachment{Name: "夏日海岸-" + number(a.preview) + ".png", Size: int64(len(data))}, sample: data})
				}
			}
			if tool(c, "返回会话 Esc", "xmark", false) {
				a.preview = 0
			}
		})
		if a.preview == 0 {
			return
		}
		ui.Row(c).Grow(1).Center().Gap(14).Children(func() {
			if tool(c, "上一张", "chevron.left", false) {
				a.preview = 3 - a.preview
			}
			size := min(w-138, (h-110)*320/204)
			ui.Image(c, covers[a.preview-1]).Size(size, size*204/320).Radius(12).Clip()
			if tool(c, "下一张", "chevron.right", false) {
				a.preview = 3 - a.preview
			}
		})
	})
}

func (a *App) systemMessageText(m im.Message) string {
	text := strings.TrimSpace(m.Content)
	if text == "" {
		return "[系统消息]"
	}
	if len(m.Fragments) == 0 {
		return text
	}
	var out strings.Builder
	pos := 0
	for _, f := range m.Fragments {
		if f.MentionID == "" || f.Start < pos || f.End <= f.Start || f.End > len(m.Content) {
			continue
		}
		out.WriteString(m.Content[pos:f.Start])
		out.WriteString(a.systemMentionName(f.MentionID, m.Content[f.Start:f.End]))
		pos = f.End
	}
	if pos == 0 {
		return text
	}
	out.WriteString(m.Content[pos:])
	return strings.TrimSpace(out.String())
}

func (a *App) systemMentionName(uid, fallback string) string {
	if a.live != nil && uid != "" && uid == a.live.account.ID {
		return "你"
	}
	if name := strings.TrimSpace(a.members.people[uid].Name); name != "" {
		return name
	}
	if fallback != "" && !numericID(fallback) {
		return fallback
	}
	return "群成员"
}
