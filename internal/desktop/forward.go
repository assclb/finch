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
	keys        []string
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
	lastQuery string
	due       time.Time
	loading   bool
	items     []protocol.SearchResult
}

type forwardPlan struct {
	dest           string
	dests          []forwardTarget
	comment        string
	rows           []im.Message
	keys           []string
	merge, pending bool
	confirmed      int
	warning        string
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
	fs.loading = true
	l := a.live
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		items, err := src.Search(ctx, q, 12)
		return func() {
			if a.pane.name != "转发" || a.pane.forwardSearch.lastQuery != q {
				return
			}
			a.pane.forwardSearch.loading = false
			if err != nil {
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
	if p := a.people[dest]; p != nil && p.name != "" {
		name = p.name
	}
	a.prepareForwardTargets([]forwardTarget{{chatID: dest, name: name}})
}

func (a *App) prepareForwardTargets(targets []forwardTarget) {
	if len(a.selection.rows) == 0 || len(targets) == 0 || !a.writable(a.active) {
		return
	}
	for _, t := range targets {
		if t.chatID != "" && !a.writable(t.chatID) {
			return
		}
	}
	f := &forwardPlan{dest: targets[0].chatID, dests: slices.Clone(targets), merge: a.pane.merge}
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
				ui.Text(c, "发送给 "+number(len(f.dests))+" 个会话").FontSize(12).TextColor(pal.muted)
				ui.Text(c, strings.Join(names, "、")).FontWeight(600).FontSize(15).MaxLines(2).TextColor(pal.ink)
			})
		}
		if !f.pending && len(f.keys) == 0 && action(c, "更换会话") {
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
				text := m.Content
				if m.Attachment != nil && m.Attachment.Name != "" {
					text = m.Attachment.Name
				}
				ui.Text(c, text).FontSize(14).TextColor(pal.ink).MaxLines(4)
			})
		}
	})
	if !f.pending {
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
		if len(f.keys) > 0 && f.dest != "" && action(c, "查看目标会话") {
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
		if len(f.keys) > 0 {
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
	for _, m := range f.rows {
		row, err := a.db.Get(m.ChatID, m.ID)
		if err != nil || m.ChatID != a.active || row.Removed || !reflect.DeepEqual(row, m) {
			f.warning = "原消息已变更，请返回重新选择"
			return
		}
		ids = append(ids, m.ID)
	}
	comment := strings.TrimSpace(f.comment)
	l := a.live
	if l == nil {
		for _, t := range targets {
			if t.chatID == "" || a.forwardLocal(t.chatID, f.merge) != nil {
				f.warning = "转发失败，请检查原消息"
				return
			}
			if comment != "" {
				if p := a.people[t.chatID]; p != nil {
					_ = a.echo(p, comment, nil, time.Now())
					_ = a.refresh()
					_ = a.open(t.chatID)
				}
			}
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
		if len(f.keys) == 0 {
			n := len(ids)
			if f.merge {
				n = 1
			}
			f.keys = make([]string, n)
			for i := range f.keys {
				f.keys[i] = rand.Text()
			}
		}
		l.retryForward = nil
		f.pending, l.forwarding = true, true
		f.warning = ""
		chat, keys, merge := l.inbox[f.dest].chat, f.keys, f.merge
		l.job(func() func() {
			ctx, cancel := context.WithTimeout(l.ctx, 30*time.Second)
			defer cancel()
			sent, err := l.actions.ForwardWithKeys(ctx, chat, ids, merge, keys)
			if err == nil && len(sent) == len(keys) && comment != "" {
				_, _ = l.api.Send(ctx, chat, rand.Text(), "", comment)
			}
			return func() {
				l.observeAccess(err)
				f.pending, l.forwarding = false, false
				success := err == nil && len(sent) == len(keys)
				if len(sent) > 0 {
					a.refreshInbox()
				}
				if success {
					if a.pane.forward == f {
						a.choose(chat.ID)
					}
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
	f.pending, l.forwarding = true, true
	f.warning = ""
	selfID := l.account.ID
	merge := f.merge
	opener, hasOpener := l.api.(directChatOpener)
	keyCount := len(ids)
	if merge {
		keyCount = 1
	}
	for i := range targets {
		if len(targets[i].keys) != keyCount {
			targets[i].keys = make([]string, keyCount)
			for j := range targets[i].keys {
				targets[i].keys[j] = rand.Text()
			}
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
		var firstOKChat string
		var accessErr error
		seenDest := map[string]bool{}
		for i := range work {
			t := &work[i]
			if t.sent && (comment == "" || t.commentSent) {
				if t.chatID != "" {
					seenDest[t.chatID] = true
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
				chat = protocol.Chat{ID: cid, Name: t.name, SelfID: selfID, Type: im.Direct}
			}
			if seenDest[chat.ID] {
				t.sent = true
				t.commentSent = true
				okCount++
				continue
			}
			seenDest[chat.ID] = true
			if !t.sent {
				sent, err := l.actions.ForwardWithKeys(ctx, chat, ids, merge, t.keys)
				if err != nil || len(sent) != len(t.keys) {
					if err != nil && (errors.Is(err, protocol.ErrAccount) || errors.Is(err, protocol.ErrReadOnly)) {
						accessErr = err
						break
					}
					failedNames = append(failedNames, cmp.Or(t.name, chat.Name, chat.ID))
					continue
				}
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
			okCount++
			if firstOKChat == "" {
				firstOKChat = chat.ID
			}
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
				if a.pane.forward == f {
					if firstOKChat != "" && a.people[firstOKChat] != nil {
						a.choose(firstOKChat)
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
		}
	})
}

// The retry keeps the original client IDs while the user checks the destination.
func (a *App) forwardNotice(c *ui.Context) {
	f := a.live.retryForward
	destName := f.dest
	if p := a.people[f.dest]; p != nil && p.name != "" {
		destName = p.name
	}
	ui.Row(c).Margin(8, 18).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "转发给 "+destName+" 的 "+number(len(f.rows))+" 条消息未确认").MinWidth(0).Grow(1).MaxLines(1).FontSize(13).TextColor(colors(c).muted)
		if action(c, "查看转发") {
			a.choose(f.rows[0].ChatID)
			a.selectPanel("转发")
			a.selection.rows = slices.Clone(f.rows)
			a.pane.forward = f
		}
		if tool(c, "放弃重试", "xmark", false) {
			a.live.retryForward = nil
		}
	})
}
