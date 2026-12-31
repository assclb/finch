package desktop

import (
	"strings"

	"finch/internal/im"
	"finch/internal/im/storage"
	"finch/internal/query"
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
		stats := map[string]any{"loaded_chats": len(a.chats), "cache_revision": a.db.Revision(), "attachment_bytes": a.media.used, "bot_reply_gate": a.botReplyGate}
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
		if (command == "context" || command == "snapshot") && row.ID != a.active {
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
		if command != "context" && command != "people" {
			s.Chats = append(s.Chats, chat)
		}
	}
	if a.pane.name == "话题" {
		s.Current.Topic = a.pane.topic.key.ID
	}
	if command == "context" || command == "snapshot" {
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
	if command == "people" {
		seen := map[string]bool{}
		addPerson := func(id, name, chatID string, self bool) {
			id = strings.TrimSpace(id)
			name = strings.TrimSpace(name)
			if id == "" || id == "0" || name == "" || seen[id] {
				return
			}
			seen[id] = true
			s.People = append(s.People, query.Person{UserID: id, Name: name, ChatID: chatID, Self: self})
		}
		if l != nil {
			selfChat := ""
			for _, row := range a.chats {
				if t := l.inbox[row.ID]; t != nil && t.selfChat() {
					selfChat = row.ID
					break
				}
			}
			selfName := strings.TrimSpace(l.account.Name)
			if selfName == "" {
				selfName = strings.TrimSpace(a.members.people[l.account.ID].Name)
			}
			addPerson(l.account.ID, selfName, selfChat, true)
			for _, row := range a.chats {
				t := l.inbox[row.ID]
				if t == nil || t.chat.Type != im.Direct || t.peerID == "" || t.selfChat() {
					continue
				}
				name := strings.TrimSpace(a.members.people[t.peerID].Name)
				if name == "" && a.people[row.ID] != nil {
					name = strings.TrimSpace(a.people[row.ID].name)
				}
				if name == "" {
					name = strings.TrimSpace(row.Name)
				}
				addPerson(t.peerID, name, row.ID, false)
			}
		} else {
			for _, row := range a.chats {
				if row.Type == 1 && a.people[row.ID] != nil {
					addPerson(row.ID, a.people[row.ID].name, row.ID, false)
				}
			}
		}
		for id, p := range a.members.people {
			addPerson(id, p.Name, "", l != nil && id == l.account.ID)
		}
		return s
	}
	if command == "inspect" || command == "messages" || command == "thread" || command == "snapshot" {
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
