package desktop

import (
	"cmp"
	"context"
	"strings"
	"time"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

type recordPanel struct {
	msg      im.Message
	stack    []im.Message
	list     ui.ListState
	hits     []int
	upgraded bool
}

func recordTitle(m im.Message) string {
	header, _, _ := strings.Cut(m.Content, "\n")
	name := strings.TrimSpace(strings.TrimPrefix(header, "[聊天记录]"))
	if name == "" {
		return "聊天记录"
	}
	return name + "的聊天记录"
}

func (a *App) recordSender(m im.Message, line im.RecordLine) (uid, name, avatar string) {
	raw, _ := line.Split(m.Content)
	uid = line.SenderID
	if uid == "" && numericID(raw) {
		uid = raw
	}
	var profName string
	if uid != "" {
		prof := a.members.people[uid]
		profName = strings.TrimSpace(prof.Name)
		avatar = prof.AvatarURL
		if profName == "" && a.live != nil && uid == a.live.account.ID {
			profName = cmp.Or(a.live.account.Name, "我")
			if avatar == "" {
				avatar = a.live.account.AvatarURL
			}
		}
	}
	if raw != "" && !numericID(raw) {
		name = raw
	} else {
		name = cmp.Or(profName, raw, "未知发言人")
	}
	return uid, name, avatar
}

func needsRecordUpgrade(m im.Message) bool {
	if m.Type != im.TranscriptMessage || m.Position <= 0 || len(m.Record) == 0 {
		return false
	}
	for _, line := range m.Record {
		if line.SenderID != "" {
			return false
		}
	}
	return true
}

func (a *App) maybeUpgradeRecord(r *recordPanel) {
	m := r.msg
	if r.upgraded || a.live == nil || !needsRecordUpgrade(m) {
		return
	}
	t := a.live.inbox[m.ChatID]
	if t == nil {
		return
	}
	r.upgraded = true
	l := a.live
	chat := t.chat
	chat.Position = int32(m.Position)
	targetID := m.ID
	targetChat := m.ChatID
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		page, err := l.api.History(ctx, chat, "")
		if err != nil {
			return func() {}
		}
		var fresh *im.Message
		for i := range page.Messages {
			if page.Messages[i].ID == targetID && page.Messages[i].Type == im.TranscriptMessage {
				v := page.Messages[i]
				fresh = &v
				break
			}
		}
		if fresh == nil {
			return func() {}
		}
		return func() {
			if a.db != nil {
				_, _ = a.db.Sync([]im.Message{*fresh})
			}
			if a.pane.name == "聊天记录" && a.pane.record.msg.ID == targetID && a.pane.record.msg.ChatID == targetChat {
				a.pane.record.msg = *fresh
				a.pane.record.hits = nil
			}
			if a.active == targetChat {
				_ = a.reloadTimeline(false)
			}
		}
	})
}

func (a *App) recordCard(c *ui.Context, m im.Message, width float32) {
	pal := colors(c)
	b := ui.ButtonBase(c.Key(ref(m))).Label("查看聊天记录 "+m.ID).Radius(12).Background(pal.canvas).Border(1, pal.rule).ContextMenu(a.menuFor(c, m))
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Column(c).Width(min(width, 350)).Padding(14, 16).Gap(7).Children(func() {
			ui.Text(c, recordTitle(m)).FontSize(15).FontWeight(600).TextColor(pal.ink).MaxLines(1)
			if len(m.Record) == 0 {
				_, body, _ := strings.Cut(m.Content, "\n")
				if body != "" {
					ui.Text(c, body).FontSize(13).TextColor(pal.muted).MaxLines(3)
				}
			}
			for _, line := range m.Record[:min(3, len(m.Record))] {
				_, sender, _ := a.recordSender(m, line)
				_, body := line.Split(m.Content)
				preview := strings.Join(strings.Fields(body), " ")
				if sender != "" && sender != "未知发言人" {
					preview = sender + "：" + preview
				}
				ui.Text(c, preview).MaxLines(1).FontSize(13).TextColor(pal.muted)
			}
			ui.Box(c).Height(1).MarginY(3).Background(pal.rule)
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				symbol(c, "bubble.left.and.bubble.right", 13, pal.muted)
				label := "查看记录"
				if n := len(m.Record); n > 0 {
					label = number(n) + " 条记录"
				}
				ui.Text(c, label).TextColor(pal.muted).FontSize(12)
				ui.Spacer(c)
				symbol(c, "chevron.right", 11, pal.muted)
			})
		})
	})
	if b.Clicked() {
		if a.selection.multi {
			a.toggleSelection(m)
			return
		}
		a.selectPanel("聊天记录")
		a.pane.record = recordPanel{msg: m}
	}
}

func (a *App) formatRecordCopyAll(m im.Message) string {
	if len(m.Record) == 0 {
		return m.Content
	}
	var b strings.Builder
	b.WriteString(recordTitle(m))
	for _, line := range m.Record {
		_, sender, _ := a.recordSender(m, line)
		_, body := line.Split(m.Content)
		b.WriteByte('\n')
		if sender != "" {
			b.WriteString(sender)
			b.WriteString("  ")
		}
		b.WriteString(body)
	}
	return b.String()
}

func (a *App) recordView(c *ui.Context) {
	pal := colors(c)
	r := &a.pane.record
	a.maybeUpgradeRecord(r)
	m := r.msg
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		if len(r.stack) > 0 && tool(c, "返回上一层记录", "chevron.left", false) {
			prev := r.stack[len(r.stack)-1]
			r.stack = r.stack[:len(r.stack)-1]
			r.msg = prev
			m = prev
			r.hits = nil
			r.list = ui.ListState{}
			a.pane.query = ""
		}
		ui.Text(c, recordTitle(m)).MinWidth(0).Grow(1).MaxLines(1).FontSize(16).FontWeight(600).TextColor(pal.ink)
		if action(c, "复制全部") {
			c.Services().WriteClipboard(a.formatRecordCopyAll(m))
		}
	})
	if len(m.Record) == 0 {
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			_, text, _ := strings.Cut(m.Content, "\n")
			if text == "" {
				text = "暂无可展示的记录明细"
			}
			ui.Text(c, text).Selectable().TextColor(pal.ink).FontSize(14)
		})
		return
	}
	input := ui.TextInputBase(c.Key("record-filter"), &a.pane.query).Label("筛选聊天记录").Placeholder("搜索发言人或内容").Padding(10).FontSize(14).Background(pal.sidebar).Radius(8)
	if r.hits == nil || input.Changed() {
		r.list = ui.ListState{}
		r.hits = make([]int, 0, len(m.Record))
		for i, line := range m.Record {
			_, sender, _ := a.recordSender(m, line)
			_, text := line.Split(m.Content)
			if contains(sender, a.pane.query) || contains(text, a.pane.query) {
				r.hits = append(r.hits, i)
			}
		}
	}
	label := number(len(r.hits)) + " 条记录"
	if m.Record[len(m.Record)-1].End < len(m.Content) {
		label += " · 仅展示前 100 条"
	}
	ui.Text(c, label).FontSize(12).TextColor(pal.muted)
	if len(r.hits) == 0 {
		ui.Text(c, "暂无匹配的内容").AlignSelf(ui.Center).MarginY(32).TextColor(pal.muted)
		return
	}
	bodyW := max(a.chat.width-120, 260)
	ui.List(c.Key(ref(m)), &r.list, len(r.hits), func(i int) {
		idx := r.hits[i]
		line := m.Record[idx]
		uid, sender, avatar := a.recordSender(m, line)
		_, text := line.Split(m.Content)
		ui.Row(c).Padding(12, 0).Gap(12).AlignItems(ui.Start).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule).Children(func() {
			if uid != "" {
				a.clickableAvatar(c, "rec-av-"+number(idx), uid, sender, avatar, 34)
			} else {
				a.avatar(c, "", sender, "", 34, false)
			}
			ui.Column(c).MinWidth(0).Grow(1).Gap(6).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(9).Children(func() {
					ui.Text(c, sender).FontSize(13).FontWeight(600).TextColor(pal.ink).MaxLines(1)
					if line.Created > 0 {
						ui.Text(c, time.Unix(line.Created, 0).Format("01/02 15:04")).FontSize(12).TextColor(pal.muted)
					}
					ui.Spacer(c)
					if tool(c, "复制记录 "+number(idx+1), "doc.on.doc", false) {
						c.Services().WriteClipboard(text)
					}
				})
				item := im.Message{
					ID:         m.ID,
					ChatID:     m.ChatID,
					Type:       cmp.Or(line.Type, 4),
					Direction:  "in",
					Content:    text,
					Attachment: line.Attachment,
					Fragments:  line.Fragments,
					Share:      line.Share,
				}
				switch {
				case line.Nested != nil:
					nested := *line.Nested
					if nested.ID == "" {
						nested.ID = m.ID
					}
					if nested.ChatID == "" {
						nested.ChatID = m.ChatID
					}
					nb := ui.ButtonBase(c.Key("rec-nested-"+number(idx))).Label("展开嵌套记录 " + recordTitle(nested)).
						Padding(9, 12).Radius(9).Background(pal.sidebar).Border(1, pal.rule).Gap(8).AlignItems(ui.Center)
					if nb.Hovered() {
						nb.Background(pal.hover)
					}
					nb.Children(func() {
						symbol(c, "bubble.left.and.bubble.right", 14, pal.blue)
						ui.Text(c, recordTitle(nested)+"（"+number(len(nested.Record))+" 条）").FontSize(13).FontWeight(550).TextColor(pal.ink).MaxLines(1)
						symbol(c, "chevron.right", 11, pal.muted)
					})
					if nb.Clicked() {
						target := nested
						a.deferAction(c, func() {
							if a.pane.name != "聊天记录" {
								return
							}
							a.pane.record.stack = append(a.pane.record.stack, a.pane.record.msg)
							a.pane.record.msg = target
							a.pane.record.hits = nil
							a.pane.record.list = ui.ListState{}
							a.pane.query = ""
						})
					}
				case item.Share != nil:
					a.shareCardView(c, item, bodyW)
				case item.Attachment != nil:
					if !a.messageAsset(c.Key("rec-att-"+number(idx)), item, pal.sidebar) {
						ui.Text(c, text).Selectable().FontSize(float32(14 + a.prefs.Font)).TextColor(pal.ink)
					}
				case len(item.Fragments) > 0:
					ui.Column(c.Key("rec-body-"+number(idx))).Gap(6).Children(func() {
						a.bodyRuns(c, item, pal.sidebar, bodyW, true)
					})
				default:
					ui.Text(c, text).Selectable().FontSize(float32(14 + a.prefs.Font)).TextColor(pal.ink)
				}
			})
		})
	}).Grow(1).Basis(0).MinHeight(0)
}
