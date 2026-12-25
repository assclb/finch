package desktop

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func (a *App) topicView(c *ui.Context, width float32) {
	t := &a.pane.topic
	if t.draft == nil {
		return
	}
	if t.revision != a.db.Revision() {
		a.loadTopic()
	}
	pal := colors(c)
	if m := t.root; m.ID != "" {
		ui.Column(c).Shrink(0).Padding(14, 16).Gap(7).Radius(12).Background(pal.sidebar).Children(func() {
			ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
				a.senderAvatar(c, m, 28)
				ui.Text(c, a.senderName(m)).MinWidth(0).FontSize(14).FontWeight(600).MaxLines(1).TextColor(pal.ink)
				ui.Text(c, a.stamp(m.Created)).FontSize(12).TextColor(pal.muted)
				ui.Spacer(c)
				if tool(c, "定位原消息", "arrow.up.right", false) {
					a.selectPanel("")
					a.locate(m)
				}
			})
			a.topicSummary(c, m)
		})
		if a.pane.name != "话题" {
			return
		}
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		label := "话题回复"
		if a.live != nil {
			loaded := max(a.chat.replyCounts[t.key.ID], len(t.page.Messages))
			total := max(t.root.ThreadReplies, loaded)
			if total > 0 {
				label = "共 " + number(total) + " 条回复"
				if t.root.ThreadReplies > loaded && t.remoteNextEnd >= 0 {
					label += " · 仅显示已加载"
				}
			} else {
				label = "话题回复"
			}
		}
		if t.loading {
			label = "正在加载话题…"
		} else if t.remoteFailed {
			label = "话题加载失败"
		}
		ui.Text(c, label).MinWidth(0).MaxLines(1).FontSize(13).FontWeight(550).TextColor(pal.muted)
		if !t.loading && t.remoteFailed && action(c, "重试") {
			a.loadRemoteTopicAt(t.remoteRetryEnd)
		}
		ui.Spacer(c)
		if t.fetched && !t.remoteFailed && !t.loading && tool(c, "刷新话题", "arrow.clockwise", false) {
			a.loadRemoteTopic()
		}
		if t.page.Older != nil && action(c, "更早回复") {
			t.cursors = append(t.cursors, t.page.Older)
			t.feed = ui.ListState{}
			a.loadTopic()
		} else if a.live != nil && !t.loading && !t.remoteFailed && t.remoteNextEnd >= 0 && action(c, "加载更早回复") {
			a.loadOlderRemoteTopic()
		} else if len(t.cursors) > 0 && action(c, "较新回复") {
			t.cursors = t.cursors[:len(t.cursors)-1]
			t.feed = ui.ListState{FollowEnd: len(t.cursors) == 0}
			a.loadTopic()
			t.feed.ScrollToEnd()
		}
	})
	rows := t.page.Messages
	if len(rows) == 0 {
		ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
			symbol(c, "bubble.left.and.bubble.right", 26, pal.muted)
			empty := "暂无回复"
			switch {
			case t.loading:
				empty = "正在加载回复…"
			case t.remoteFailed:
				empty = "未能同步话题，请重试"
			case t.fetched:
				empty = "飞书未返回可见回复"
			case a.live != nil && t.root.Scope == "topic" && (t.root.ThreadID == "" || t.root.ThreadID == "0"):
				empty = "缺少话题标识，仅显示本地回复"
			case a.live != nil && t.root.ThreadReplies > 0:
				empty = "回复尚未加载"
			}
			ui.Text(c, empty).TextColor(pal.muted).FontSize(14)
		})
	} else {
		t.feed.Key = func(i int) any { return rows[i].ID }
		ui.List(c.Key(t.key), &t.feed, len(rows), func(i int) {
			m := rows[i]
			if m.Removed {
				text := "一条回复已撤回"
				if m.Direction == "out" {
					text = "你撤回了一条回复"
				}
				ui.Text(c, text).AlignSelf(ui.Center).MarginY(5).FontSize(12).TextColor(pal.muted)
				return
			}
			if m.Type == im.SystemMessage {
				ui.Text(c, a.systemMessageText(m)).AlignSelf(ui.Center).MarginY(5).FontSize(12).TextColor(pal.muted)
				return
			}
			menu := a.topicMenuFor(c, m)
			ui.Row(c).Gap(10).Padding(8, 2).AlignItems(ui.Start).ContextMenu(menu).Children(func() {
				a.senderAvatar(c, m, 32)
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(9).Children(func() {
						ui.Text(c, a.senderName(m)).MinWidth(0).FontWeight(600).FontSize(13).MaxLines(1).TextColor(pal.ink)
						ui.Text(c, time.Unix(m.Created, 0).Format("01/02 15:04")).TextColor(pal.muted).FontSize(11)
						ui.Spacer(c)
						if a.canShowReaders(m) {
							a.readerButton(c, m)
						}
						a.reactionButton(c, m)
						if !m.Removed && !t.draft.sending && tool(c, "回复 "+m.ID, "arrowshape.turn.up.left", t.draft.Parent == m.ID) {
							t.draft.Parent = m.ID
							t.parent = m
						}
						toolButton(c, "话题更多 "+m.ID, "ellipsis", false).Menu(menu)
					})
					if m.Parent != "" && m.Parent != t.key.ID && !m.Removed {
						label := "原回复不可用"
						if parent, ok := t.parents[m.Parent]; ok && parent.IsTopicReply() && parent.Root == t.key.ID && !parent.Removed {
							label = a.senderName(parent) + "  " + im.MentionText(parent.Content)
						}
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Box(c).Width(2).Height(14).Background(pal.rule)
							ui.Text(c, label).FontSize(12).TextColor(pal.muted).MinWidth(0).MaxLines(1)
						})
					}
					if m.Attachment != nil || m.Card != nil || m.Type == im.CardMessage || len(m.Fragments) > 0 || strings.Contains(m.Content, "@") {
						a.messageBody(c, m, pal.canvas, width-76)
					} else {
						ui.Text(c, im.MentionText(m.Content)).FontSize(float32(14 + a.prefs.Font)).TextColor(pal.ink).Selectable()
					}
					if a.live != nil {
						a.actionStatus(c, m)
					}
					a.reactionBar(c, m)
				})
			})
		}).Grow(1).Basis(0).MinHeight(0)
	}
	if a.pane.name != "话题" || a.pane.topic.draft == nil {
		return
	}
	a.topicComposer(c)
}

func (a *App) topicComposer(c *ui.Context) {
	if a.pane.name != "话题" || a.pane.topic.draft == nil {
		return
	}
	t := &a.pane.topic
	d := t.draft
	pal := colors(c)
	if d.Parent != t.key.ID {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			symbol(c, "arrowshape.turn.up.left", 13, pal.muted)
			label := "回复对象不可用"
			if t.parent.ID != "" {
				label = "回复 " + a.senderName(t.parent) + "  " + im.MentionText(t.parent.Content)
			}
			ui.Text(c, label).Grow(1).MinWidth(0).MaxLines(1).FontSize(13).TextColor(pal.muted)
			if !d.sending && tool(c, "改为回复原消息", "xmark", false) {
				d.Parent = t.key.ID
				t.parent = im.Message{}
			}
		})
	}
	blocked := a.topicBlocked()
	if blocked != "" {
		ui.Text(c, blocked).FontSize(13).TextColor(pal.muted)
		if d.Text == "" && len(d.attachments) == 0 {
			return
		}
	}
	if d.problem != "" {
		ui.Text(c, d.problem).FontSize(13).TextColor(pal.danger)
	}
	var pickedMention string
	if d.mentionOpen && a.canMention() {
		pickedMention = a.renderMentionPicker(c, "topic", 0, d.mentionPrefix, &d.mentionQuery, &d.mentionIndex, &d.mentionConfirm, func(who colleague) {
			d.addMention(who)
			d.mentionOpen = false
			d.mentionIndex = 0
			d.mentionConfirm = false
		})
	}
	ui.Column(c.Key("topic-composer")).Padding(10, 12).Gap(7).Shrink(0).Radius(12).Border(1, pal.outline).Background(pal.composer).Children(func() {
		a.topicAttachmentDrafts(c, d)
		input := ui.TextAreaBase(c.Key(t.key), &d.Text).Label("话题回复输入框").Lines(2, 4).Placeholder("回复这条话题…").PlaceholderColor(pal.muted).TextColor(pal.ink).FontSize(14).AutoFocus()
		if a.canAttach() {
			svc := c.Services()
			input.OnPaste(func(string) bool { return a.pasteTopic(svc) })
		}
		if a.canMention() && pickedMention == "" && input.Changed() {
			d.mentions = slices.DeleteFunc(d.mentions, func(m im.Mention) bool {
				return !strings.Contains(d.Text, "@"+m.Name)
			})
			prevQ := d.mentionQuery
			if d.mentionPrefix != "" {
				d.dismissMention()
			}
			if prefix, query, ok := detectMentionTrigger(input, d.Text); ok {
				d.mentionOpen = true
				d.mentionPrefix = prefix
				d.mentionQuery = query
				if query != prevQ {
					d.mentionIndex = 0
				}
			}
		}
		if pickedMention != "" {
			lo, hi := input.TextSelection()
			if lo > hi {
				lo, hi = hi, lo
			}
			runes := []rune(d.Text)
			lo, hi = min(lo, len(runes)), min(hi, len(runes))
			if d.mentionPrefix != "" && strings.HasSuffix(string(runes[:lo]), d.mentionPrefix) {
				lo -= utf8.RuneCountInString(d.mentionPrefix)
			}
			d.dismissMention()
			input.ReplaceText(lo, hi, pickedMention).Focus()
		}
		ui.Row(c.Key("topic-tools")).AlignItems(ui.Center).Gap(4).Children(func() {
			if a.canMention() && !d.sending {
				if composeTool(c, "话题提及成员", "at", d.mentionOpen) {
					if d.mentionOpen {
						d.dismissMention()
					} else {
						d.mentionOpen = true
						d.mentionPrefix = ""
						d.mentionQuery = ""
					}
				}
			}
			if a.canAttach() && !d.sending {
				if composeTool(c, "话题发送图片", "photo", false) {
					a.attachTopic(t.key, nil, nil, false)
				}
				if a.Capture != nil && composeTool(c, "话题截图", "scissors", false) {
					key := t.key
					a.Capture(c.Modifiers()&ui.Shift != 0, false, func(png []byte) bool {
						if a.pane.name != "话题" || a.pane.topic.key != key || !a.canAttach() {
							return false
						}
						a.attachTopic(key, nil, png, false)
						return true
					})
				}
				if composeTool(c, "话题发送文件", "paperclip", false) {
					a.attachTopic(t.key, nil, nil, true)
				}
			}
			hint := a.sendKeyHint()
			if a.live == nil {
				hint = "本机预览 · " + hint
			}
			if d.sending {
				hint = "正在发送…"
			}
			showSyncToChat := false
			if a.live != nil && !d.sending {
				if tr := a.live.inbox[t.key.Chat]; tr != nil && !tr.chat.Thread && tr.chat.Type == im.Group {
					showSyncToChat = true
					sb := ui.ButtonBase(c.Key("topic-sync-chat")).Label("同时发送到群聊").Tooltip("勾选后回复会同时出现在群主聊天中").
						Height(24).PaddingX(7).Radius(5).Gap(4).AlignItems(ui.Center).KeepFocus()
					sCol := pal.muted
					sIcon := "square"
					if d.syncToChat {
						sb.Background(pal.selected)
						sCol = pal.blue
						sIcon = "checkmark.square.fill"
					} else if sb.Hovered() {
						sb.Background(pal.hover)
					}
					sb.Children(func() {
						symbol(c, sIcon, 12, sCol)
						ui.Text(c, "同时发到群聊").FontSize(11.5).TextColor(sCol)
					})
					if sb.Clicked() {
						d.syncToChat = !d.syncToChat
					}
				}
			}
			if !showSyncToChat {
				ui.Text(c, hint).MinWidth(0).MaxLines(1).FontSize(11.5).TextColor(pal.muted)
			}
			ui.Spacer(c)
			hasContent := strings.TrimSpace(d.Text) != "" || len(d.attachments) > 0
			disabled := blocked != "" || d.sending || !hasContent
			bg, fg := pal.primary, white
			if disabled {
				bg, fg = pal.disabled, pal.disabledText
			}
			b := ui.ButtonBase(c).Label("发送话题回复").Tooltip("发送话题回复（" + a.sendKeyHint() + "）").Disabled(disabled).Radius(8).Height(30).PaddingX(13).Background(bg).KeepFocus()
			b.Children(func() { ui.Text(c, "回复").FontSize(13).FontWeight(550).TextColor(fg) })
			a.bindComposerKeys(c, input, &d.Text, func() bool {
				return blocked == "" && !d.sending && !d.mentionOpen && (strings.TrimSpace(d.Text) != "" || len(d.attachments) > 0)
			}, a.sendTopic, false, func() bool { return d.mentionOpen }, &d.mentionIndex, &d.mentionConfirm, d.dismissMention)
			if !disabled && (b.Clicked() || input.Shortcut(ui.Cmd, ui.KeyEnter)) {
				a.sendTopic()
			}
		})
	})
}

func (a *App) topicAttachmentDrafts(c *ui.Context, d *topicDraft) {
	if len(d.attachments) == 0 {
		return
	}
	pal := colors(c)
	ui.Row(c.Key("topic-att-bar")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		remove := -1
		for i, f := range d.attachments {
			ui.Row(c.Key("tatt-"+f.ref.Key)).AlignItems(ui.Center).Gap(4).Padding(3, 4, 3, 3).
				Radius(7).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
				b := ui.ButtonBase(c.Key("tprev-"+f.ref.Key)).Label("预览话题附件 "+f.ref.Name).Tooltip(f.ref.Name+" · "+sizeLabel(f.ref.Size)).
					Size(38, 38).Radius(6).Clip().Background(pal.composer).Center().KeepFocus()
				b.Children(func() {
					if f.ref.Image {
						if img := a.media.thumb(f); img != nil {
							ui.Image(c, img).Fill().Fit(ui.Cover)
							return
						}
					}
					symbol(c, "doc.text", 18, pal.blue)
				})
				if b.Clicked() {
					a.showAsset(f)
				}
				if !f.ref.Image {
					ui.Text(c, f.ref.Name).FontSize(12).TextColor(pal.ink).MaxWidth(84).MaxLines(1)
				}
				rm := ui.ButtonBase(c.Key("trm-"+f.ref.Key)).Label("移除话题附件 "+f.ref.Name).Tooltip("移除").
					Size(18, 18).Radius(5).Center().KeepFocus()
				rmCol := pal.muted
				if rm.Hovered() {
					rm.Background(pal.hover)
					rmCol = pal.ink
				}
				rm.Children(func() { symbol(c, "xmark", 10, rmCol) })
				if rm.Clicked() {
					remove = i
				}
			})
		}
		if remove >= 0 && remove < len(d.attachments) {
			a.media.remove(d.attachments[remove].ref.Key)
			d.attachments = slices.Delete(d.attachments, remove, remove+1)
		}
	})
}

// Show the first cached photo without starting another transfer in the header.
func (a *App) topicSummary(c *ui.Context, m im.Message) {
	text := im.MentionText(m.Content)
	for _, r := range m.Fragments {
		if r.Photo != nil {
			m.Attachment = r.Photo
			break
		}
	}
	ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
		if file := a.asset(m); file != nil && file.ref.Image {
			if img := a.media.thumb(file); img != nil {
				b := ui.ButtonBase(c).Label("查看话题原图").Size(64, 48).Shrink(0).Radius(6).Clip()
				b.Children(func() { ui.Image(c, img).Fill().Fit(ui.Cover) })
				if b.Clicked() {
					a.showAsset(file)
				}
				text = strings.TrimSpace(strings.TrimPrefix(text, "[图片]"))
			}
		}
		if text != "" {
			ui.Text(c, text).Grow(1).MinWidth(0).FontSize(15).TextColor(colors(c).ink).MaxLines(3).Selectable()
		}
	})
}
