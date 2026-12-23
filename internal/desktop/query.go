package desktop

import (
	"strings"

	"finch/internal/query"
	"finch/internal/im/storage"
)

func (a *App) queryChat(c storage.ChatSummary) query.Chat {
	p := a.people[c.ID]
	info := query.Chat{ID: c.ID, Name: c.Name, Kind: c.Type, Last: c.Last.Created, Loaded: a.live == nil}
	if p != nil {
		info.Name = p.name
		info.Muted, info.Pinned, info.Unread = p.muted, a.pinned(c.ID), p.unread
	}
	if a.live != nil {
		if t := a.live.inbox[c.ID]; t != nil {
			info.Loaded = t.loaded
		}
	}
	return info
}

func (t *thread) countDelivery(counts map[string]int) {
	for _, d := range t.outbox {
		state := [...]string{"queued", "sending", "checking", "unconfirmed", "rejected"}[d.phase]
		counts[state]++
	}
}

// QuerySnapshot copies only the requested view on the UI thread. Background
// reads retain no pointer to a window, a draft or the live protocol client.
func (a *App) QuerySnapshot(command string) query.Snapshot {
	s := query.Snapshot{Mode: "preview", Store: a.db}
	l := a.live
	if l != nil {
		s.Mode = "live"
	}
	if command == "status" {
		stats := map[string]any{"loaded_chats": len(a.chats), "cache_revision": a.db.Revision(), "attachment_bytes": a.media.used}
		if l != nil {
			counts := map[string]int{}
			for _, t := range l.inbox {
				t.countDelivery(counts)
			}
			stats["text_outbox"] = counts
			stats["push_online"] = l.online
			stats["syncing"] = l.listing || l.loading != ""
			stats["connection_problem"] = l.problem != ""
			stats["write_blocked"] = l.writeBlocked
			stats["cached_chats"] = len(l.recent)
			stats["pending_jobs"] = l.pending
			stats["more_chats"] = l.next != ""
		}
		s.Status = stats
		return s
	}
	if command == "search" {
		s.Names = make(map[string]string, len(a.chats))
	}
	for _, row := range a.chats {
		if command == "context" && row.ID != a.active {
			continue
		}
		chat := a.queryChat(row)
		if row.ID == a.active {
			s.Current.Active = &chat
		}
		if command == "search" {
			s.Names[row.ID] = chat.Name
			continue
		}
		if command != "context" {
			s.Chats = append(s.Chats, chat)
		}
	}
	if a.pane.name == "话题" {
		s.Current.Topic = a.pane.topic.key.ID
	}
	if command == "context" {
		c := &s.Current
		c.Panel, c.Focused = a.pane.name, a.chat.focused
		if p := a.people[a.active]; p != nil {
			c.Draft = strings.TrimSpace(p.draft) != "" || len(p.attachments) > 0
			c.Reply = p.reply.ID
		}
		if c.Panel == "话题" {
			panel := &a.pane.topic
			c.TopicLoading, c.TopicFailed = panel.loading, panel.remoteFailed || panel.loadError != ""
			c.TopicDraft = panel.draft != nil && strings.TrimSpace(panel.draft.Text) != ""
		}
		for _, m := range a.selection.rows {
			c.Selected = append(c.Selected, m.ID)
		}
		if l != nil && l.inbox[a.active] != nil {
			c.Delivery = map[string]int{}
			l.inbox[a.active].countDelivery(c.Delivery)
		}
	}
	if command == "inspect" || command == "messages" || command == "thread" {
		s.ReceiptChat = a.active
		s.Receipts = make(map[string][2]int)
		for id, v := range a.chat.receipts.rows {
			if v.known {
				s.Receipts[id] = [2]int{v.read, v.unread}
			}
		}
		s.Senders = make(map[string]string, len(a.members.people))
		for id, p := range a.members.people {
			s.Senders[id] = p.Name
		}
	}
	return s
}
