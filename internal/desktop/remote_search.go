package desktop

import (
	"cmp"
	"context"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

const remoteSearchDebounce = 450 * time.Millisecond

type remoteSearchSource interface {
	Search(context.Context, string, int32) ([]protocol.SearchResult, error)
}

type directChatOpener interface {
	OpenDirectChat(context.Context, string) (string, error)
}

type chatLookup interface {
	ChatByID(context.Context, string) (protocol.Chat, error)
}

type messageLookup interface {
	MessageByID(context.Context, string) (im.Message, error)
}

type remoteSearchState struct {
	term        string
	pendingTerm string
	due         time.Time
	gen         uint64
	loading     bool
	opening     bool
	err         string
	items       []protocol.SearchResult
}

func (a *App) scheduleRemoteSearch(c *ui.Context, term string, immediate bool) {
	q := &a.sidebar.lookup
	r := &q.remote
	if a.live == nil || term == "" || q.showFilters || (q.tab != 0 && q.tab != 1) {
		r.pendingTerm, r.due = "", time.Time{}
		if term == "" {
			*r = remoteSearchState{}
		}
		return
	}
	if _, ok := a.live.api.(remoteSearchSource); !ok {
		return
	}
	if term != r.pendingTerm {
		r.pendingTerm = term
		r.err = ""
		r.due = c.Now().Add(remoteSearchDebounce)
	}
	if term == r.term && !immediate {
		return
	}
	if immediate || !c.Now().Before(r.due) {
		a.runRemoteSearch(term)
		return
	}
	c.After(r.due.Sub(c.Now()))
}

func (a *App) runRemoteSearch(term string) {
	l := a.live
	source, ok := l.api.(remoteSearchSource)
	if !ok || l.account.ID == "" {
		return
	}
	r := &a.sidebar.lookup.remote
	r.term = term
	r.pendingTerm = term
	r.due = time.Time{}
	r.gen++
	gen := r.gen
	r.loading = true
	r.err = ""
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		items, err := source.Search(ctx, term, 15)
		return func() {
			cur := &a.sidebar.lookup.remote
			if cur.gen != gen {
				return
			}
			cur.loading = false
			if err != nil {
				l.observeAccess(err)
				cur.err = "云端搜索失败，请重试"
				return
			}
			cur.items = items
		}
	})
}

func (a *App) partitionRemoteResults() (people, groups, msgs []protocol.SearchResult) {
	if a.live == nil || a.sidebar.lookup.showFilters || (a.sidebar.lookup.tab != 0 && a.sidebar.lookup.tab != 1) {
		return nil, nil, nil
	}
	if _, ok := a.live.api.(remoteSearchSource); !ok {
		return nil, nil, nil
	}
	for _, it := range a.sidebar.lookup.remote.items {
		switch it.Kind {
		case protocol.SearchUser, protocol.SearchBot:
			if a.sidebar.lookup.tab == 0 {
				people = append(people, it)
			}
		case protocol.SearchGroup:
			if a.sidebar.lookup.tab == 0 {
				groups = append(groups, it)
			}
		case protocol.SearchMessage:
			msgs = append(msgs, it)
		}
	}
	return people, groups, msgs
}

func (a *App) renderRemoteSearch(c *ui.Context, term string, startIdx, activeCursor int) {
	if a.live == nil || a.sidebar.lookup.showFilters || (a.sidebar.lookup.tab != 0 && a.sidebar.lookup.tab != 1) {
		return
	}
	if _, ok := a.live.api.(remoteSearchSource); !ok {
		return
	}
	r := &a.sidebar.lookup.remote
	pal := colors(c)
	if r.loading {
		searchHeader(c, "云端搜索中…")
		return
	}
	if r.err != "" {
		ui.Row(c).AlignItems(ui.Center).PaddingX(10).Children(func() {
			ui.Text(c, r.err).FontSize(12).TextColor(pal.muted)
			ui.Spacer(c)
			if action(c, "重试云端搜索") {
				a.runRemoteSearch(term)
			}
		})
		return
	}
	people, groups, msgs := a.partitionRemoteResults()
	if len(people)+len(groups)+len(msgs) == 0 {
		return
	}
	idx := startIdx
	if len(people) > 0 {
		searchHeader(c, "飞书联系人")
		for _, it := range people {
			a.remoteResultRow(c, it, term, idx == activeCursor)
			idx++
		}
	}
	if len(groups) > 0 {
		searchHeader(c, "飞书群聊")
		for _, it := range groups {
			a.remoteResultRow(c, it, term, idx == activeCursor)
			idx++
		}
	}
	if len(msgs) > 0 {
		searchHeader(c, "云端聊天记录")
		for _, it := range msgs {
			a.remoteResultRow(c, it, term, idx == activeCursor)
			idx++
		}
	}
}

func (a *App) remoteResultRow(c *ui.Context, item protocol.SearchResult, term string, focused bool) {
	pal := colors(c)
	r := &a.sidebar.lookup.remote
	title := cmp.Or(item.Title, item.Summary, item.ID)
	sub := item.Summary
	if sub == title {
		sub = item.Extras
	}
	icon := "person.circle"
	badge := "发消息"
	switch item.Kind {
	case protocol.SearchBot:
		icon = "cpu"
	case protocol.SearchGroup:
		icon = "person.3"
		badge = "打开群聊"
	case protocol.SearchMessage:
		icon = "bubble.left"
		badge = "查看"
	}
	b := ui.ButtonBase(c.Key("remote-"+item.Kind+"-"+item.ID)).Height(56).Shrink(0).Radius(8).Padding(0, 10).Label("打开云端 " + title).Disabled(r.opening)
	if focused {
		b.Background(pal.selected)
	} else if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).Gap(10).Children(func() {
			symbol(c, icon, 22, pal.blue)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.RichText(c, marked(title, term, pal.blue)...).FontSize(13.5).FontWeight(550).TextColor(pal.ink).MaxLines(1)
				if sub != "" {
					ui.RichText(c, marked(sub, term, pal.blue)...).FontSize(12).TextColor(pal.muted).MaxLines(1)
				}
			})
			ui.Text(c, badge).FontSize(11).TextColor(pal.muted).Shrink(0)
		})
	})
	if b.Clicked() {
		a.openRemoteResult(item)
	}
}

func (a *App) ensureLiveChatEntry(chat protocol.Chat, peerID, fallbackName string) {
	l := a.live
	if l == nil || chat.ID == "" {
		return
	}
	peerID = cmp.Or(chat.PeerID, peerID)
	t := l.inbox[chat.ID]
	if t == nil {
		t = &thread{chat: chat, peerID: peerID}
		l.inbox[chat.ID] = t
	} else {
		if chat.Position > t.chat.Position {
			t.chat.Position = chat.Position
		}
		if chat.Name != "" && chat.Name != chat.ID {
			t.chat.Name = chat.Name
		}
		if t.peerID == "" {
			t.peerID = peerID
		}
	}
	p := a.people[chat.ID]
	if p == nil {
		p = &contact{}
		a.people[chat.ID] = p
		a.restorePending(chat.ID)
	}
	if chat.Type == im.Direct && peerID != "" && fallbackName != "" {
		if a.members.people == nil {
			a.members.people = make(map[string]protocol.Profile)
		}
		if a.members.people[peerID].Name == "" {
			a.members.people[peerID] = protocol.Profile{Name: fallbackName}
		}
	}
	p.name = cmp.Or(a.chatName(t), fallbackName, chat.ID)
	p.external = chat.External
	p.members = 1
	if chat.Type != im.Direct {
		p.members = max(2, chat.Members)
	}
	found := false
	for _, row := range a.chats {
		if row.ID == chat.ID {
			found = true
			break
		}
	}
	if !found {
		a.chats = append([]storage.ChatSummary{{ID: chat.ID, Name: p.name, Type: chat.Type, Last: t.last}}, a.chats...)
	}
}

func (a *App) openRemoteResult(item protocol.SearchResult) {
	l := a.live
	if l == nil {
		return
	}
	r := &a.sidebar.lookup.remote
	if r.opening {
		return
	}
	switch item.Kind {
	case protocol.SearchUser, protocol.SearchBot:
		for id, t := range l.inbox {
			if t.chat.Type == im.Direct && t.peerID == item.ID {
				a.sidebar.query = ""
				a.choose(id)
				return
			}
		}
		if l.writeBlocked || !l.account.CanSend {
			a.problem = "当前账号处于只读或登录已失效状态，请重新登录"
			return
		}
		opener, ok := l.api.(directChatOpener)
		if !ok {
			a.problem = "当前连接不支持发起私聊"
			return
		}
		lookup, _ := l.api.(chatLookup)
		r.opening = true
		l.job(func() func() {
			ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
			defer cancel()
			chatID, err := opener.OpenDirectChat(ctx, item.ID)
			var chat protocol.Chat
			if err == nil && lookup != nil {
				chat, _ = lookup.ChatByID(ctx, chatID)
			}
			return func() {
				r.opening = false
				if err != nil {
					l.observeAccess(err)
					a.problem = "无法打开与 " + item.Title + " 的私聊"
					return
				}
				if chat.ID == "" {
					chat = protocol.Chat{ID: chatID, Name: item.Title, SelfID: l.account.ID, Type: im.Direct, Members: 2}
				}
				a.ensureLiveChatEntry(chat, item.ID, item.Title)
				a.sidebar.query = ""
				a.choose(chatID)
			}
		})
	case protocol.SearchGroup:
		if l.inbox[item.ID] != nil {
			a.sidebar.query = ""
			a.choose(item.ID)
			return
		}
		lookup, ok := l.api.(chatLookup)
		if !ok {
			a.problem = "当前连接不支持打开远端群聊"
			return
		}
		r.opening = true
		l.job(func() func() {
			ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
			defer cancel()
			chat, err := lookup.ChatByID(ctx, item.ID)
			return func() {
				r.opening = false
				if err != nil {
					l.observeAccess(err)
					a.problem = "无法打开群聊 " + item.Title
					return
				}
				if chat.Name == "" || chat.Name == chat.ID {
					chat.Name = item.Title
				}
				a.ensureLiveChatEntry(chat, "", item.Title)
				a.sidebar.query = ""
				a.choose(chat.ID)
			}
		})
	case protocol.SearchMessage:
		msgSrc, ok := l.api.(messageLookup)
		if !ok {
			a.problem = "当前连接不支持定位云端消息"
			return
		}
		lookup, _ := l.api.(chatLookup)
		r.opening = true
		l.job(func() func() {
			ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
			defer cancel()
			msg, err := msgSrc.MessageByID(ctx, item.ID)
			var chat protocol.Chat
			if err == nil && msg.ChatID != "" && lookup != nil {
				chat, _ = lookup.ChatByID(ctx, msg.ChatID)
			}
			return func() {
				r.opening = false
				if err != nil || msg.ChatID == "" {
					l.observeAccess(err)
					a.problem = "无法定位该云端消息"
					return
				}
				if l.inbox[msg.ChatID] == nil {
					if chat.ID == "" {
						chat = protocol.Chat{ID: msg.ChatID, Name: item.Title, SelfID: l.account.ID, Type: max(1, msg.ChatType)}
					}
					peer := ""
					if msg.Direction == "in" && msg.From != l.account.ID {
						peer = msg.From
					}
					a.ensureLiveChatEntry(chat, peer, item.Title)
				}
				_, _ = a.db.Sync([]im.Message{msg})
				a.sidebar.query = ""
				a.openNotice(ref(msg))
			}
		})
	}
}
