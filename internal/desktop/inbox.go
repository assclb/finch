package desktop

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
)

// Retry only the missing initial page. The UI timer has no worker to
// cancel, and a manual refresh consumes the same pending deadline.
type inboxRetry struct {
	due   time.Time
	delay time.Duration
}

func (r *inboxRetry) update(result string, status int) {
	transient := result == "network" || result == "timeout" || result == "dns" ||
		result == "http" && (status == 502 || status == 503 || status == 504)
	if !transient {
		*r = inboxRetry{}
		return
	}
	r.delay = min(30*time.Second, max(2*time.Second, 2*r.delay))
	r.due = time.Time{}
}

func (r inboxRetry) hint(problem string, now time.Time) string {
	if r.due.IsZero() {
		return problem
	}
	return strings.TrimSuffix(problem, "，请重试") + "，" + number(max(1, int((r.due.Sub(now)+time.Second-1)/time.Second))) + " 秒后自动重试"
}

// RefreshInbox lets the host reconcile the first page on a timer. The call
// itself runs on the UI thread, like a menu action.
func (a *App) RefreshInbox() {
	if a.live != nil {
		if !a.live.online {
			a.live.nudgeStream()
		}
		a.refreshInbox()
	}
}

func (a *App) refreshInbox() {
	if a.live.listing {
		a.live.refreshAfterList = true
		return
	}
	a.list("")
}

func (a *App) list(token string) {
	l := a.live
	if l.listing {
		return
	}
	l.listing = true
	l.startupRetry.due = time.Time{}
	l.problem = ""
	id := l.account.ID
	version := l.readVersion
	l.job(func() func() {
		ctx, trace := protocol.TraceFeed(l.ctx)
		start := time.Now()
		box, err := l.api.List(ctx, id, token)
		report := InboxReport{trace: *trace, more: token != "", elapsed: time.Since(start)}
		return func() {
			l.listing = false
			if l.refreshAfterList {
				l.refreshAfterList = false
				defer a.list("")
			}
			result := a.reportInbox(report, err)
			if token == "" && id == "" && !l.writeBlocked && l.ctx.Err() == nil {
				l.startupRetry.update(result, report.trace.HTTPStatus)
			}
			if err != nil {
				return
			}
			if err := a.inboxRecalls(box.Chats); err != nil {
				l.problem = "撤回状态同步失败，请刷新会话"
				return
			}
			a.mergeInbox(box, token, version)
			if token == "" {
				a.members.refreshIncomplete = true
				a.refreshShortcuts()
			}
		}
	})
}

func (a *App) mergeInbox(box protocol.Inbox, token string, version uint64) {
	l := a.live
	l.account = box.Account
	if token != "" {
		l.paged = true
	}
	if !l.paged || token != "" {
		l.next = box.Next
	}
	// Merge the refreshed first page with any previously opened pages.
	order := make([]storage.ChatSummary, 0, len(a.chats)+len(box.Chats))
	seen := map[string]bool{}
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		t := l.inbox[id]
		order = append(order, storage.ChatSummary{ID: id, Name: t.chat.Name, Type: t.chat.Type, Last: t.last})
	}
	previous := func() {
		for _, r := range a.chats {
			add(r.ID)
		}
	}
	if token != "" {
		previous()
	}
	for _, chat := range box.Chats {
		newChat := l.inbox[chat.ID] == nil
		if newChat {
			l.inbox[chat.ID] = &thread{}
			a.people[chat.ID] = &contact{}
			a.restorePending(chat.ID)
		}
		t := l.inbox[chat.ID]
		chat.Last = l.redact(chat.Last)
		if chat.ThreadFeed != nil {
			if chat.Last.ID != "" && (t.last.ID == "" || chat.Last.Created >= t.last.Created) {
				t.last = sidebarMessage(chat.Last)
			}
			chat.Last = im.Message{}
			fresh := chat.Position >= t.chat.Position && version >= t.readVersion
			chat.Position = max(t.chat.Position, chat.Position)
			t.chat = chat
			p := a.people[chat.ID]
			if chat.ThreadFeed.ParentName == "" {
				if pp := a.people[chat.ThreadFeed.ParentChatID]; pp != nil && pp.name != "" {
					chat.ThreadFeed.ParentName = pp.name
				}
			}
			p.name = cmp.Or(chat.Name, chat.ThreadFeed.ParentName, "群聊话题")
			p.members = 2
			if fresh {
				p.setUnread(chat.Unread)
			}
			add(chat.ID)
			continue
		}
		if t.peerID == "" && chat.PeerID != "" {
			t.peerID = chat.PeerID
		}
		t.rememberPeer(chat.Last)
		if newChat && chat.Type == im.Direct && t.peerID == "" {
			t.peerID = a.db.RecentPeer(chat.ID)
		}
		if chat.Last.ID != "" && advancesPreview(t.last, chat.Last) {
			t.last = sidebarMessage(chat.Last)
		}
		wasEmpty := !t.chat.HasMessages && t.chat.Position == 0 && t.last.ID == ""
		chat.HasMessages = chat.HasMessages || t.chat.HasMessages || chat.Position > 0 || chat.Last.ID != "" || t.last.ID != ""
		chat.Last = im.Message{}
		fresh := chat.Position >= t.chat.Position && version >= t.readVersion
		chat.Position = max(t.chat.Position, chat.Position)
		t.chat = chat
		if wasEmpty && chat.HasMessages && chat.Position == 0 && t.loaded && t.covered == 0 {
			t.covered = -1
		}
		a.repair(t)
		p := a.people[chat.ID]
		p.name = a.chatName(t)
		p.description, p.announcement = chat.Description, chat.Announcement
		p.external = chat.External
		if chat.MutedKnown {
			p.muted = chat.Muted
		}
		if fresh && !t.reading {
			p.setUnread(chat.Unread)
			if p.unread == 0 {
				if chat.ID == a.active {
					a.chat.firstUnread = ""
				}
				t.readError = ""
			}
		}
		p.members = 1
		if chat.Type != im.Direct {
			p.members = max(2, chat.Members)
		}
		if queued := l.takePendingNotices(chat.ID); len(queued) > 0 {
			for _, m := range queued {
				if l.recalled[ref(m)] || slices.ContainsFunc(p.notices, func(n notice) bool { return n.ID == m.ID }) {
					continue
				}
				if m.Mentioned {
					p.notices = append(p.notices, notice{ID: m.ID, Mention: true})
					if len(p.notices) > 100 {
						p.notices = slices.Delete(p.notices, 0, 1)
					}
				}
				if !a.isChatActive(chat.ID) {
					a.deliverNewChatNotice(t, p, m)
				}
			}
		}
		add(chat.ID)
	}
	if token == "" {
		clear(l.pendingNotices)
		previous()
	}
	a.chats = order
	a.order()
	if a.active == "" && len(order) > 0 {
		target := ""
		if a.resume != "" {
			if _, ok := l.inbox[a.resume]; ok && !isThreadFeedID(a.resume) {
				target = a.resume
			}
			a.resume = ""
		}
		if target == "" {
			for _, row := range order {
				if !isThreadFeedID(row.ID) {
					target = row.ID
					break
				}
			}
		}
		if target != "" {
			a.choose(target)
		}
	}
}
