package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *App) selectPanel(name string) {
	if name != "" {
		a.input.dismissPicker()
	}
	if a.pane.name == "转发" && (!a.selection.multi || a.pane.forward != nil && a.pane.forward.attempted()) {
		a.selection.clear()
	}
	if a.pane.name == "话题" {
		a.closeTopic()
	}
	// MyGo keeps pointers to list inputs until the current frame finishes.
	// Swap the panel rather than zeroing a list while it handles a click.
	a.pane = &panelState{name: name}
	if name == "偏好设置" {
		a.media.cleanup = ""
	}
	switch name {
	case "会话附件":
		a.loadLibrary()
	case "我的收藏":
		for _, k := range a.stars {
			if m, err := a.db.Get(k.Chat, k.ID); err == nil && !m.Removed {
				a.pane.files = append(a.pane.files, m)
			}
		}
	}
}

func (a *App) panelView(c *ui.Context) {
	pal := colors(c)
	name := a.pane.name
	ui.Column(c.Key(name)).Grow(1).MinHeight(0).Padding(18, 24).Gap(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			if name == "个人资料" && a.pane.profileReturn != "" && tool(c, "返回列表", "chevron.left", false) {
				a.backFromProfile()
			}
			ui.Text(c, name).FontSize(18).FontWeight(650).TextColor(pal.ink)
			ui.Spacer(c)
			if tool(c, "关闭面板", "xmark", false) {
				a.selectPanel("")
			}
		})
		if name != a.pane.name {
			return
		}
		if a.live == nil {
			switch name {
			case "阅读详情":
				a.receiptView(c)
				return
			case "通讯录":
				a.peopleList(c, false)
				return
			case "个人资料":
				a.profileView(c)
				return
			}
		}
		if name == "新建群聊" {
			a.newGroupView(c)
			return
		}
		if name == "聊天记录" {
			a.recordView(c)
			return
		}
		if name == "会话附件" {
			a.libraryView(c)
			return
		}
		if name == "偏好设置" {
			a.settings(c)
			return
		}
		if name == "转发" {
			if a.pane.forward != nil {
				a.confirmForward(c)
				return
			}
			if a.live != nil && a.live.retryForward != nil {
				a.forwardNotice(c)
				return
			}
			if a.live != nil && a.live.forwarding {
				ui.Text(c, "有消息正在转发，请稍候").TextColor(pal.muted)
				return
			}
			ui.Text(c, "已选 "+number(len(a.selection.rows))+" 条消息，选择会话后可预览").TextColor(pal.muted).FontSize(13)
			if len(a.selection.rows) > 1 {
				ui.Row(c).Gap(8).Children(func() {
					for i, label := range []string{"逐条转发", "合并转发"} {
						active := (i == 1) == a.pane.merge
						b := ui.ButtonBase(c.Key(label)).Label(label).Height(32).Radius(7).PaddingX(12).Gap(5).Background(pal.sidebar)
						if active {
							b.Background(pal.selected)
						}
						b.Children(func() {
							if active {
								symbol(c, "checkmark", 11, pal.blue)
							}
							ui.Text(c, label).FontSize(13).TextColor(pal.ink)
						})
						if b.Clicked() {
							a.pane.merge = i == 1
						}
					}
				})
			}
		}
		if name == "会话信息" {
			a.info(c)
			return
		}
		ui.TextInputBase(c.Key("filter"), &a.pane.query).Label("筛选列表").Placeholder("搜索" + name).Padding(10).FontSize(14).Background(pal.sidebar).Radius(8)
		if name == "转发" {
			a.scheduleForwardRemoteSearch(c)
		}
		if a.problem != "" {
			ui.Text(c, a.problem).TextColor(pal.muted)
		}
		ui.Scroll(c).Grow(1).MinHeight(0).Gap(5).Children(func() {
			count := 0
			if name == "转发" {
				seenChat := map[string]bool{}
				seenPeer := map[string]bool{}
				for _, chat := range a.chats {
					if isThreadFeedID(chat.ID) || !a.writable(chat.ID) {
						continue
					}
					seenChat[chat.ID] = true
					if uid, _, _ := a.directChatPeer(chat.ID); uid != "" {
						seenPeer[uid] = true
					}
					p := a.people[chat.ID]
					chatName := chat.Name
					if p != nil && p.name != "" {
						chatName = p.name
					}
					if !contains(chatName+" "+chat.Name, a.pane.query) {
						continue
					}
					count++
					target := forwardTarget{chatID: chat.ID, name: chatName, chatType: chat.Type}
					checked := a.hasForwardTarget(target.key())
					ui.Row(c.Key("fwd-row-"+chat.ID)).Height(50).Shrink(0).AlignItems(ui.Center).Gap(4).Children(func() {
						ckIcon := "circle"
						if checked {
							ckIcon = "checkmark.circle.fill"
						}
						if tool(c, "多选转发 "+chat.ID, ckIcon, checked) {
							a.toggleForwardTarget(target)
						}
						b := ui.ButtonBase(c.Key(chat.ID)).Label("转发给 " + chatName).Height(50).Grow(1).MinWidth(0).Justify(ui.Start).PaddingX(10).Gap(12).Radius(8).AlignItems(ui.Center)
						if b.Hovered() {
							b.Background(pal.hover)
						}
						b.Children(func() {
							a.chatAvatar(c, chat.ID, 32, true)
							ui.Text(c, chatName).FontSize(14).TextColor(pal.ink).MaxLines(1)
						})
						if b.Clicked() {
							if len(a.pane.forwardTargets) > 0 {
								a.toggleForwardTarget(target)
							} else {
								a.prepareForward(chat.ID)
							}
						}
					})
				}
				if a.live != nil && strings.TrimSpace(a.pane.query) != "" {
					if a.pane.forwardSearch.loading {
						ui.Text(c, "正在搜索更多联系人与群聊…").FontSize(12).TextColor(pal.muted).Padding(4, 10)
					} else if a.pane.forwardSearch.err != "" {
						ui.Row(c).AlignItems(ui.Center).Padding(4, 10).Children(func() {
							ui.Text(c, a.pane.forwardSearch.err).FontSize(12).TextColor(pal.muted)
							ui.Spacer(c)
							if action(c, "重试搜索") {
								a.pane.forwardSearch.lastQuery = ""
								a.pane.forwardSearch.err = ""
								a.pane.forwardSearch.due = c.Now()
							}
						})
					}
					for _, it := range a.pane.forwardSearch.items {
						var target forwardTarget
						if it.Kind == "group" {
							if seenChat[it.ID] {
								continue
							}
							target = forwardTarget{chatID: it.ID, name: it.Title, remote: true, chatType: 2}
						} else {
							if seenPeer[it.ID] {
								continue
							}
							target = forwardTarget{userID: it.ID, name: it.Title, remote: true, chatType: 1}
						}
						if target.name == "" {
							target.name = it.ID
						}
						count++
						checked := a.hasForwardTarget(target.key())
						ui.Row(c.Key("fwd-rem-"+target.key())).Height(48).Shrink(0).AlignItems(ui.Center).Gap(4).Children(func() {
							ckIcon := "circle"
							if checked {
								ckIcon = "checkmark.circle.fill"
							}
							if tool(c, "多选远端 "+target.key(), ckIcon, checked) {
								a.toggleForwardTarget(target)
							}
							b := ui.ButtonBase(c.Key("rem-"+target.key())).Label("远端转发 " + target.name).Height(48).Grow(1).MinWidth(0).Justify(ui.Start).PaddingX(10).Gap(10).Radius(8).AlignItems(ui.Center)
							if b.Hovered() {
								b.Background(pal.hover)
							}
							b.Children(func() {
								ic := "person.circle"
								if it.Kind == "group" {
									ic = "person.3"
								}
								symbol(c, ic, 22, pal.blue)
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, target.name).FontSize(13.5).TextColor(pal.ink).MaxLines(1)
									if it.Summary != "" && it.Summary != target.name {
										ui.Text(c, it.Summary).FontSize(11.5).TextColor(pal.muted).MaxLines(1)
									}
								})
								ui.Text(c, "飞书").FontSize(11).TextColor(pal.muted)
							})
							if b.Clicked() {
								if len(a.pane.forwardTargets) > 0 {
									a.toggleForwardTarget(target)
								} else {
									a.prepareForwardTargets([]forwardTarget{target})
								}
							}
						})
					}
				}
			} else {
				for _, m := range a.pane.files {
					title := a.excerpt(m)
					if m.Attachment != nil && m.Attachment.Name != "" {
						title = m.Attachment.Name
					}
					if !contains(m.ChatName+" "+m.SenderName+" "+title, a.pane.query) {
						continue
					}
					count++
					ui.Row(c.Key(ref(m))).Height(66).Shrink(0).Gap(10).AlignItems(ui.Center).Radius(8).PaddingX(10).Background(pal.sidebar).Children(func() {
						b := ui.ButtonBase(c).Label("查看来源 " + m.ID).Grow(1).MinWidth(0).AlignItems(ui.Start)
						b.Children(func() {
							ui.Column(c).MinWidth(0).Gap(5).Children(func() {
								ui.Text(c, title).MaxLines(1).FontSize(14).TextColor(pal.ink)
								ui.Text(c, m.ChatName+" · "+a.stamp(m.Created)).FontSize(12).TextColor(pal.muted)
							})
						})
						if b.Clicked() {
							if a.people[m.ChatID] != nil {
								if a.open(m.ChatID) == nil {
									a.chat.jump = m.ID
								}
							} else {
								a.problem = "该收藏所属会话尚未加载，请在左侧搜索或加载更多会话后查看"
							}
						}
						if f := a.asset(m); f != nil {
							if tool(c, "查看附件 "+m.ID, "eye", false) {
								a.showAsset(f)
							}
							if tool(c, "保存附件 "+m.ID, "square.and.arrow.down", false) {
								a.saveAsset(f)
							}
						}
						if name == "我的收藏" && tool(c, "取消收藏 "+m.ID, "star.fill", true) {
							a.unstar(m)
							a.selectPanel(name)
						}
					})
				}
			}
			if count == 0 {
				ui.Text(c, "暂无匹配的内容").TextColor(pal.muted).AlignSelf(ui.Center).MarginY(50)
			}
		})
		if name == "转发" && len(a.pane.forwardTargets) > 0 {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(10, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.rule).Children(func() {
				ui.Text(c, "已选 "+number(len(a.pane.forwardTargets))+" 个会话").FontSize(13).TextColor(pal.muted)
				ui.Spacer(c)
				if action(c, "清空已选") {
					a.pane.forwardTargets = nil
				}
				next := ui.ButtonBase(c.Key("fwd-multi-next")).Label("下一步转发").Height(32).PaddingX(14).Radius(8).Background(pal.primary)
				next.Children(func() {
					ui.Text(c, "下一步（"+number(len(a.pane.forwardTargets))+"）").FontSize(13).FontWeight(550).TextColor(white)
				})
				if next.Clicked() {
					a.prepareForwardTargets(a.pane.forwardTargets)
				}
			})
		}
	})
}
func (a *App) info(c *ui.Context) {
	pal := colors(c)
	p := a.people[a.active]
	scope := "免打扰"
	if a.live != nil && !a.canCloudMute() {
		scope = "本机免打扰"
	}
	label := "开启" + scope
	if p.muted {
		label = "关闭" + scope
	}
	ui.Row(c).Gap(8).Wrap().Children(func() {
		if action(c, label) {
			a.toggleChatMute(a.active)
		}
		if a.live != nil && !a.prefs.AutoRead {
			wlLabel := "加入自动已读白名单"
			if a.inAutoReadWhitelist(a.active) {
				wlLabel = "已开启自动已读 ✓"
			}
			if action(c, wlLabel) {
				a.toggleAutoReadWhitelist(a.active)
			}
		}
		if action(c, "会话附件") {
			a.selectPanel("会话附件")
		}
	})
	if p.members == 1 {
		if a.live == nil {
			if who, ok := colleagueByChat(a.active); ok && action(c, "查看个人资料") {
				a.showProfile(who)
			}
		} else if uid, name, av := a.directChatPeer(a.active); uid != "" {
			anchorKey := "info-peer-" + a.active
			b := ui.ButtonBase(c.Key(anchorKey)).Label("查看个人资料").Height(32).PaddingX(12).Radius(8).Background(pal.control).Center()
			if b.Hovered() {
				b.Background(pal.controlHover)
			}
			b.Children(func() { ui.Text(c, "查看个人资料").FontSize(13.5).FontWeight(550).TextColor(pal.controlText) })
			if b.Clicked() {
				a.toggleProfilePopover(anchorKey, uid, name, av)
			}
			a.attachProfilePopover(c, b, anchorKey)
		}
	}
	if p.members > 1 {
		a.groupManageSection(c)
		if p.description != "" {
			ui.Text(c, p.description).FontSize(14).TextColor(pal.muted).MaxLines(2)
		}
		if p.announcement != "" {
			ui.Text(c, "群公告").FontWeight(600).TextColor(pal.ink)
			ui.Text(c, p.announcement).Selectable().FontSize(14).TextColor(pal.ink).Padding(12).Background(pal.sidebar).Radius(8).MaxLines(5)
		}
		if a.live == nil {
			a.peopleList(c, true)
			return
		}
		a.memberList(c)
		a.groupLeaveFooter(c)
	}
}

func (a *App) settings(c *ui.Context) {
	pal := colors(c)
	ui.Scroll(c).Grow(1).Gap(10).Children(func() {
		usage := func() {
			ui.Text(c, "本地附件已使用 "+sizeLabel(a.media.used)+" / 512 MiB").TextColor(pal.muted).FontSize(13)
			if a.live == nil && action(c, "模拟收到新消息") {
				a.sampleArrival("lin")
			}
			if a.Notify != nil && action(c, "测试系统通知") {
				a.Notify(AppName, "系统通知已开启，新消息会在这里提醒你", func() {})
			}
		}
		if c.Theme().Dark {
			ui.Column(c).PaddingX(15).Radius(11).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
				a.preferenceRows(c)
			})
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(usage)
		} else {
			a.preferenceRows(c)
			usage()
		}
		a.autoReadWhitelistSettings(c)
		a.triggerSettings(c)
		a.cacheSettings(c)
		a.diskCacheSettings(c)
		a.animationSettings(c)
		a.accountSettings(c)
		sendHint := "Enter 发送（Shift+Enter 换行）"
		if a.prefs.CmdEnterToSend {
			sendHint = "⌘Enter 发送（Enter 换行）"
		}
		newHint := "⌘N  通讯录"
		if a.live != nil {
			newHint = "⌘N  新建群聊"
		}
		ui.Text(c, strings.Join([]string{newHint + "      ⌘K  全局搜索      ⌘F  会话查找      ⌥↓  下条未读      ⌘,  偏好设置", sendHint + " · 在消息或会话上点右键查看操作；空输入框按 ↑ 可快速编辑上一条消息。", "开启后台运行后，关窗隐藏，点击 Dock 图标恢复。⌘Q 退出。"}, "\n")).FontSize(13).LineHeight(1.7).TextColor(pal.muted)
	})
}

func (a *App) preferenceRows(c *ui.Context) {
	pal := colors(c)
	dark := c.Theme().Dark
	for _, opt := range []struct {
		label string
		v     *bool
	}{{"系统通知", &a.prefs.Alerts}, {"通知显示消息预览", &a.prefs.NotifyPreview}, {"群聊仅提醒 @我", &a.prefs.GroupMentionsOnly}, {"自动标记已读", &a.prefs.AutoRead}, {"后台运行", &a.prefs.Background}, {"⌘Enter 发送", &a.prefs.CmdEnterToSend}, {"紧凑消息间距", &a.prefs.Compact}, {"深色外观", &a.prefs.Dark}} {
		row := ui.Row(c).AlignItems(ui.Center)
		if dark {
			row.Height(45).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule)
		}
		row.Children(func() {
			ui.Text(c, opt.label).TextColor(pal.ink).FontSize(14)
			ui.Spacer(c)
			if opt.label == "深色外观" {
				fb := ui.ButtonBase(c.Key("follow-system-theme")).Label("外观跟随系统").Height(26).PaddingX(8).Radius(6).Shrink(0)
				fbCol := pal.muted
				if a.prefs.FollowSystemTheme {
					fb.Background(pal.selected)
					fbCol = pal.blue
				} else if fb.Hovered() {
					fb.Background(pal.hover)
				}
				fb.Children(func() { ui.Text(c, "跟随系统").FontSize(12).FontWeight(550).TextColor(fbCol) })
				if fb.Clicked() {
					a.prefs.FollowSystemTheme = !a.prefs.FollowSystemTheme
					if a.prefs.FollowSystemTheme && a.SystemDark != nil {
						a.prefs.Dark = a.SystemDark()
					}
				}
			}
			prev := *opt.v
			label := "开启"
			if *opt.v {
				label = "关闭"
			}
			if dark {
				ui.Switch(c.Key(opt.label), opt.v).Label(label + opt.label)
			} else if action(c, label+opt.label) {
				*opt.v = !*opt.v
			}
			if opt.label == "深色外观" && *opt.v != prev {
				a.prefs.FollowSystemTheme = false
			}
		})
	}
	botGateRow := ui.Row(c).AlignItems(ui.Center)
	if dark {
		botGateRow.Height(45).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule)
	}
	botGateRow.Children(func() {
		ui.Text(c, "允许本机 AI 值守回复").TextColor(pal.ink).FontSize(14).Tooltip("开启后允许本机 feijian-bot 自动引用回复，重启飞简自动关闭")
		ui.Spacer(c)
		on := a.botReplyGate
		label := "开启"
		if on {
			label = "关闭"
		}
		if dark {
			ui.Switch(c.Key("bot-reply-gate"), &on).Label(label + "允许本机 AI 值守回复")
		} else if action(c, label+"允许本机 AI 值守回复") {
			on = !on
		}
		if on != a.botReplyGate {
			a.SetBotReplyGate(on)
		}
	})
	a.windowShortcutRow(c)
	fontRow := ui.Row(c).AlignItems(ui.Center).Gap(12)
	if dark {
		fontRow.Height(45)
	}
	fontRow.Children(func() {
		ui.Text(c, "消息字号").FontSize(14).TextColor(pal.ink)
		ui.Spacer(c)
		if tool(c, "减小字号", "minus", false) {
			a.prefs.Font = max(-2, a.prefs.Font-1)
		}
		ui.Text(c, number(15+a.prefs.Font)).TextColor(pal.ink)
		if tool(c, "增大字号", "plus", false) {
			a.prefs.Font = min(7, a.prefs.Font+1)
		}
	})
}

func (a *App) animationSettings(c *ui.Context) {
	pal := colors(c)
	autoAnim := !a.prefs.PauseAnimations
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "聊天区自动播放动图").TextColor(pal.ink).FontSize(14)
		ui.Spacer(c)
		label := "开启"
		if autoAnim {
			label = "关闭"
		}
		if c.Theme().Dark {
			ui.Switch(c.Key("聊天区自动播放动图"), &autoAnim).Label(label + "聊天区自动播放动图")
		} else if action(c, label+"聊天区自动播放动图") {
			autoAnim = !autoAnim
		}
	})
	a.prefs.PauseAnimations = !autoAnim
}

func (a *App) accountSettings(c *ui.Context) {
	if a.live == nil || a.Logout == nil {
		return
	}
	pal := colors(c)
	name := a.live.account.Name
	if name == "" {
		name = a.live.account.ID
	}
	ui.Row(c.Key("account-settings")).Padding(10, 14).Gap(8).Radius(10).Background(pal.sidebar).Border(1, pal.rule).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, "当前登录账号："+name).FontSize(13.5).FontWeight(600).TextColor(pal.ink).MaxLines(1)
			ui.Text(c, "退出后会清除本机登录凭证并打开扫码登录窗").FontSize(12).TextColor(pal.muted).MaxLines(1)
		})
		if !a.pane.confirmLogout {
			if action(c, "退出登录 / 切换账号") {
				a.pane.confirmLogout = true
			}
		} else {
			if action(c, "取消") {
				a.pane.confirmLogout = false
			}
			confirm := ui.ButtonBase(c.Key("confirm-logout")).Label("确认退出账号").Height(30).PaddingX(12).Radius(7).Background(pal.danger)
			confirm.Children(func() { ui.Text(c, "确认退出").FontSize(13).FontWeight(550).TextColor(white) })
			if confirm.Clicked() {
				a.pane.confirmLogout = false
				a.Logout()
			}
		}
	})
}

func (a *App) autoReadWhitelistSettings(c *ui.Context) {
	pal := colors(c)
	ui.Column(c).Padding(12, 14).Gap(8).Radius(10).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
		if a.prefs.AutoRead {
			ui.Text(c, "自动标记已读：已全局开启").FontSize(13.5).FontWeight(600).TextColor(pal.ink)
			ui.Text(c, "打开会话或在前台聚焦该会话收到新消息时，会自动向飞书发送已读回执；窗口在后台或失焦时不会误标已读。").FontSize(12).TextColor(pal.muted).LineHeight(1.45)
			return
		}
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "自动已读白名单（"+number(len(a.prefs.AutoReadWhitelist))+"）").FontSize(13.5).FontWeight(600).TextColor(pal.ink)
			ui.Spacer(c)
			ui.Text(c, "全局关闭时，仅对白名单会话自动已读").FontSize(12).TextColor(pal.muted)
		})
		if len(a.prefs.AutoReadWhitelist) == 0 {
			ui.Text(c, "暂无白名单。可在左侧会话右键或「会话信息」中一键添加，或在下方搜索添加。").FontSize(12).TextColor(pal.muted).LineHeight(1.45)
		} else {
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for _, id := range slices.Clone(a.prefs.AutoReadWhitelist) {
					name := id
					if p := a.people[id]; p != nil && p.name != "" {
						name = p.name
					}
					b := ui.ButtonBase(c.Key("wl-rm-"+id)).Label("移出白名单 " + name).Tooltip("点击移出自动已读白名单").
						Height(26).PaddingX(9).Radius(13).Background(pal.selected).AlignItems(ui.Center).Gap(4)
					b.Children(func() {
						ui.Text(c, name).FontSize(12.5).FontWeight(550).TextColor(pal.blue)
						symbol(c, "xmark", 10, pal.blue)
					})
					if b.Clicked() {
						a.toggleAutoReadWhitelist(id)
					}
				}
			})
		}
		ui.TextInputBase(c.Key("wl-search"), &a.pane.query).Label("搜索添加自动已读白名单").Placeholder("搜索会话名快速加入白名单…").
			FontSize(13).Padding(7, 9).Radius(7).Background(pal.canvas).Border(1, pal.rule).PlaceholderColor(pal.muted).WidthPercent(100)
		q := strings.ToLower(strings.TrimSpace(a.pane.query))
		if q != "" {
			shown := 0
			for _, row := range a.chats {
				if shown >= 6 || isThreadFeedID(row.ID) || a.inAutoReadWhitelist(row.ID) {
					continue
				}
				name := row.Name
				if p := a.people[row.ID]; p != nil && p.name != "" {
					name = p.name
				}
				if !strings.Contains(strings.ToLower(name), q) {
					continue
				}
				shown++
				b := ui.ButtonBase(c.Key("wl-add-"+row.ID)).Label("加入白名单 " + name).Height(34).Shrink(0).PaddingX(8).Radius(7).
					Justify(ui.Start).AlignItems(ui.Center).Gap(8)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					a.chatAvatar(c, row.ID, 24, true)
					ui.Text(c, name).FontSize(13).TextColor(pal.ink).Grow(1).MinWidth(0).MaxLines(1)
					symbol(c, "plus.circle", 14, pal.blue)
				})
				if b.Clicked() {
					a.toggleAutoReadWhitelist(row.ID)
					a.pane.query = ""
				}
			}
			if shown == 0 {
				ui.Text(c, "没有找到可添加的会话").FontSize(12).TextColor(pal.muted)
			}
		}
	})
}
