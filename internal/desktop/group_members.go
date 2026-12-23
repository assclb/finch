package desktop

import (
	"cmp"
	"strconv"
	"strings"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func (a *App) canMention() bool {
	p := a.people[a.active]
	if p == nil || p.members < 2 {
		return false
	}
	if a.live == nil {
		return true
	}
	_, ok := a.live.api.(draftSender)
	return ok && a.live.canSend(a.active)
}

// Merge recent speakers in the current chat window with on-demand fetched
// group members so both recent participants and quiet members can be mentioned.
func (a *App) groupMembers() []colleague {
	if a.live == nil {
		return roster(a.active)
	}
	seen := map[string]bool{}

	var out []colleague
	for i := len(a.chat.messages) - 1; i >= 0; i-- {
		m := a.chat.messages[i]
		if m.ChatID != a.active || m.Removed || m.Type == im.SystemMessage || m.From == "" || seen[m.From] {
			continue
		}
		if m.From == a.live.account.ID && !validMentionID(m.From) {
			continue
		}
		seen[m.From] = true
		var name string
		if m.From == a.live.account.ID {
			name = strings.TrimSpace(cmp.Or(a.live.account.Name, a.members.people[m.From].Name, "我"))
		} else {
			name = strings.TrimSpace(a.senderName(m))
		}
		if name == "" || name == m.From {
			name = "成员"
		}

		out = append(out, colleague{id: m.From, name: name, team: m.From})
	}
	if r := a.roster.touch(a.active); r != nil {
		for _, who := range r.members {
			if who.id == "" || seen[who.id] {
				continue
			}
			seen[who.id] = true
			out = append(out, who)
		}
	}
	if selfID := a.live.account.ID; validMentionID(selfID) && !seen[selfID] {
		name := strings.TrimSpace(cmp.Or(a.live.account.Name, a.members.people[selfID].Name, "我"))
		out = append(out, colleague{id: selfID, name: name, team: selfID})
	}
	return out
}

// Account IDs disambiguate controls only. The outgoing text uses the name.
func (a *App) memberLabel(who colleague) string {
	if a.live != nil && who.id != mentionAll {
		return who.name + "（" + who.id + "）"
	}
	return who.name
}

func validMentionID(id string) bool {
	if id == mentionAll {
		return true
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func (a *App) memberList(c *ui.Context) {
	pal := colors(c)
	a.ensureChatRoster(a.active)
	people := a.groupMembers()
	loading, hasMore := a.rosterState(a.active)
	title := "群成员（" + number(len(people)) + "）"
	if a.live != nil {
		if _, hasSource := a.live.api.(chatMemberSource); !hasSource {
			title = "最近发言成员（" + number(len(people)) + "）"
		} else if p := a.people[a.active]; p != nil && p.members > 1 {
			title = "群成员（" + number(p.members) + "）"
		}
	}
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(pal.ink)
		ui.Spacer(c)
		if loading {
			ui.Text(c, "加载中…").FontSize(12).TextColor(pal.muted)
		}
		if a.canManageGroups() && !a.pane.groupEd.inviting && action(c, "+ 邀请") {
			a.pane.groupEd.inviting = true
			a.pane.groupEd.inviteQuery = ""
			a.pane.groupEd.inviteHits = nil
			a.pane.groupEd.invitePicked = nil
			a.pane.groupEd.notice = ""
		}
	})
	placeholder := "搜索群成员"
	if a.live != nil {
		if _, hasSource := a.live.api.(chatMemberSource); !hasSource {
			placeholder = "搜索已加载消息中的发言人"
		}
	}
	input := ui.TextInputBase(c.Key("speaker"), &a.pane.query).Label("搜索群成员").Placeholder(placeholder).FontSize(14).Padding(10).Radius(8).Background(pal.sidebar)
	if input.Changed() {
		a.pane.groupEd.memberList = ui.ListState{}
	}
	matched := make([]colleague, 0, len(people))
	for _, who := range people {
		if who.matches(a.pane.query) {
			matched = append(matched, who)
		}
	}
	if len(matched) == 0 {
		emptyText := "暂无匹配的群成员"
		if loading {
			emptyText = "正在加载群成员…"
		}
		ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, emptyText).FontSize(13).TextColor(pal.muted).MarginY(16)
		})
		return
	}
	showMore := hasMore && !loading
	total := len(matched)
	if showMore {
		total++
	}
	ui.List(c.Key("gm-list-"+a.pane.query), &a.pane.groupEd.memberList, total, func(i int) {
		if i == len(matched) {
			ui.Row(c.Key("gm-more")).Height(40).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if action(c, "加载更多成员") {
					a.loadMoreChatRoster(a.active)
				}
			})
			return
		}
		who := matched[i]
		ui.Row(c.Key(who.id)).Height(50).Shrink(0).AlignItems(ui.Center).Gap(8).Children(func() {
			anchorKey := "member-" + who.id
			b := ui.ButtonBase(c).Label("查看资料 " + a.memberLabel(who)).Height(48).MinWidth(0).Grow(1).Justify(ui.Start).AlignItems(ui.Center).Gap(10).PaddingX(6).Radius(8)
			if b.Hovered() {
				b.Background(pal.hover)
			}
			b.Children(func() {
				a.avatar(c, who.id, who.name, a.members.people[who.id].AvatarURL, 34, false)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, who.name).FontSize(14).FontWeight(550).MaxLines(1)
					if who.name != who.id {
						ui.Text(c, who.id).FontSize(12).TextColor(pal.muted).MaxLines(1)
					}
				})
			})
			if b.Clicked() {
				a.toggleProfilePopover(anchorKey, who.id, who.name, a.members.people[who.id].AvatarURL)
			}
			a.attachProfilePopover(c, b, anchorKey)
			if a.canMention() && validMentionID(who.id) && tool(c, "提及 "+a.memberLabel(who), "at", false) {
				a.appendMention(who)
			}
			if a.canManageGroups() && a.live != nil && who.id != a.live.account.ID && validMentionID(who.id) && tool(c, "移出 "+a.memberLabel(who), "person.badge.minus", false) {
				a.pane.groupEd.kickTarget = who
			}
		})
	}).Grow(1).MinHeight(0).Basis(0)
}

func selectedMentions(text string, mentions []im.Mention) []im.Mention {
	var out []im.Mention
	for _, m := range mentions {
		if strings.Contains(text, "@"+m.Name) {
			out = append(out, m)
		}
	}
	return out
}
