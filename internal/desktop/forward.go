package desktop

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type forwardTarget struct {
	chatID      string
	userID      string
	name        string
	remote      bool
	chatType    int
	keys        []string
	confirmed   int
	sent        bool
	commentKey  string
	commentSent bool
}

func (ft forwardTarget) key() string {
	if ft.chatID != "" {
		return "c:" + ft.chatID
	}
	return "u:" + ft.userID
}

type forwardRemoteSearch struct {
	lastQuery    string
	pendingQuery string
	due          time.Time
	gen          uint64
	loading      bool
	err          string
	items        []protocol.SearchResult
}

type forwardPlan struct {
	sourceChat     string
	dest           string
	dests          []forwardTarget
	comment        string
	commentKey     string
	commentSent    bool
	messagesSent   bool
	rows           []im.Message
	keys           []string
	merge, pending bool
	confirmed      int
	warning        string
}

func (f *forwardPlan) attempted() bool {
	if f == nil {
		return false
	}
	if len(f.keys) > 0 || f.messagesSent || f.commentSent {
		return true
	}
	for _, t := range f.dests {
		if len(t.keys) > 0 || t.sent || t.confirmed > 0 || t.commentSent {
			return true
		}
	}
	return false
}

func (f *forwardPlan) sourceChatID() string {
	if f == nil {
		return ""
	}
	if f.sourceChat != "" {
		return f.sourceChat
	}
	if len(f.rows) > 0 {
		return f.rows[0].ChatID
	}
	return ""
}

func (f *forwardPlan) allMessagesDelivered() bool {
	if f == nil {
		return false
	}
	if f.messagesSent {
		return true
	}
	if len(f.dests) == 0 {
		return false
	}
	for _, t := range f.dests {
		if !t.sent {
			return false
		}
	}
	return true
}

func forwardSourceChanged(orig, cur im.Message) bool {
	if orig.Removed != cur.Removed ||
		orig.Type != cur.Type ||
		orig.Content != cur.Content ||
		orig.Updated != cur.Updated {
		return true
	}
	if !reflect.DeepEqual(orig.Attachment, cur.Attachment) ||
		!reflect.DeepEqual(orig.Fragments, cur.Fragments) ||
		!reflect.DeepEqual(orig.Share, cur.Share) ||
		!reflect.DeepEqual(orig.Record, cur.Record) {
		return true
	}
	return false
}

func (a *App) canWriteRemote() bool {
	return a.live != nil && a.live.actions != nil && !a.live.writeBlocked && a.live.account.CanSend && a.live.account.ID != ""
}

func (a *App) toggleForwardTarget(target forwardTarget) {
	k := target.key()
	if i := slices.IndexFunc(a.pane.forwardTargets, func(t forwardTarget) bool { return t.key() == k }); i >= 0 {
		a.pane.forwardTargets = slices.Delete(a.pane.forwardTargets, i, i+1)
		return
	}
	if len(a.pane.forwardTargets) >= 20 {
		a.problem = "单次最多同时转发给 20 个会话"
		return
	}
	a.pane.forwardTargets = append(a.pane.forwardTargets, target)
}

func (a *App) hasForwardTarget(k string) bool {
	return slices.ContainsFunc(a.pane.forwardTargets, func(t forwardTarget) bool { return t.key() == k })
}

func (a *App) scheduleForwardRemoteSearch(c *ui.Context) {
	if a.live == nil {
		return
	}
	src, ok := a.live.api.(remoteSearchSource)
	if !ok {
		return
	}
	q := strings.TrimSpace(a.pane.query)
	fs := &a.pane.forwardSearch
	if q == "" {
		*fs = forwardRemoteSearch{}
		return
	}
	if q != fs.pendingQuery {
		fs.pendingQuery = q
		fs.err = ""
		fs.due = c.Now().Add(400 * time.Millisecond)
		c.After(400 * time.Millisecond)
		return
	}
	if q == fs.lastQuery {
		return
	}
	now := c.Now()
	if fs.due.IsZero() {
		fs.due = now.Add(400 * time.Millisecond)
		c.After(400 * time.Millisecond)
		return
	}
	if now.Before(fs.due) {
		c.After(fs.due.Sub(now))
		return
	}
	fs.lastQuery = q
	fs.due = time.Time{}
	fs.gen++
	gen := fs.gen
	fs.loading = true
	fs.err = ""
	l := a.live
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		items, err := src.Search(ctx, q, 12)
		return func() {
			if a.pane.name != "转发" || a.pane.forwardSearch.gen != gen {
				return
			}
			a.pane.forwardSearch.loading = false
			if err != nil {
				l.observeAccess(err)
				a.pane.forwardSearch.err = "搜索更多联系人失败"
				a.pane.forwardSearch.items = nil
				return
			}
			var filtered []protocol.SearchResult
			for _, it := range items {
				if it.Kind == protocol.SearchUser || it.Kind == protocol.SearchBot || it.Kind == protocol.SearchGroup {
					filtered = append(filtered, it)
				}
			}
			a.pane.forwardSearch.items = filtered
		}
	})
}

func (a *App) prepareForward(dest string) {
	if len(a.selection.rows) == 0 || !a.writable(dest) || !a.writable(a.active) {
		return
	}
	name := dest
	chatType := im.Direct
	if p := a.people[dest]; p != nil {
		if p.name != "" {
			name = p.name
		}
		if p.members > 1 {
			chatType = im.Group
		}
	}
	a.prepareForwardTargets([]forwardTarget{{chatID: dest, name: name, chatType: chatType}})
}

func (a *App) prepareForwardTargets(targets []forwardTarget) {
	if len(a.selection.rows) == 0 || len(targets) == 0 || !a.writable(a.active) {
		return
	}
	for _, t := range targets {
		if t.remote {
			if !a.canWriteRemote() {
				a.problem = "当前账号不可转发到远端会话"
				return
			}
			continue
		}
		if t.chatID != "" && !a.writable(t.chatID) {
			return
		}
	}
	f := &forwardPlan{
		sourceChat: a.active,
		dest:       targets[0].chatID,
		dests:      slices.Clone(targets),
		merge:      a.pane.merge && len(a.selection.rows) > 1,
	}
	for _, src := range a.selection.rows {
		m, err := a.db.Get(src.ChatID, src.ID)
		if err != nil || src.ChatID != a.active || m.Removed || a.actionBusy(m) {
			a.problem = "原消息不可用，请重新选择"
			return
		}
		f.rows = append(f.rows, m)
	}
	a.problem = ""
	a.pane.forward = f
}

func (a *App) forwardPreviewText(m im.Message) string {
	if m.Attachment != nil && m.Attachment.Name != "" {
		if m.Attachment.Image {
			return "[图片] " + m.Attachment.Name
		}
		return "[文件] " + m.Attachment.Name
	}
	if text := strings.TrimSpace(m.Content); text != "" {
		return text
	}
	if ex := strings.TrimSpace(a.excerpt(m)); ex != "" {
		return ex
	}
	return im.Placeholder(m.Type)
}

func (a *App) confirmForward(c *ui.Context) {
	f := a.pane.forward
	pal := colors(c)
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		if len(f.dests) <= 1 && f.dest != "" && a.people[f.dest] != nil {
			a.chatAvatar(c, f.dest, 42, true)
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, "发送给").FontSize(12).TextColor(pal.muted)
				ui.Text(c, a.people[f.dest].name).FontWeight(600).FontSize(16).MaxLines(1).TextColor(pal.ink)
			})
		} else {
			names := make([]string, 0, len(f.dests))
			for _, t := range f.dests {
				names = append(names, cmp.Or(t.name, t.chatID, t.userID))
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				title := "发送给 " + number(len(f.dests)) + " 个会话"
				if len(f.dests) == 1 {
					title = "发送给"
				}
				ui.Text(c, title).FontSize(12).TextColor(pal.muted)
				ui.Text(c, strings.Join(names, "、")).FontWeight(600).FontSize(15).MaxLines(2).TextColor(pal.ink)
			})
		}
		if !f.pending && !f.attempted() && action(c, "更换会话") {
			a.pane.forward = nil
		}
	})
	if a.pane.forward == nil {
		return
	}
	mode := "逐条转发"
	if f.merge {
		mode = "合并转发"
	}
	ui.Text(c, mode+" · "+number(len(f.rows))+" 条消息").TextColor(pal.muted).FontSize(13)
	ui.Scroll(c).Grow(1).MinHeight(0).Gap(8).Children(func() {
		for _, m := range f.rows {
			ui.Column(c.Key(ref(m))).Shrink(0).Padding(13, 16).Radius(10).Gap(6).Background(pal.sidebar).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.senderName(m)).FontSize(13).FontWeight(550).TextColor(pal.ink).MaxLines(1)
					ui.Text(c, a.stamp(m.Created)).FontSize(12).TextColor(pal.muted)
				})
				ui.Text(c, a.forwardPreviewText(m)).FontSize(14).TextColor(pal.ink).MaxLines(4)
			})
		}
	})
	if !f.pending && !f.commentSent {
		ui.TextInputBase(c.Key("fwd-comment"), &f.comment).Label("转发附言").
			Placeholder("给对方留言（可选）").PlaceholderColor(pal.muted).
			Padding(8, 11).FontSize(13.5).Background(pal.sidebar).Radius(8)
	}
	if f.warning != "" {
		ui.Text(c, f.warning).FontSize(13).TextColor(pal.draft)
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		hint := "将发送到所选会话"
		if a.live == nil {
			hint = "仅在本机预览"
		}
		if f.pending {
			hint = "正在转发…"
		}
		ui.Text(c, hint).FontSize(12).TextColor(pal.muted).MinWidth(0).MaxLines(1)
		ui.Spacer(c)
		if f.pending {
			return
		}
		if f.attempted() && f.dest != "" && a.people[f.dest] != nil && action(c, "查看目标会话") {
			a.choose(f.dest)
			return
		}
		if action(c, "取消") {
			if a.live != nil && a.live.retryForward == f {
				a.live.retryForward = nil
			}
			a.selectPanel("")
			return
		}
		label := "确认转发"
		if len(f.keys) > 0 || f.messagesSent {
			label = "重试未确认消息"
		}
		b := ui.ButtonBase(c.Key(label)).Label(label).Height(32).Radius(8).Shrink(0).PaddingX(14).Background(pal.primary)
		b.Children(func() { ui.Text(c, label).FontSize(13).FontWeight(550).TextColor(white) })
		if b.Clicked() {
			a.submitForward()
		}
	})
}

func (a *App) submitForward() {
	f := a.pane.forward
	if f == nil || f.pending || len(f.rows) == 0 {
		return
	}
	targets := f.dests
	if len(targets) == 0 && f.dest != "" {
		targets = []forwardTarget{{chatID: f.dest}}
	}
	if len(targets) == 0 || !a.writable(a.active) {
		f.warning = "当前会话不可写"
		return
	}
	var ids []string
	if !f.allMessagesDelivered() {
		for _, m := range f.rows {
			row, err := a.db.Get(m.ChatID, m.ID)
			if err != nil || m.ChatID != a.active || row.Removed || forwardSourceChanged(m, row) {
				f.warning = "原消息已变更，请返回重新选择"
				return
			}
			ids = append(ids, m.ID)
		}
	}
	comment := strings.TrimSpace(f.comment)
	l := a.live
	if l == nil {
		var lastDest string
		for _, t := range targets {
			if t.chatID == "" || a.forwardLocalRows(f.rows, t.chatID, f.merge, comment) != nil {
				f.warning = "转发失败，请检查原消息"
				return
			}
			lastDest = t.chatID
		}
		if lastDest != "" {
			_ = a.refresh()
			_ = a.open(lastDest)
		}
		return
	}
	if l.forwarding || (l.retryForward != nil && l.retryForward != f) {
		return
	}
	// Preserve exact idempotent single-chat retry flow when forwarding to one known chat.
	if len(targets) == 1 && targets[0].chatID != "" && l.inbox[targets[0].chatID] != nil {
		f.dest = targets[0].chatID
		if !a.writable(f.dest) {
			f.warning = "当前会话不可写"
			return
		}
		if !f.messagesSent && len(f.keys) == 0 {
			n := len(ids)
			if f.merge {
				n = 1
			}
			f.keys = make([]string, n)
			for i := range f.keys {
				f.keys[i] = rand.Text()
			}
		}
		if comment != "" && f.commentKey == "" {
			f.commentKey = rand.Text()
		}
		l.retryForward = nil
		f.pending, l.forwarding = true, true
		f.warning = ""
		chat, keys, merge := l.inbox[f.dest].chat, slices.Clone(f.keys), f.merge
		needMsgs := !f.messagesSent
		commentKey := f.commentKey
		needComment := comment != "" && !f.commentSent
		lookup, _ := l.api.(chatLookup)
		l.job(func() func() {
			ctx, cancel := context.WithTimeout(l.ctx, 30*time.Second)
			defer cancel()
			var sent []string
			var err error
			if needMsgs {
				sent, err = l.actions.ForwardWithKeys(ctx, chat, ids, merge, keys)
			}
			msgsOK := !needMsgs || (err == nil && len(sent) == len(keys))
			var commentErr error
			if msgsOK && needComment {
				_, commentErr = l.api.Send(ctx, chat, commentKey, "", comment)
			}
			var freshChat protocol.Chat
			if msgsOK && (!needComment || commentErr == nil) && lookup != nil {
				freshChat, _ = lookup.ChatByID(ctx, chat.ID)
			}
			return func() {
				if err != nil {
					l.observeAccess(err)
				}
				if commentErr != nil {
					l.observeAccess(commentErr)
				}
				f.pending, l.forwarding = false, false
				if len(sent) > 0 || (msgsOK && needComment && commentErr == nil) {
					if t := l.inbox[chat.ID]; t != nil {
						t.chat.HasMessages = true
						if freshChat.ID == chat.ID && freshChat.Position > t.chat.Position {
							t.chat.Position = freshChat.Position
						}
					}
					a.refreshInbox()
				}
				if msgsOK {
					f.messagesSent = true
					if !needComment || commentErr == nil {
						if needComment {
							f.commentSent = true
						}
						a.selection.clear()
						if a.pane.forward == f {
							a.choose(chat.ID)
						}
						return
					}
					f.warning = "消息已转发，但附言发送失败，点重试可仅补发附言"
					l.retryForward = f
					return
				}
				if !merge && len(sent) < len(keys) {
					f.confirmed += len(sent)
					f.rows = f.rows[len(sent):]
					f.keys = f.keys[len(sent):]
				}
				if a.pane.forward == f {
					a.selection.rows = slices.Clone(f.rows)
				}
				for _, m := range f.rows {
					if current, e := a.db.Get(m.ChatID, m.ID); e != nil || current.Removed {
						l.problem = "原消息不可用，请核对目标会话"
						return
					}
				}
				f.warning = "已确认 " + number(f.confirmed) + " 条，剩余 " + number(len(f.rows)) + " 条未确认。请先核对目标会话。"
				l.retryForward = f
			}
		})
		return
	}

	// Multi-target or remote-contact forward.
	l.retryForward = nil
	f.pending, l.forwarding = true, true
	f.warning = ""
	selfID := l.account.ID
	merge := f.merge
	opener, hasOpener := l.api.(directChatOpener)
	lookup, _ := l.api.(chatLookup)
	keyCount := len(ids)
	if merge {
		keyCount = 1
	}
	for i := range targets {
		if !targets[i].sent && len(targets[i].keys) != keyCount {
			targets[i].keys = make([]string, keyCount)
			for j := range targets[i].keys {
				targets[i].keys[j] = rand.Text()
			}
			targets[i].confirmed = 0
		}
		if comment != "" && targets[i].commentKey == "" {
			targets[i].commentKey = rand.Text()
		}
	}
	f.dests = targets
	resolvedChats := make([]protocol.Chat, len(targets))
	for i, t := range targets {
		if t.chatID != "" && l.inbox[t.chatID] != nil {
			resolvedChats[i] = l.inbox[t.chatID].chat
		}
	}
	work := slices.Clone(targets)
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 45*time.Second)
		defer cancel()
		var okCount int
		var failedNames []string
		var commentFailed []string
		var firstOKChat protocol.Chat
		var firstOKPeer string
		var accessErr error
		deliveredDest := map[string]bool{}
		for i := range work {
			t := &work[i]
			if t.sent && (comment == "" || t.commentSent) {
				if t.chatID != "" {
					deliveredDest[t.chatID] = true
					if firstOKChat.ID == "" {
						firstOKChat = resolvedChats[i]
						if firstOKChat.ID == "" {
							firstOKChat = protocol.Chat{ID: t.chatID, Name: t.name, SelfID: selfID, Type: cmp.Or(t.chatType, im.Direct)}
						}
						firstOKPeer = t.userID
					}
				}
				okCount++
				continue
			}
			chat := resolvedChats[i]
			if chat.ID == "" {
				cid := t.chatID
				if cid == "" && t.userID != "" && hasOpener {
					opened, err := opener.OpenDirectChat(ctx, t.userID)
					if err != nil {
						if errors.Is(err, protocol.ErrAccount) || errors.Is(err, protocol.ErrReadOnly) {
							accessErr = err
							break
						}
					} else {
						cid = opened
						t.chatID = opened
					}
				}
				if cid == "" {
					failedNames = append(failedNames, cmp.Or(t.name, t.userID))
					continue
				}
				chatType := t.chatType
				if chatType == 0 {
					chatType = im.Direct
				}
				chat = protocol.Chat{ID: cid, Name: t.name, SelfID: selfID, Type: chatType, PeerID: t.userID}
			}
			if deliveredDest[chat.ID] {
				t.sent = true
				t.commentSent = true
				okCount++
				continue
			}
			if !t.sent {
				reqIDs := ids
				reqKeys := t.keys
				if !merge && t.confirmed > 0 && t.confirmed < len(ids) && t.confirmed < len(t.keys) {
					reqIDs = ids[t.confirmed:]
					reqKeys = t.keys[t.confirmed:]
				}
				sent, err := l.actions.ForwardWithKeys(ctx, chat, reqIDs, merge, reqKeys)
				if err != nil || len(sent) != len(reqKeys) {
					if !merge && len(sent) > 0 && t.confirmed+len(sent) <= len(t.keys) {
						t.confirmed += len(sent)
					}
					if err != nil && (errors.Is(err, protocol.ErrAccount) || errors.Is(err, protocol.ErrReadOnly)) {
						accessErr = err
						break
					}
					failedNames = append(failedNames, cmp.Or(t.name, chat.Name, chat.ID))
					continue
				}
				t.confirmed = len(t.keys)
				t.sent = true
			}
			if comment != "" && !t.commentSent {
				if _, err := l.api.Send(ctx, chat, t.commentKey, "", comment); err != nil {
					if errors.Is(err, protocol.ErrAccount) || errors.Is(err, protocol.ErrReadOnly) {
						accessErr = err
						break
					}
					commentFailed = append(commentFailed, cmp.Or(t.name, chat.Name, chat.ID))
					continue
				}
				t.commentSent = true
			}
			deliveredDest[chat.ID] = true
			okCount++
			if firstOKChat.ID == "" {
				firstOKChat = chat
				firstOKPeer = t.userID
			}
		}
		if len(failedNames) == 0 && len(commentFailed) == 0 && accessErr == nil && firstOKChat.ID != "" {
			if lookup != nil {
				if fresh, err := lookup.ChatByID(ctx, firstOKChat.ID); err == nil && fresh.ID == firstOKChat.ID {
					if fresh.Name == "" || fresh.Name == fresh.ID {
						fresh.Name = cmp.Or(firstOKChat.Name, fresh.Name)
					}
					if fresh.PeerID == "" {
						fresh.PeerID = firstOKPeer
					}
					firstOKChat = fresh
				}
			}
			firstOKChat.HasMessages = true
		}
		return func() {
			f.pending, l.forwarding = false, false
			f.dests = work
			if accessErr != nil {
				l.observeAccess(accessErr)
				f.warning = "当前账号无权限或登录已失效，转发已中止"
				return
			}
			if okCount > 0 {
				a.refreshInbox()
			}
			if len(failedNames) == 0 && len(commentFailed) == 0 {
				a.selection.clear()
				if firstOKChat.ID != "" {
					if t := l.inbox[firstOKChat.ID]; t != nil {
						t.chat.HasMessages = true
						if firstOKChat.Position > t.chat.Position {
							t.chat.Position = firstOKChat.Position
						}
					} else {
						a.ensureLiveChatEntry(firstOKChat, firstOKPeer, firstOKChat.Name)
					}
				}
				if a.pane.forward == f {
					if firstOKChat.ID != "" && a.people[firstOKChat.ID] != nil {
						a.choose(firstOKChat.ID)
					} else {
						a.selectPanel("")
					}
				}
				return
			}
			var parts []string
			if len(failedNames) > 0 {
				parts = append(parts, "转发失败："+strings.Join(failedNames, "、"))
			}
			if len(commentFailed) > 0 {
				parts = append(parts, "附言未送达："+strings.Join(commentFailed, "、"))
			}
			f.warning = "已完成 " + number(okCount) + "/" + number(len(work)) + " 个会话（" + strings.Join(parts, "；") + "），点确认转发可仅重试未完成项"
			l.retryForward = f
		}
	})
}

// The retry keeps the original client IDs while the user checks the destination.
func (a *App) forwardNotice(c *ui.Context) {
	f := a.live.retryForward
	destName := f.dest
	if len(f.dests) > 1 {
		destName = number(len(f.dests)) + " 个会话"
	} else {
		if len(f.dests) == 1 {
			destName = cmp.Or(f.dests[0].name, f.dests[0].chatID, f.dests[0].userID, f.dest)
		}
		if p := a.people[f.dest]; p != nil && p.name != "" {
			destName = p.name
		}
	}
	msg := "转发给 " + destName + " 的 " + number(len(f.rows)) + " 条消息未确认"
	if f.messagesSent && !f.commentSent && strings.TrimSpace(f.comment) != "" {
		msg = "转发给 " + destName + " 的附言未送达"
	}
	ui.Row(c).Margin(8, 18).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, msg).MinWidth(0).Grow(1).MaxLines(1).FontSize(13).TextColor(colors(c).muted)
		if action(c, "查看转发") {
			if src := f.sourceChatID(); src != "" {
				a.choose(src)
			}
			a.selectPanel("转发")
			a.selection.rows = slices.Clone(f.rows)
			a.pane.forward = f
		}
		if tool(c, "放弃重试", "xmark", false) {
			a.live.retryForward = nil
		}
	})
}
