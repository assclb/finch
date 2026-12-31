package desktop

import (
	"finch/internal/im"
	"github.com/egoist/mygo/ui"
	"slices"
	"strings"
)

func (a *App) menuFor(c *ui.Context, m im.Message) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		if m.Removed {
			return
		}
		if menu.Item("复制整条消息").Chosen() {
			c.Services().WriteClipboard(m.Content)
		}
		if f := a.asset(m); f != nil {
			if f.ref.Image && menu.Item("添加到表情包").Chosen() {
				a.addSticker(f)
			}
			if f.ref.Image && menu.Item("复制图片").Chosen() {
				a.copyImage(c, f)
			}
			if f.ref.Image && a.RecognizeImage != nil && menu.Item("提取文字").Chosen() {
				a.recognizeAsset(f)
			}
			if f.ref.Image && a.PinImage != nil && menu.Item("悬浮贴图").Chosen() {
				a.pinAsset(f, false)
			}
			if !f.ref.Image && menu.Item("快速预览").Chosen() {
				a.quickLookAsset(f)
			}
			if menu.Item("用默认应用打开").Chosen() {
				a.openAssetWithApp(f)
			}
			if menu.Item("在 Finder 中显示").Chosen() {
				a.revealAssetInFinder(f)
			}
			if menu.Item("另存为…").Chosen() {
				a.saveAsset(f)
			}
		}
		if menu.Item("引用回复").Chosen() {
			a.people[m.ChatID].reply = m
			a.input.composer.Focus(c)
		}
		if a.topicEligible(m) && menu.Item("在话题中回复").Chosen() {
			a.openTopic(m)
		}
		label := "收藏"
		if slices.Contains(a.stars, ref(m)) {
			label = "取消收藏"
		}
		if menu.Item(label).Chosen() {
			a.bookmark(m)
		}
		if a.canEdit(m) && !a.selection.multi && a.people[m.ChatID].edit == nil && menu.Item("编辑消息").Chosen() {
			a.startEdit(a.people[m.ChatID], m)
		}
		if a.writable(m.ChatID) && !a.actionBusy(m) {
			menu.Submenu("表情回应", func(sub *ui.Menu) {
				if sub.Item("更多表情…").Chosen() {
					a.chat.responses.picker = reactionPicker{target: ref(m)}
				}
				for _, k := range quickReactions {
					if sub.Item(im.Emoji(k)).Checked(a.reacted(m, k)).Chosen() {
						a.react(m, k)
					}
				}
			})
			if !a.selection.multi && menu.Item("转发…").Chosen() {
				a.forwardOne(m)
			}
			if menu.Item("多选").Chosen() {
				a.toggleSelection(m)
			}
			if a.canRecall(m) && menu.Item("撤回").Chosen() {
				a.recall(m)
			}
		}
	}
}

func (a *App) topicMenuFor(c *ui.Context, m im.Message) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		if m.Removed {
			return
		}
		if menu.Item("复制整条消息").Chosen() {
			c.Services().WriteClipboard(m.Content)
		}
		if f := a.asset(m); f != nil {
			if f.ref.Image && menu.Item("添加到表情包").Chosen() {
				a.addSticker(f)
			}
			if f.ref.Image && menu.Item("复制图片").Chosen() {
				a.copyImage(c, f)
			}
			if f.ref.Image && a.RecognizeImage != nil && menu.Item("提取文字").Chosen() {
				a.recognizeAsset(f)
			}
			if f.ref.Image && a.PinImage != nil && menu.Item("悬浮贴图").Chosen() {
				a.pinAsset(f, false)
			}
			if !f.ref.Image && menu.Item("快速预览").Chosen() {
				a.quickLookAsset(f)
			}
			if menu.Item("用默认应用打开").Chosen() {
				a.openAssetWithApp(f)
			}
			if menu.Item("在 Finder 中显示").Chosen() {
				a.revealAssetInFinder(f)
			}
			if menu.Item("另存为…").Chosen() {
				a.saveAsset(f)
			}
		}
		if a.pane.name == "话题" && a.pane.topic.draft != nil && !a.pane.topic.draft.sending {
			if menu.Item("回复此条").Chosen() {
				a.pane.topic.draft.Parent = m.ID
				a.pane.topic.parent = m
			}
		}
		label := "收藏"
		if slices.Contains(a.stars, ref(m)) {
			label = "取消收藏"
		}
		if menu.Item(label).Chosen() {
			a.bookmark(m)
		}
		if a.canEdit(m) && !a.selection.multi && a.people[m.ChatID].edit == nil && menu.Item("编辑消息").Chosen() {
			a.startEdit(a.people[m.ChatID], m)
		}
		if a.writable(m.ChatID) && !a.actionBusy(m) {
			menu.Submenu("表情回应", func(sub *ui.Menu) {
				if sub.Item("更多表情…").Chosen() {
					a.chat.responses.picker = reactionPicker{target: ref(m)}
				}
				for _, k := range quickReactions {
					if sub.Item(im.Emoji(k)).Checked(a.reacted(m, k)).Chosen() {
						a.react(m, k)
					}
				}
			})
			if menu.Item("转发…").Chosen() {
				msg := m
				a.deferAction(c, func() { a.forwardOne(msg) })
			}
			if a.canRecall(m) && menu.Item("撤回").Chosen() {
				a.recall(m)
			}
		}
	}
}

func (a *App) forwardOne(m im.Message) {
	if m.Removed || m.Type == im.SystemMessage {
		return
	}
	a.selectPanel("转发")
	a.selection.multi = false
	a.selection.rows = []im.Message{m}
}

func (a *App) inboxMenu(menu *ui.Menu) {
	if a.hasUnreadChat() && menu.Item("跳到下条未读 (⌥↓)").Chosen() {
		a.jumpNextUnread()
	}
	if a.canManageGroups() && menu.Item("新建群聊").Chosen() {
		a.selectPanel("新建群聊")
	}
	if menu.Item("刷新会话").Chosen() {
		a.refreshInbox()
	}
	if a.writable(a.active) && menu.Item("已加载会话全部标为已读").Chosen() {
		a.markRead("")
	}
}

func (a *App) chatMenu(id string) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		p := a.people[id]
		if msg := p.latestMention(); msg != "" && menu.Item("定位最近的 @我").Chosen() {
			a.openNotice(messageRef{id, msg})
		}
		if p.unread > 0 && a.writable(id) && (a.live == nil || !a.live.inbox[id].reading) {
			if menu.Item("标记已读").Chosen() {
				a.markRead(id)
			}
		} else if p.unread == 0 && !isThreadFeedID(id) && menu.Item("标记未读").Chosen() {
			p.setUnread(1)
			if a.live != nil {
				if t := a.live.inbox[id]; t != nil {
					a.live.readVersion++
					t.readVersion = a.live.readVersion
					t.manualUnread = true
				}
			}
		}
		pin, mute := "置顶", "消息免打扰"
		if a.live != nil && !a.canCloudPin() {
			pin = "本机置顶"
		}
		if a.live != nil && !a.canCloudMute() {
			mute = "本机免打扰"
		}
		if a.canCloudPin() {
			if menu.Item(pin).Checked(a.pinned(id)).Chosen() {
				a.toggleChatPin(id)
			}
		} else if a.remotePin(id) > 0 && !p.pinned {
			menu.Item("已在飞书置顶").Checked(true).Disabled(true)
		} else if menu.Item(pin).Checked(p.pinned).Chosen() {
			p.togglePin()
		}
		if menu.Item(mute).Checked(p.muted).Chosen() {
			a.toggleChatMute(id)
		}
		if a.live != nil && !a.prefs.AutoRead {
			if menu.Item("自动已读（白名单）").Checked(a.inAutoReadWhitelist(id)).Chosen() {
				a.toggleAutoReadWhitelist(id)
			}
		}
		if a.live == nil || a.canCloudHide() {
			menu.Separator()
			if menu.Item("从列表移除").Chosen() {
				a.hideConversation(id)
			}
		}
		if a.live == nil {
			if menu.Item("全部标为已读").Chosen() {
				a.markRead("")
			}
			menu.Separator()
			if p.members > 1 && menu.Item("模拟收到 @我").Chosen() {
				a.simulateArrival(id, true)
			}
			if menu.Item("模拟收到新消息").Chosen() {
				a.sampleArrival(id)
			}
		}
	}
}

func (a *App) asset(m im.Message) *localAsset {
	if m.Attachment == nil {
		return nil
	}
	if a.live != nil {
		return a.media.remote[ref(m)][m.Attachment.Key]
	}
	return a.media.items[m.Attachment.Key]
}

func action(c *ui.Context, label string) bool {
	pal := colors(c)
	b := ui.ButtonBase(c.Key(label)).Label(label).Radius(7).Height(30).PaddingX(10).Shrink(0).Background(pal.control)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() { ui.Text(c, label).FontSize(13).TextColor(pal.controlText).MaxLines(1) })
	return b.Clicked()
}
func (a *App) selectionBar(c *ui.Context) {
	pal := colors(c)
	ui.Row(c).Margin(12, 16, 18).Gap(7).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "已选 "+number(len(a.selection.rows))+" 条").FontSize(13).TextColor(pal.muted)
		ui.Spacer(c)
		if len(a.selection.rows) > 0 {
			if action(c, "复制") {
				lines := make([]string, len(a.selection.rows))
				for i, m := range a.selection.rows {
					lines[i] = a.excerpt(m)
				}
				c.Services().WriteClipboard(strings.Join(lines, "\n"))
			}
			if a.writable(a.active) && action(c, "转发") {
				a.selectPanel("转发")
			}
			if action(c, "收藏") {
				for _, m := range a.selection.rows {
					if !slices.Contains(a.stars, ref(m)) {
						a.bookmark(m)
					}
				}
				a.selection.clear()
			}
		}
		if action(c, "取消多选") {
			a.selection.clear()
		}
	})
}
func (a *App) markers(c *ui.Context, m im.Message) {
	pal := colors(c)
	if m.Removed {
		return
	}
	starred := slices.Contains(a.stars, ref(m))
	edited := m.Updated > m.Created && editable(m)
	if starred || edited || a.live == nil && m.Direction == "out" && m.ChatID != "notes" {
		ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
			if edited {
				ui.Text(c, "已编辑").FontSize(11).TextColor(pal.muted)
			}
			if starred {
				ui.Text(c, "★ 已收藏").FontSize(11).TextColor(pal.blue)
			}
			a.receiptMarker(c, m)
		})
	}
	if a.live == nil && m.MentionAll {
		ui.Text(c, "本地提及全群 · "+number(a.people[m.ChatID].members-1)+" 人").FontSize(11).TextColor(pal.muted)
	}
	if a.live != nil {
		a.actionStatus(c, m)
	}
}
