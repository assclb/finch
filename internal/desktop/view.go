package desktop

import (
	"finch/internal/im"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/ui"
)

func symbol(c *ui.Context, name string, size float32, col ui.Color) {
	sfsymbols.Symbol(c, name).Size(size).Color(col)
}

func tool(c *ui.Context, label, icon string, on bool) bool {
	return toolButton(c, label, icon, on).Clicked()
}
func toolButton(c *ui.Context, label, icon string, on bool) ui.Element {
	pal := colors(c)
	b := ui.ButtonBase(c.Key(label)).Size(30, 30).Shrink(0).Radius(7).Center().Label(label).Tooltip(label)
	col := pal.muted
	if b.Hovered() {
		b.Background(pal.hover)
		col = pal.ink
	}
	if on {
		col = pal.blue
		b.Background(pal.selected)
	}
	b.Children(func() { symbol(c, icon, 16, col) })
	return b
}

func (a *App) effectiveDark() bool {
	if a.prefs.FollowSystemTheme && a.SystemDark != nil {
		return a.SystemDark()
	}
	return a.prefs.Dark
}

// ApplyPrefsTheme applies the Finch palette without requiring an initialized App
// (for example, during the live-session restore splash screen).
func ApplyPrefsTheme(c *ui.Context, prefs Preferences, systemDark func() bool) {
	dark := prefs.Dark
	if prefs.FollowSystemTheme && systemDark != nil {
		dark = systemDark()
	}
	if dark {
		c.SetTheme(darkTheme)
	} else {
		c.SetTheme(lightTheme)
	}
}

// ApplyTheme lets a host window (for example the login sheet) use the same
// palette as the main window.
func (a *App) ApplyTheme(c *ui.Context) {
	ApplyPrefsTheme(c, a.prefs, a.SystemDark)
}

func (a *App) View(c *ui.Context) {
	a.ApplyTheme(c)
	pal := colors(c)
	if a.hidden && a.WindowFocused != nil && a.WindowFocused() {
		a.ShowPreview()
	}
	defer func() {
		if len(a.deferred) > 0 {
			a.flushDeferred()
			c.Invalidate()
		}
	}()
	defer a.badge()
	defer a.syncPreferences()
	defer a.stickers.motion.endFrame()
	defer a.media.motion.endFrame()
	a.updateMedia()
	defer a.scheduleMedia(c)
	if a.media.spool.persistent {
		defer a.scheduleDraftSave(c)
	}
	if a.live != nil {
		a.tick(c)
		a.sidebar.senders = a.sidebar.senders[:0]
		defer a.schedule(c)
		defer a.loadMembers()
		defer a.maybeAutoRead()
	}
	w, h := c.Size()
	if a.display.asset != nil {
		a.assetView(c, w, h)
		return
	}
	if a.preview > 0 {
		a.lightbox(c, w, h)
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		if a.pane.name == "偏好设置" {
			a.selectPanel("")
		} else {
			a.selectPanel("偏好设置")
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyN) {
		if a.live == nil {
			a.selectPanel("通讯录")
		} else if a.canManageGroups() {
			a.selectPanel("新建群聊")
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.selectPanel("")
		a.sidebar.searchField.Focus(c)
	}
	if c.Shortcut(ui.Alt, ui.KeyDown) {
		a.jumpNextUnread()
	}
	if a.active != "" && c.Shortcut(ui.Cmd, ui.KeyF) {
		a.selectPanel("")
		a.chat.searching = true
		a.chat.findField.Focus(c)
	}
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case a.pane.recordingShortcut:
			a.pane.recordingShortcut = false
		case a.chat.responses.picker.target.ID != "":
			a.chat.responses.picker = reactionPicker{}
		case a.pane.name == "个人资料":
			a.backFromProfile()
		case a.pane.name == "聊天记录" && len(a.pane.record.stack) > 0:
			prev := a.pane.record.stack[len(a.pane.record.stack)-1]
			a.pane.record.stack = a.pane.record.stack[:len(a.pane.record.stack)-1]
			a.pane.record.msg = prev
			a.pane.record.hits = nil
			a.pane.record.list = ui.ListState{}
			a.pane.query = ""
		case a.pane.name == "话题" && a.pane.topic.draft != nil && a.pane.topic.draft.mentionOpen:
			a.pane.topic.draft.dismissMention()
		case a.pane.name != "":
			a.selectPanel("")
		case a.selection.multi:
			a.selection.clear()
		case a.active != "" && a.people[a.active].edit != nil:
			a.people[a.active].edit = nil
			a.input.focusDraft = true
		case a.input.picker != "":
			a.toggle(a.input.picker)
		case a.sidebar.query != "" && !a.chat.searching:
			a.sidebar.query = ""
		case a.active != "" && a.people[a.active].reply.ID != "":
			a.people[a.active].reply = im.Message{}
		case a.chat.searching:
			a.chat.searching = false
			a.chat.find = ""
		default:
			a.sidebar.query = ""
			a.sidebar.filter = allFilter
		}
	}
	ui.Row(c).Fill().AlignItems(ui.Stretch).TextColor(pal.ink).Background(pal.canvas).Children(func() {
		readers := a.live != nil && a.pane.name == "阅读详情"
		side, detail := chatColumns(w, a.pane.name == "话题" || readers)
		if side > 0 {
			a.side(c, side)
			ui.Box(c).Width(1).Shrink(0).Background(pal.rule)
		}
		a.chat.width = w - side - detail - 2
		thread := ui.Column(c.Key("thread")).Grow(1).MinWidth(0)
		if a.pane.name == "" && a.active != "" && a.people[a.active].edit == nil && a.canAttach() {
			if paths := thread.DroppedFiles(); len(paths) > 0 {
				a.attach(paths, nil, false)
			}
			if thread.FileDragOver() {
				thread.Background(pal.selected)
			}
		}
		thread.Children(func() {
			if a.pane.name != "" && a.pane.name != "话题" && !readers {
				a.panelView(c)
				return
			}
			if a.active == "" {
				label := "暂时没有可显示的会话"
				if a.live != nil {
					if a.live.listing {
						label = "正在读取飞书会话…"
					} else if a.live.problem != "" {
						label = a.live.startupRetry.hint(a.live.problem, c.Now())
					}
				}
				ui.Column(c).Grow(1).Center().Gap(12).Children(func() {
					ui.Image(c, appMark).Size(36, 36).Label(AppName)
					ui.Text(c, label).FontSize(14).TextColor(pal.muted)
					if a.live != nil && !a.live.listing && tool(c, "重新连接", "arrow.clockwise", false) {
						a.list("")
					}
				})
				return
			}
			a.title(c, side == 0)
			a.topNoticeBanner(c)
			if a.live != nil && a.live.retryForward != nil {
				a.forwardNotice(c)
			}
			a.timeline(c)
			a.syncReactions()
			a.syncReaders(c)
			a.latest(c)
			if a.selection.multi {
				a.selectionBar(c)
			} else if p := a.people[a.active]; p.edit != nil {
				a.editBox(c, p)
			} else {
				a.compose(c)
			}
		})
		if detail > 0 && a.pane.name == "话题" {
			a.topicSidebar(c, detail)
		} else if detail > 0 && a.pane.name == "阅读详情" && a.live != nil {
			a.readerSidebar(c, detail)
		}
	})
}

func (a *App) title(c *ui.Context, narrow bool) {
	pal := colors(c)
	p := a.people[a.active]
	inset := float32(24)
	if narrow {
		inset = 78
	}
	ui.Row(c).Height(64).Shrink(0).Padding(0, 19, 0, inset).AlignItems(ui.Center).Gap(8).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.rule).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Height(62).AlignItems(ui.Center).Gap(10).DragWindow().Children(func() {
			if who, ok := colleagueByChat(a.active); a.live == nil && ok {
				a.profileAvatar(c, who, 34)
			} else if uid, name, av := a.directChatPeer(a.active); a.live != nil && uid != "" {
				a.clickableAvatar(c, "hdr-"+a.active, uid, name, av, 34)
			} else {
				a.chatAvatar(c, a.active, 34, true)
			}
			ui.Text(c, p.name).MinWidth(0).FontSize(17).FontWeight(650).MaxLines(1)
			if p.external {
				ui.Box(c).Padding(2, 6).Radius(4).Shrink(0).Background(pal.selected).Children(func() {
					ui.Text(c, "外部").FontSize(11).FontWeight(600).TextColor(pal.blue)
				})
			}
			if p.members > 1 && a.chat.width >= 380 {
				cnt := ui.ButtonBase(c).Label("成员 " + number(p.members) + " 人").Tooltip("查看成员与群信息").
					Height(24).PaddingX(7).Radius(6).AlignItems(ui.Center).Gap(4).Shrink(0)
				if cnt.Hovered() {
					cnt.Background(pal.hover)
				}
				cnt.Children(func() {
					symbol(c, "person.2", 13, pal.muted)
					ui.Text(c, number(p.members)).TextColor(pal.muted).FontSize(12.5).FontWeight(550).MaxLines(1)
				})
				if cnt.Clicked() {
					a.selectPanel("会话信息")
				}
			}
		})
		if (a.pane.name == "话题" || a.pane.name == "阅读详情") && a.chat.width < 530 {
			if tool(c, "会话信息", "ellipsis.circle", false) {
				a.selectPanel("会话信息")
			}
			return
		}
		if a.live != nil {
			t := a.live.inbox[a.active]
			if a.live.loading == a.active {
				ui.Text(c, "同步中…").FontSize(12).TextColor(pal.muted)
			} else if !a.chat.older && t.next != "" && a.chat.match == "" {
				b := ui.ButtonBase(c).Label("加载更早消息").Height(28).PaddingX(8).Radius(6)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() { ui.Text(c, "更早消息").FontSize(12).TextColor(pal.blue) })
				if b.Clicked() {
					a.fetch(t.next)
				}
			}
			if tool(c, "刷新消息", "arrow.clockwise", false) {
				a.fetch("")
			}
		}
		if a.chat.firstUnread != "" && tool(c, "定位首条未读", "envelope.badge", false) {
			a.chat.jump = a.chat.firstUnread
			a.chat.find = ""
			a.chat.searching = false
		}
		if p.members > 1 && a.canManageGroups() && tool(c, "邀请成员", "person.badge.plus", false) {
			a.selectPanel("会话信息")
			a.pane.groupEd.inviting = true
			a.pane.groupEd.inviteQuery = ""
			a.pane.groupEd.inviteHits = nil
			a.pane.groupEd.invitePicked = nil
			a.pane.groupEd.notice = ""
		}
		if tool(c, "会话附件", "folder", false) {
			a.selectPanel("会话附件")
		}
		if tool(c, "会话信息", "ellipsis.circle", false) {
			a.selectPanel("会话信息")
		}
		if tool(c, "查找当前会话 ⌘F", "magnifyingglass", a.chat.searching) {
			a.chat.searching = !a.chat.searching
			a.chat.find = ""
			if a.chat.searching {
				a.chat.findField.Focus(c)
			}
		}
		if !a.canCloudPin() && a.remotePin(a.active) > 0 && !p.pinned {
			ui.Box(c).Size(30, 30).Center().Tooltip("已在飞书置顶，在飞书中管理").Label("飞书已置顶").Children(func() { symbol(c, "pin.fill", 15, pal.blue) })
			return
		}
		isPinned := a.pinned(a.active)
		if !a.canCloudPin() {
			isPinned = p.pinned
		}
		name, icon := "置顶会话", "pin"
		if isPinned {
			name, icon = "取消置顶", "pin.fill"
		}
		if a.live != nil && !a.canCloudPin() {
			name += "（仅本机）"
		}
		if tool(c, name, icon, isPinned) {
			a.toggleChatPin(a.active)
		}
	})
	if a.chat.searching {
		a.inChatSearchBar(c)
	}
}
