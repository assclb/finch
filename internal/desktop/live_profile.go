package desktop

import (
	"cmp"
	"context"
	"strings"
	"time"

	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type userProfileSource interface {
	UserProfile(context.Context, string) (protocol.Profile, error)
}

type profileCardState struct {
	anchorKey string
	userID    string
	name      string
	avatar    string
	loading   bool
	copied    bool
}

func (a *App) directChatPeer(chatID string) (userID, name, avatarURL string) {
	if a.live == nil {
		return "", "", ""
	}
	t := a.live.inbox[chatID]
	p := a.people[chatID]
	if t.selfChat() {
		id := a.live.account.ID
		prof := a.members.people[id]
		return id, cmp.Or(a.live.account.Name, prof.Name, "我"), cmp.Or(a.live.account.AvatarURL, prof.AvatarURL)
	}
	if p != nil && p.members == 1 && t.peerID != "" {
		prof := a.members.people[t.peerID]
		return t.peerID, cmp.Or(prof.Name, p.name, "成员"), cmp.Or(prof.AvatarURL, t.chat.AvatarURL)
	}
	return "", "", ""
}

func (a *App) toggleProfilePopover(anchorKey, userID, fallbackName, fallbackAvatar string) {
	userID = strings.TrimSpace(userID)
	if a.live == nil || userID == "" || anchorKey == "" {
		return
	}
	if a.profileCard.anchorKey == anchorKey {
		a.profileCard = profileCardState{}
		return
	}
	prof := a.members.people[userID]
	name := strings.TrimSpace(cmp.Or(prof.Name, fallbackName))
	if userID == a.live.account.ID {
		name = strings.TrimSpace(cmp.Or(name, a.live.account.Name, "我"))
	}
	if name == "" {
		name = "成员"
	}
	avatar := cmp.Or(prof.AvatarURL, fallbackAvatar)
	if userID == a.live.account.ID {
		avatar = cmp.Or(avatar, a.live.account.AvatarURL)
	}
	a.profileCard = profileCardState{
		anchorKey: anchorKey,
		userID:    userID,
		name:      name,
		avatar:    avatar,
	}

	source, hasBase := a.live.api.(profileSource)
	orgSource, hasOrg := a.live.api.(userProfileSource)
	if !hasBase && !hasOrg {
		return
	}
	needOrg := hasOrg && !prof.OrgLoaded
	l := a.live
	a.profileCard.loading = true
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		var baseProf protocol.Profile
		var hasBaseRes bool
		if hasBase {
			if profiles, err := source.Profiles(ctx, []string{userID}); err == nil {
				if p, ok := profiles[userID]; ok {
					baseProf, hasBaseRes = p, true
				}
			}
		}
		var orgProf protocol.Profile
		var hasOrgRes bool
		if needOrg {
			if p, err := orgSource.UserProfile(ctx, userID); err == nil {
				orgProf, hasOrgRes = p, true
			}
		}
		return func() {
			if a.profileCard.userID == userID {
				a.profileCard.loading = false
			}
			if !hasBaseRes && !hasOrgRes {
				return
			}
			if a.members.people == nil {
				a.members.people = make(map[string]protocol.Profile)
			}
			if len(a.members.people) >= 256 {
				if _, exists := a.members.people[userID]; !exists {
					for k := range a.members.people {
						if k != a.live.account.ID {
							delete(a.members.people, k)
							break
						}
					}
				}
			}
			merged := a.members.people[userID]
			if hasBaseRes {
				merged.Name = cmp.Or(baseProf.Name, merged.Name)
				merged.AvatarURL = cmp.Or(baseProf.AvatarURL, merged.AvatarURL)
				merged.EnName = cmp.Or(baseProf.EnName, merged.EnName)
				merged.Alias = cmp.Or(baseProf.Alias, merged.Alias)
				merged.Bio = cmp.Or(baseProf.Bio, merged.Bio)
				merged.Status = baseProf.Status
				merged.TimeZone = cmp.Or(baseProf.TimeZone, merged.TimeZone)
				merged.IsBot = baseProf.IsBot
			}
			if hasOrgRes {
				merged.OrgLoaded = true
				merged.Department = cmp.Or(orgProf.Department, merged.Department)
				merged.Tenant = cmp.Or(orgProf.Tenant, merged.Tenant)
				merged.Email = cmp.Or(orgProf.Email, merged.Email)
				merged.City = cmp.Or(orgProf.City, merged.City)
				merged.EmployeeID = cmp.Or(orgProf.EmployeeID, merged.EmployeeID)
				merged.LeaderName = cmp.Or(orgProf.LeaderName, merged.LeaderName)
				merged.Bio = cmp.Or(merged.Bio, orgProf.Bio)
				merged.Name = cmp.Or(merged.Name, orgProf.Name)
				merged.EnName = cmp.Or(merged.EnName, orgProf.EnName)
				merged.Alias = cmp.Or(merged.Alias, orgProf.Alias)
			}
			a.members.people[userID] = merged
			if a.profileCard.userID == userID {
				if merged.Name != "" {
					a.profileCard.name = merged.Name
				}
				if merged.AvatarURL != "" {
					a.profileCard.avatar = merged.AvatarURL
				}
			}
		}
	})
}

func (a *App) attachProfilePopover(c *ui.Context, anchor ui.Element, anchorKey string) {
	if a.live == nil || a.profileCard.anchorKey != anchorKey || a.profileCard.userID == "" {
		return
	}
	open := true
	pal := colors(c)
	card := a.profileCard
	prof := a.members.people[card.userID]
	name := cmp.Or(prof.Name, card.name, "成员")
	avatar := cmp.Or(prof.AvatarURL, card.avatar)
	isSelf := card.userID == a.live.account.ID
	if isSelf {
		name = cmp.Or(name, a.live.account.Name, "我")
		avatar = cmp.Or(avatar, a.live.account.AvatarURL)
	}

	ui.PopoverBase(c.Key("profile-pop-"+anchorKey), anchor, &open, func(panel ui.Element) {
		panel.Width(296).Margin(6, 0, 0, 0).Padding(16).Gap(12).Radius(12).
			Background(pal.canvas).Border(1, pal.rule).Shadow(0, 6, 22, 0, ui.RGBA(0, 0, 0, .18))

		// Top header: avatar + name + inline copy button + optional compact badge + subtitle + compact status pill
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			a.avatar(c, card.userID, name, avatar, 52, false)
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).AlignItems(ui.Start).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, name).FontSize(16).FontWeight(650).TextColor(pal.ink).Selectable().MaxLines(1)
					copyTip := "复制姓名"
					copyIcon := "doc.on.doc"
					copyCol := pal.muted
					if card.copied {
						copyTip = "已复制姓名"
						copyIcon = "checkmark"
						copyCol = pal.blue
					}
					copyBtn := ui.ButtonBase(c).Label("复制姓名").Tooltip(copyTip).Size(22, 22).Radius(5).Center()
					if copyBtn.Hovered() {
						copyBtn.Background(pal.hover)
					}
					copyBtn.Children(func() {
						symbol(c, copyIcon, 12, copyCol)
					})
					if copyBtn.Clicked() {
						c.Services().WriteClipboard(name)
						a.profileCard.copied = true
					}
					if isSelf {
						ui.Text(c, "本人").FontSize(11).FontWeight(550).TextColor(pal.blue).Padding(1, 6).Radius(4).Background(pal.selected)
					} else if prof.IsBot {
						ui.Text(c, "机器人").FontSize(11).FontWeight(550).TextColor(pal.blue).Padding(1, 6).Radius(4).Background(pal.selected)
					}
				})
				sub := ""
				if prof.Alias != "" && prof.Alias != name {
					sub = "备注：" + prof.Alias
				} else if prof.EnName != "" && !strings.EqualFold(prof.EnName, name) {
					sub = prof.EnName
				}
				if sub != "" {
					ui.Text(c, sub).FontSize(12.5).TextColor(pal.muted).MaxLines(1).Selectable()
				}
				if prof.Status != "" {
					ui.Text(c, prof.Status).FontSize(11.5).FontWeight(500).TextColor(pal.ink).
						Padding(2, 8).Radius(5).Background(pal.sidebar).Border(1, pal.rule).MaxLines(1)
				}
			})
		})

		// Compact details section (only shown if any org/bio/timezone field exists or loading)
		dept := prof.Department
		if prof.Tenant != "" && dept != "" && !strings.Contains(dept, prof.Tenant) {
			dept = prof.Tenant + " · " + dept
		} else if dept == "" {
			dept = prof.Tenant
		}
		hasDetails := dept != "" || prof.Email != "" || prof.EmployeeID != "" || prof.LeaderName != "" || prof.City != "" || prof.Bio != "" || prof.TimeZone != ""
		if hasDetails || card.loading {
			ui.Box(c).Height(1).WidthPercent(100).Background(pal.rule)
			ui.Column(c).Gap(7).Children(func() {
				if dept != "" {
					profileCompactRow(c, "部门", dept, 2)
				}
				if prof.Email != "" {
					profileCompactRow(c, "邮箱", prof.Email, 1)
				}
				if prof.EmployeeID != "" {
					profileCompactRow(c, "工号", prof.EmployeeID, 1)
				}
				if prof.LeaderName != "" {
					profileCompactRow(c, "上级", prof.LeaderName, 1)
				}
				if prof.City != "" {
					profileCompactRow(c, "地区", prof.City, 1)
				}
				if prof.Bio != "" {
					profileCompactRow(c, "签名", prof.Bio, 3)
				}
				if prof.TimeZone != "" {
					profileCompactRow(c, "时区", prof.TimeZone, 1)
				}
				if card.loading && !hasDetails {
					ui.Text(c, "正在加载资料…").FontSize(12).TextColor(pal.muted)
				}
			})
		}

		// Bottom action bar
		ui.Box(c).Height(1).WidthPercent(100).Background(pal.rule)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			sendLabel := "发消息"
			if isSelf {
				sendLabel = "发消息给自己"
			}
			sendBtn := ui.ButtonBase(c).Label(sendLabel).Height(32).Grow(1).PaddingX(12).Radius(7).
				Background(pal.primary).Center().Gap(5)
			if sendBtn.Hovered() {
				sendBtn.Background(pal.primaryHover)
			}
			sendBtn.Children(func() {
				symbol(c, "bubble.left.fill", 13, white)
				ui.Text(c, sendLabel).FontSize(13).FontWeight(550).TextColor(white)
			})
			if sendBtn.Clicked() {
				open = false
				uid, uname, uav := card.userID, name, avatar
				a.deferAction(c, func() {
					a.openDirectWithUser(uid, uname, uav)
				})
			}

			if p := a.people[a.active]; p != nil && p.members > 1 && a.canMention() && validMentionID(card.userID) {
				atBtn := ui.ButtonBase(c).Label("在群里 @" + name).Tooltip("在群里 @" + name).Height(32).PaddingX(10).Radius(7).
					Background(pal.sidebar).Border(1, pal.rule).Center()
				if atBtn.Hovered() {
					atBtn.Background(pal.hover)
				}
				atBtn.Children(func() {
					ui.Text(c, "@TA").FontSize(13).FontWeight(550).TextColor(pal.ink)
				})
				if atBtn.Clicked() {
					open = false
					a.appendMention(colleague{id: card.userID, name: name})
				}
			}
		})
	})

	if !open {
		a.profileCard = profileCardState{}
	}
}

func profileCompactRow(c *ui.Context, label, value string, maxLines int) {
	pal := colors(c)
	ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).Width(32).Shrink(0).FontSize(12).TextColor(pal.muted).LineHeight(1.4)
		ui.Text(c, value).Grow(1).MinWidth(0).FontSize(13).TextColor(pal.ink).LineHeight(1.4).MaxLines(maxLines).Selectable()
	})
}

func (a *App) deferAction(c *ui.Context, fn func()) {
	if fn == nil {
		return
	}
	a.deferred = append(a.deferred, fn)
	c.Invalidate()
}

func (a *App) flushDeferred() {
	if len(a.deferred) == 0 {
		return
	}
	queue := a.deferred
	a.deferred = nil
	for _, fn := range queue {
		fn()
	}
}

func (a *App) openDirectWithUser(userID, name, avatar string) {
	if a.live == nil || userID == "" {
		return
	}
	for id, t := range a.live.inbox {
		if userID == a.live.account.ID && t.selfChat() {
			a.choose(id)
			return
		}
		if t.peerID == userID && a.people[id] != nil && a.people[id].members == 1 {
			a.choose(id)
			return
		}
	}
	a.openRemoteResult(protocol.SearchResult{
		ID:        userID,
		Kind:      protocol.SearchUser,
		Title:     name,
		AvatarKey: avatar,
	})
}

func (a *App) clickableAvatar(c *ui.Context, anchorKey, userID, name, raw string, size float32) {
	if a.live == nil || userID == "" {
		a.avatar(c, userID, name, raw, size, false)
		return
	}
	b := ui.ButtonBase(c.Key("av-"+anchorKey)).Size(size, size).Shrink(0).Radius(size / 2).
		Label("打开名片 " + cmp.Or(name, "成员")).Tooltip("查看 " + cmp.Or(name, "成员") + " 的资料")
	b.Children(func() {
		a.avatar(c, userID, name, raw, size, false)
	})
	if b.Clicked() {
		a.toggleProfilePopover(anchorKey, userID, name, raw)
	}
	a.attachProfilePopover(c, b, anchorKey)
}
