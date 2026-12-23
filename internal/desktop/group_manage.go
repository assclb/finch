package desktop

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

type groupManager interface {
	CreateGroupChat(context.Context, string, string, []string) (string, error)
	AddChatMembers(context.Context, string, []string) error
	RemoveChatMembers(context.Context, string, []string) error
	UpdateGroupChat(context.Context, string, protocol.GroupChatPatch) error
}

type groupEditorState struct {
	editing       bool
	name          string
	description   string
	announcement  string
	saving        bool
	notice        string
	isErr         bool
	inviting      bool
	inviteQuery   string
	inviteLastQ   string
	inviteDue     time.Time
	inviteLoading bool
	inviteHits    []protocol.SearchResult
	invitePicked  []colleague
	kickTarget    colleague
	memberList    ui.ListState
	confirmLeave  bool
}

type newGroupState struct {
	name      string
	desc      string
	query     string
	lastQuery string
	due       time.Time
	loading   bool
	hits      []protocol.SearchResult
	picked    []colleague
	creating  bool
	notice    string
}

func (a *App) canManageGroups() bool {
	if a.live == nil || !a.live.account.CanSend || a.live.writeBlocked {
		return false
	}
	_, ok := a.live.api.(groupManager)
	return ok
}

func (a *App) localDirectCandidates(query string, exclude map[string]bool) []colleague {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []colleague
	seen := map[string]bool{}
	add := func(id string, t *thread) bool {
		if t == nil || t.selfChat() || t.peerID == "" || seen[t.peerID] || exclude[t.peerID] {
			return false
		}
		p := a.people[id]
		if p == nil || p.members != 1 {
			return false
		}
		name := cmp.Or(a.members.people[t.peerID].Name, p.name)
		if q != "" && !strings.Contains(strings.ToLower(name), q) {
			return false
		}
		seen[t.peerID] = true
		out = append(out, colleague{id: t.peerID, name: name})
		return len(out) >= 12
	}
	// Walk chats in stable recency order so the candidate list never shuffles on redraw.
	for _, row := range a.chats {
		if add(row.ID, a.live.inbox[row.ID]) {
			return out
		}
	}
	if len(out) < 12 && len(a.live.inbox) > len(a.chats) {
		rest := make([]string, 0, len(a.live.inbox))
		for id := range a.live.inbox {
			rest = append(rest, id)
		}
		slices.Sort(rest)
		for _, id := range rest {
			if add(id, a.live.inbox[id]) {
				break
			}
		}
	}
	return out
}

func (a *App) searchUsersDebounced(c *ui.Context, query string, lastQ *string, due *time.Time, loading *bool, hits *[]protocol.SearchResult) {
	q := strings.TrimSpace(query)
	if q == "" {
		*lastQ, *due, *loading, *hits = "", time.Time{}, false, nil
		return
	}
	src, ok := a.live.api.(remoteSearchSource)
	if !ok {
		return
	}
	if q == *lastQ {
		return
	}
	now := c.Now()
	if due.IsZero() {
		*due = now.Add(350 * time.Millisecond)
		c.After(350 * time.Millisecond)
		return
	}
	if now.Before(*due) {
		c.After(due.Sub(now))
		return
	}
	*lastQ = q
	*due = time.Time{}
	*loading = true
	l := a.live
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		raw, err := src.Search(ctx, q, 15)
		return func() {
			*loading = false
			if err != nil {
				*hits = nil
				return
			}
			var users []protocol.SearchResult
			for _, r := range raw {
				if r.Kind == protocol.SearchUser || r.Kind == protocol.SearchBot {
					users = append(users, r)
				}
			}
			*hits = users
		}
	})
}

func (a *App) newGroupView(c *ui.Context) {
	pal := colors(c)
	st := &a.pane.newGroup
	if a.live == nil || !a.canManageGroups() {
		ui.Text(c, "当前连接暂不支持新建群聊").FontSize(13).TextColor(pal.muted)
		return
	}

	ui.Column(c).Grow(1).MinHeight(0).Gap(12).Children(func() {
		ui.TextInputBase(c.Key("ng-name"), &st.name).Label("群名称").Placeholder("群名称（可选，留空由飞书自动命名）").
			FontSize(14).Padding(9, 11).Radius(8).Background(pal.sidebar).PlaceholderColor(pal.muted).WidthPercent(100)
		ui.TextInputBase(c.Key("ng-desc"), &st.desc).Label("群简介").Placeholder("群简介（可选）").
			FontSize(13.5).Padding(8, 11).Radius(8).Background(pal.sidebar).PlaceholderColor(pal.muted).WidthPercent(100)

		// Selected member chips
		if len(st.picked) > 0 {
			ui.Row(c.Key("ng-picked")).Wrap().Gap(6).Children(func() {
				for i, who := range st.picked {
					b := ui.ButtonBase(c.Key("ng-pick-"+who.id)).Label("移除 " + who.name).Height(26).PaddingX(9).Radius(13).
						Background(pal.selected).AlignItems(ui.Center).Gap(4).KeepFocus()
					b.Children(func() {
						ui.Text(c, who.name).FontSize(12.5).TextColor(pal.blue).FontWeight(550)
						symbol(c, "xmark", 10, pal.blue)
					})
					if b.Clicked() {
						st.picked = slices.Delete(st.picked, i, i+1)
					}
				}
			})
		}

		// Search colleagues
		ui.TextInputBase(c.Key("ng-query"), &st.query).Label("搜索群成员").Placeholder("搜索同事或机器人加入群聊…").
			FontSize(13.5).Padding(9, 11).Radius(8).Background(pal.sidebar).PlaceholderColor(pal.muted).WidthPercent(100)
		a.searchUsersDebounced(c, st.query, &st.lastQuery, &st.due, &st.loading, &st.hits)

		pickedSet := map[string]bool{a.live.account.ID: true}
		for _, w := range st.picked {
			pickedSet[w.id] = true
		}

		ui.Scroll(c.Key("ng-list")).Grow(1).MinHeight(0).Gap(2).Children(func() {
			if st.loading {
				ui.Text(c.Key("ng-loading"), "正在搜索飞书通讯录…").FontSize(12.5).TextColor(pal.muted).MarginY(8)
			}
			shown := 0
			if strings.TrimSpace(st.query) != "" {
				for _, hit := range st.hits {
					if pickedSet[hit.ID] {
						continue
					}
					pickedSet[hit.ID] = true
					shown++
					if a.pickCandidateRow(c, hit.ID, hit.Title, hit.Summary, a.members.people[hit.ID].AvatarURL) {
						st.picked = append(st.picked, colleague{id: hit.ID, name: hit.Title})
					}
				}
			}
			for _, cand := range a.localDirectCandidates(st.query, pickedSet) {
				shown++
				if a.pickCandidateRow(c, cand.id, cand.name, "最近单聊", a.members.people[cand.id].AvatarURL) {
					st.picked = append(st.picked, cand)
					pickedSet[cand.id] = true
				}
			}
			if shown == 0 && !st.loading {
				ui.Text(c.Key("ng-empty"), "输入姓名搜索同事，或从最近联系人中选择").FontSize(12.5).TextColor(pal.muted).MarginY(14).AlignSelf(ui.Center)
			}
		})

		if st.notice != "" {
			ui.Text(c, st.notice).FontSize(12.5).TextColor(pal.danger)
		}

		disabled := st.creating || len(st.picked) == 0
		label := "创建群聊"
		if len(st.picked) > 0 {
			label = "创建群聊（" + number(len(st.picked)) + " 人）"
		}
		if st.creating {
			label = "创建中…"
		}
		btn := ui.ButtonBase(c).Label("创建群聊").Height(36).WidthPercent(100).Radius(8).Center().Disabled(disabled)
		bg, fg := pal.primary, white
		if disabled {
			bg, fg = pal.disabled, pal.disabledText
		} else if btn.Hovered() {
			bg = pal.primaryHover
		}
		btn.Background(bg).Children(func() {
			ui.Text(c, label).FontSize(14).FontWeight(600).TextColor(fg)
		})
		if !disabled && btn.Clicked() {
			a.submitCreateGroup(st)
		}
	})
}

func (a *App) pickCandidateRow(c *ui.Context, id, name, sub, avatar string) bool {
	pal := colors(c)
	b := ui.ButtonBase(c.Key("cand-"+id)).Label("选择 " + name).Height(44).Shrink(0).Justify(ui.Start).AlignItems(ui.Center).Gap(10).PaddingX(8).Radius(8)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		a.avatar(c, id, name, avatar, 30, false)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(13.5).FontWeight(550).MaxLines(1)
			if sub != "" {
				ui.Text(c, sub).FontSize(11.5).TextColor(pal.muted).MaxLines(1)
			}
		})
		symbol(c, "plus.circle", 15, pal.blue)
	})
	return b.Clicked()
}

func (a *App) submitCreateGroup(st *newGroupState) {
	mgr, ok := a.live.api.(groupManager)
	if !ok || len(st.picked) == 0 {
		return
	}
	ids := make([]string, 0, len(st.picked))
	for _, w := range st.picked {
		ids = append(ids, w.id)
	}
	name, desc := strings.TrimSpace(st.name), strings.TrimSpace(st.desc)
	st.creating, st.notice = true, ""
	l := a.live
	selfID := l.account.ID
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 15*time.Second)
		defer cancel()
		chatID, err := mgr.CreateGroupChat(ctx, name, desc, ids)
		var chat protocol.Chat
		if err == nil {
			if lookup, ok := l.api.(chatLookup); ok {
				if fetched, e := lookup.ChatByID(ctx, chatID); e == nil && fetched.ID != "" {
					chat = fetched
				}
			}
			if chat.ID == "" {
				chat = protocol.Chat{
					ID:          chatID,
					Name:        cmp.Or(name, "新群聊"),
					Description: desc,
					SelfID:      selfID,
					Type:        im.Group,
					Members:     len(ids) + 1,
					Owner:       selfID,
				}
			}
		}
		return func() {
			st.creating = false
			if err != nil {
				l.observeAccess(err)
				st.notice = "创建群聊失败，请稍后重试"
				return
			}
			a.ensureLiveChatEntry(chat, "", chat.Name)
			a.selectPanel("")
			a.choose(chat.ID)
		}
	})
}

func (a *App) groupManageSection(c *ui.Context) {
	if a.live == nil || !a.canManageGroups() {
		return
	}
	p := a.people[a.active]
	if p == nil || p.members <= 1 {
		return
	}
	pal := colors(c)
	ed := &a.pane.groupEd

	ui.Row(c).Gap(8).Wrap().Children(func() {
		if !ed.editing {
			if action(c, "编辑群信息") {
				ed.editing = true
				ed.name = p.name
				ed.description = p.description
				ed.announcement = p.announcement
				ed.notice = ""
			}
		}
		if a.PickFiles != nil {
			if _, canUpload := a.live.api.(mediaSender); canUpload && action(c, "更换群头像") {
				a.changeGroupAvatar(a.active)
			}
		}
		if action(c, "邀请成员") {
			ed.inviting = !ed.inviting
			ed.inviteQuery = ""
			ed.inviteHits = nil
			ed.invitePicked = nil
		}
	})

	if ed.notice != "" {
		col := pal.muted
		if ed.isErr {
			col = pal.danger
		}
		ui.Text(c, ed.notice).FontSize(12.5).TextColor(col)
	}

	if ed.editing {
		ui.Column(c).Padding(12).Gap(8).Radius(10).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
			ui.Text(c, "群名称").FontSize(12).TextColor(pal.muted)
			ui.TextInputBase(c.Key("ed-gname"), &ed.name).Label("编辑群名称").FontSize(14).Padding(7, 9).Radius(6).Background(pal.canvas).Border(1, pal.rule).WidthPercent(100)
			ui.Text(c, "群简介").FontSize(12).TextColor(pal.muted)
			ui.TextAreaBase(c.Key("ed-gdesc"), &ed.description).Label("编辑群简介").FontSize(13.5).Lines(2, 3).Padding(6, 9).Radius(6).Background(pal.canvas).Border(1, pal.rule).WidthPercent(100)
			ui.Text(c, "群公告").FontSize(12).TextColor(pal.muted)
			ui.TextAreaBase(c.Key("ed-gann"), &ed.announcement).Label("编辑群公告").FontSize(13.5).Lines(2, 4).Padding(6, 9).Radius(6).Background(pal.canvas).Border(1, pal.rule).WidthPercent(100)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if action(c, "取消") {
					ed.editing = false
				}
				saveLabel := "保存修改"
				if ed.saving {
					saveLabel = "保存中…"
				}
				if !ed.saving && action(c, saveLabel) {
					a.saveGroupEdit(a.active, ed)
				}
			})
		})
	}

	if ed.inviting {
		a.groupInviteBox(c, ed)
	}

	if ed.kickTarget.id != "" {
		ui.Row(c).Padding(8, 10).Gap(8).Radius(8).Background(pal.sidebar).Border(1, pal.rule).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "移出「"+ed.kickTarget.name+"」？").FontSize(13).TextColor(pal.ink).Grow(1).MinWidth(0)
			if action(c, "取消") {
				ed.kickTarget = colleague{}
			}
			if action(c, "确认移出") {
				target := ed.kickTarget
				ed.kickTarget = colleague{}
				a.kickGroupMember(a.active, target)
			}
		})
	}
}

func (a *App) groupInviteBox(c *ui.Context, ed *groupEditorState) {
	pal := colors(c)
	existing := map[string]bool{a.live.account.ID: true}
	for _, m := range a.groupMembers() {
		existing[m.id] = true
	}
	for _, w := range ed.invitePicked {
		existing[w.id] = true
	}
	ui.Column(c).Padding(10).Gap(8).Radius(10).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
		if len(ed.invitePicked) > 0 {
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for i, w := range ed.invitePicked {
					b := ui.ButtonBase(c.Key("inv-p-"+w.id)).Label("移除 " + w.name).Height(24).PaddingX(8).Radius(12).Background(pal.selected).AlignItems(ui.Center).Gap(4)
					b.Children(func() {
						ui.Text(c, w.name).FontSize(12).TextColor(pal.blue)
						symbol(c, "xmark", 9, pal.blue)
					})
					if b.Clicked() {
						ed.invitePicked = slices.Delete(ed.invitePicked, i, i+1)
					}
				}
			})
		}
		ui.TextInputBase(c.Key("inv-q"), &ed.inviteQuery).Label("搜索要邀请的成员").Placeholder("搜索同事添加到当前群…").
			FontSize(13).Padding(7, 9).Radius(6).Background(pal.canvas).Border(1, pal.rule).WidthPercent(100)
		a.searchUsersDebounced(c, ed.inviteQuery, &ed.inviteLastQ, &ed.inviteDue, &ed.inviteLoading, &ed.inviteHits)
		if ed.inviteLoading {
			ui.Text(c, "正在搜索…").FontSize(12).TextColor(pal.muted)
		}
		ui.Scroll(c.Key("inv-list")).Gap(2).MaxHeight(180).Children(func() {
			count := 0
			if strings.TrimSpace(ed.inviteQuery) != "" {
				for _, hit := range ed.inviteHits {
					if existing[hit.ID] || count >= 8 {
						continue
					}
					existing[hit.ID] = true
					count++
					if a.pickCandidateRow(c, hit.ID, hit.Title, hit.Summary, a.members.people[hit.ID].AvatarURL) {
						ed.invitePicked = append(ed.invitePicked, colleague{id: hit.ID, name: hit.Title})
					}
				}
			}
			for _, cand := range a.localDirectCandidates(ed.inviteQuery, existing) {
				if count >= 8 {
					break
				}
				count++
				if a.pickCandidateRow(c, cand.id, cand.name, "最近单聊", a.members.people[cand.id].AvatarURL) {
					ed.invitePicked = append(ed.invitePicked, cand)
					existing[cand.id] = true
				}
			}
			if count == 0 && !ed.inviteLoading {
				ui.Text(c, "输入姓名搜索同事，或从最近联系人中选择").FontSize(12).TextColor(pal.muted).MarginY(8)
			}
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if action(c, "收起") {
				ed.inviting = false
			}
			if len(ed.invitePicked) > 0 && action(c, "确认邀请（"+number(len(ed.invitePicked))+"）") {
				a.inviteGroupMembers(a.active, ed)
			}
		})
	})
}

func (a *App) groupLeaveFooter(c *ui.Context) {
	if a.live == nil || !a.canManageGroups() {
		return
	}
	p := a.people[a.active]
	if p == nil || p.members <= 1 {
		return
	}
	pal := colors(c)
	ed := &a.pane.groupEd
	ui.Box(c).Height(1).WidthPercent(100).Background(pal.rule)
	if !ed.confirmLeave {
		b := ui.ButtonBase(c).Label("退出群聊").Height(32).PaddingX(12).Radius(7).Border(1, pal.danger).Center()
		if b.Hovered() {
			b.Background(pal.hover)
		}
		b.Children(func() { ui.Text(c, "退出群聊").FontSize(13).FontWeight(550).TextColor(pal.danger) })
		if b.Clicked() {
			ed.confirmLeave = true
		}
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "确认退出当前群聊？").FontSize(13).TextColor(pal.danger).Grow(1).MinWidth(0)
		if action(c, "取消") {
			ed.confirmLeave = false
		}
		b := ui.ButtonBase(c).Label("确认退出").Height(30).PaddingX(12).Radius(7).Background(pal.danger).Center()
		b.Children(func() { ui.Text(c, "确认退出").FontSize(12.5).FontWeight(600).TextColor(white) })
		if b.Clicked() {
			ed.confirmLeave = false
			a.leaveGroupChat(a.active)
		}
	})
}

func (a *App) saveGroupEdit(chatID string, ed *groupEditorState) {
	mgr, ok := a.live.api.(groupManager)
	p := a.people[chatID]
	if !ok || p == nil {
		return
	}
	var patch protocol.GroupChatPatch
	name := strings.TrimSpace(ed.name)
	desc := strings.TrimSpace(ed.description)
	ann := ed.announcement
	if name != "" && name != p.name {
		patch.Name = &name
	}
	if desc != p.description {
		patch.Description = &desc
	}
	if ann != p.announcement {
		patch.Announcement = &ann
	}
	if patch.Name == nil && patch.Description == nil && patch.Announcement == nil {
		ed.editing = false
		return
	}
	ed.saving, ed.notice, ed.isErr = true, "", false
	l := a.live
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 12*time.Second)
		defer cancel()
		err := mgr.UpdateGroupChat(ctx, chatID, patch)
		return func() {
			ed.saving = false
			if err != nil {
				l.observeAccess(err)
				ed.notice, ed.isErr = "保存群信息失败，请确认权限后重试", true
				return
			}
			if patch.Name != nil {
				p.name = *patch.Name
				if t := l.inbox[chatID]; t != nil {
					t.chat.Name = *patch.Name
				}
				for i := range a.chats {
					if a.chats[i].ID == chatID {
						a.chats[i].Name = *patch.Name
						break
					}
				}
			}
			if patch.Description != nil {
				p.description = *patch.Description
				if t := l.inbox[chatID]; t != nil {
					t.chat.Description = *patch.Description
				}
			}
			if patch.Announcement != nil {
				p.announcement = *patch.Announcement
				if t := l.inbox[chatID]; t != nil {
					t.chat.Announcement = *patch.Announcement
				}
			}
			ed.editing = false
			ed.notice, ed.isErr = "群信息已更新", false
		}
	})
}

func (a *App) changeGroupAvatar(chatID string) {
	if a.PickFiles == nil || a.live == nil {
		return
	}
	mgr, ok := a.live.api.(groupManager)
	uploader, upOK := a.live.api.(mediaSender)
	t := a.live.inbox[chatID]
	if !ok || !upOK || t == nil {
		return
	}
	paths, err := a.PickFiles(true)
	if err != nil || len(paths) == 0 {
		return
	}
	path := paths[0]
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 10<<20 {
		a.pane.groupEd.notice, a.pane.groupEd.isErr = "请选择 10 MB 以内的图片作为群头像", true
		return
	}
	l := a.live
	chat := t.chat
	a.pane.groupEd.notice, a.pane.groupEd.isErr = "正在上传群头像…", false
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 20*time.Second)
		defer cancel()
		f, err := os.Open(path)
		if err != nil {
			return func() { a.pane.groupEd.notice, a.pane.groupEd.isErr = "无法读取所选图片", true }
		}
		defer f.Close()
		key, err := uploader.Upload(ctx, chat, im.Attachment{Name: filepath.Base(path), Size: info.Size(), Image: true}, f)
		if err == nil {
			err = mgr.UpdateGroupChat(ctx, chatID, protocol.GroupChatPatch{IconKey: &key})
		}
		var refreshed protocol.Chat
		if err == nil {
			if lookup, ok := l.api.(chatLookup); ok {
				refreshed, _ = lookup.ChatByID(ctx, chatID)
			}
		}
		return func() {
			if err != nil {
				l.observeAccess(err)
				a.pane.groupEd.notice, a.pane.groupEd.isErr = "更换群头像失败，请确认权限后重试", true
				return
			}
			if refreshed.AvatarURL != "" && l.inbox[chatID] != nil {
				l.inbox[chatID].chat.AvatarURL = refreshed.AvatarURL
			}
			a.pane.groupEd.notice, a.pane.groupEd.isErr = "群头像已更新", false
		}
	})
}

func (a *App) inviteGroupMembers(chatID string, ed *groupEditorState) {
	mgr, ok := a.live.api.(groupManager)
	if !ok || len(ed.invitePicked) == 0 {
		return
	}
	ids := make([]string, 0, len(ed.invitePicked))
	for _, w := range ed.invitePicked {
		ids = append(ids, w.id)
	}
	l := a.live
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 12*time.Second)
		defer cancel()
		err := mgr.AddChatMembers(ctx, chatID, ids)
		return func() {
			if err != nil {
				l.observeAccess(err)
				ed.notice, ed.isErr = "邀请成员失败，请确认权限后重试", true
				return
			}
			ed.inviting = false
			ed.invitePicked = nil
			ed.inviteQuery = ""
			ed.notice, ed.isErr = "已邀请 " + number(len(ids)) + " 位成员进群", false
			if p := a.people[chatID]; p != nil {
				p.members += len(ids)
			}
			delete(a.roster.chats, chatID)
			a.ensureChatRoster(chatID)
		}
	})
}

func (a *App) kickGroupMember(chatID string, target colleague) {
	mgr, ok := a.live.api.(groupManager)
	if !ok || target.id == "" {
		return
	}
	l := a.live
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 12*time.Second)
		defer cancel()
		err := mgr.RemoveChatMembers(ctx, chatID, []string{target.id})
		return func() {
			if err != nil {
				l.observeAccess(err)
				a.pane.groupEd.notice, a.pane.groupEd.isErr = "移出成员失败，请确认群管理权限", true
				return
			}
			if r := a.roster.chats[chatID]; r != nil {
				r.members = slices.DeleteFunc(r.members, func(m colleague) bool { return m.id == target.id })
			}
			if p := a.people[chatID]; p != nil && p.members > 2 {
				p.members--
			}
			a.pane.groupEd.notice, a.pane.groupEd.isErr = "已将「" + target.name + "」移出群聊", false
		}
	})
}

func (a *App) leaveGroupChat(chatID string) {
	mgr, ok := a.live.api.(groupManager)
	if !ok || a.live == nil || a.live.account.ID == "" {
		return
	}
	l := a.live
	selfID := l.account.ID
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 12*time.Second)
		defer cancel()
		err := mgr.RemoveChatMembers(ctx, chatID, []string{selfID})
		return func() {
			if err != nil {
				l.observeAccess(err)
				a.pane.groupEd.notice, a.pane.groupEd.isErr = "退出群聊失败，群主请先转让群主后再退群", true
				return
			}
			delete(a.roster.chats, chatID)
			a.removeChatLocally(chatID)
		}
	})
}

// Keep storage import used for future summary updates.
var _ = storage.ChatSummary{}
