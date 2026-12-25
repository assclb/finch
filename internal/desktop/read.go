package desktop

import (
	"context"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
)

func (a *App) inAutoReadWhitelist(id string) bool {
	return id != "" && slices.Contains(a.prefs.AutoReadWhitelist, id)
}

func (a *App) shouldAutoRead(id string) bool {
	return id != "" && (a.prefs.AutoRead || a.inAutoReadWhitelist(id))
}

func (a *App) toggleAutoReadWhitelist(id string) {
	if id == "" {
		return
	}
	if idx := slices.Index(a.prefs.AutoReadWhitelist, id); idx >= 0 {
		a.prefs.AutoReadWhitelist = slices.Delete(a.prefs.AutoReadWhitelist, idx, idx+1)
	} else {
		a.prefs.AutoReadWhitelist = append(a.prefs.AutoReadWhitelist, id)
		slices.Sort(a.prefs.AutoReadWhitelist)
	}
	a.syncPreferences()
	if a.shouldAutoRead(id) && a.active == id {
		if a.live != nil {
			if t := a.live.inbox[id]; t != nil {
				t.readError = ""
			}
		}
		a.maybeAutoRead()
	}
}

func validReadMessageID(id string) bool {
	return strings.TrimSpace(id) != "" && id != "0" && !strings.HasPrefix(id, "-")
}

// collectReadIDs gathers incoming message IDs so Feishu PutReadMessages (cmd=40)
// updates per-message read receipts for senders in addition to advancing the
// chat unread position.
func (a *App) collectReadIDs(key string, t *thread, p *contact, unread int) []string {
	limit := min(max(unread+10, 20), 50)
	seen := make(map[string]bool, limit)
	var ids []string
	add := func(id string) bool {
		if !validReadMessageID(id) || seen[id] {
			return false
		}
		seen[id] = true
		ids = append(ids, id)
		return len(ids) >= limit
	}
	for i := len(p.notices) - 1; i >= 0; i-- {
		if add(p.notices[i].ID) {
			return ids
		}
	}
	if t != nil && t.last.Direction == "in" && !t.last.Removed {
		if add(t.last.ID) {
			return ids
		}
	}
	var msgs []im.Message
	if key == a.active && len(a.chat.messages) > 0 {
		msgs = a.chat.messages
	} else if a.db != nil {
		if page, err := a.db.Page(storage.Timeline{ChatID: key, ExcludeTopicOnly: true}, nil, 50); err == nil {
			msgs = page.Messages
		}
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Direction == "in" && !m.Removed && add(m.ID) {
			return ids
		}
	}
	return ids
}

// maybeAutoRead marks the active conversation read automatically when global
// auto-read is enabled or the conversation is in the auto-read whitelist, and
// only while the window is visible and focused.
func (a *App) maybeAutoRead() {
	id := a.active
	if a.live == nil || id == "" || !a.shouldAutoRead(id) || !a.isChatActive(id) {
		return
	}
	p := a.people[id]
	t := a.live.inbox[id]
	if p == nil || t == nil || p.unread < 1 || t.reading || t.manualUnread || t.readError != "" || !a.writable(id) {
		return
	}
	// If history is actively loading for this chat, wait for it so we send all
	// unread incoming message IDs in one PutReadMessages call.
	if !t.loaded && a.live.loading == id {
		return
	}
	a.markRead(id)
}

// Opening a connected chat (including the initial auto-selection) never sends
// a read receipt. Snapshot the selected chats at the explicit menu action.
func (a *App) markRead(id string) {
	type request struct {
		chat   protocol.Chat
		ids    []string
		before int
		seen   uint64
		loaded bool
	}
	l := a.live
	var batch []request
	for key, p := range a.people {
		if (id != "" && key != id) || p.unread < 1 {
			continue
		}
		if l == nil {
			a.readLocal(key, p.unread)
			continue
		}
		t := l.inbox[key]
		if !a.writable(key) || t.reading {
			continue
		}
		r := request{
			chat:   t.chat,
			ids:    a.collectReadIDs(key, t, p, p.unread),
			before: p.unread,
			seen:   l.readVersion,
			loaded: t.loaded,
		}
		if r.chat.Position <= 0 {
			if len(r.ids) == 0 && !(r.chat.HasMessages && !r.loaded) {
				t.readError = "请刷新会话后再标记已读"
				continue
			}
			if !r.chat.HasMessages {
				if p.unread != 1 {
					t.readError = "请刷新会话后再标记已读"
					continue
				}
				r.ids = r.ids[:1]
			}
		}
		t.reading = true
		t.manualUnread = false
		t.readError = ""
		batch = append(batch, r)
	}
	// Apply each receipt before starting the next request. This also lets
	// a permission change stop the rest of a bulk operation.
	var next func()
	next = func() {
		for len(batch) > 0 {
			r := batch[0]
			batch = batch[1:]
			key := r.chat.ID
			t := l.inbox[key]
			if t == nil || !a.writable(key) || l.ctx.Err() != nil {
				if t != nil {
					t.reading = false
				}
				continue
			}
			l.job(func() func() {
				ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
				defer cancel()
				ids := slices.Clone(r.ids)
				if !r.loaded && (r.chat.Position > 0 || r.chat.HasMessages) && len(ids) < r.before {
					if page, err := l.api.History(ctx, r.chat, ""); err == nil {
						limit := min(max(r.before+10, 20), 50)
						seen := make(map[string]bool, len(ids))
						for _, existing := range ids {
							seen[existing] = true
						}
						for i := len(page.Messages) - 1; i >= 0 && len(ids) < limit; i-- {
							m := page.Messages[i]
							if m.Direction == "in" && !m.Removed && validReadMessageID(m.ID) && !seen[m.ID] {
								seen[m.ID] = true
								ids = append(ids, m.ID)
							}
						}
					}
				}
				remaining, err := l.actions.ReadThrough(ctx, r.chat, r.chat.Position, ids)
				return func() {
					defer next()
					t.reading = false
					if l.inbox[key] != t {
						return
					}
					if err != nil {
						l.observeAccess(err)
						t.readError = "标记已读失败，请重试"
						return
					}
					l.readVersion++
					t.readVersion = l.readVersion
					p := a.people[key]
					if p == nil {
						return
					}
					// New arrivals may already be counted by the read receipt.
					var keep []notice
					for _, item := range p.notices {
						if item.seq > r.seen {
							keep = append(keep, item)
						}
					}
					p.notices = keep
					arrived := len(keep)
					p.setUnread(max(p.unread-r.before, remaining, arrived))
					if key == a.active && p.unread == 0 {
						a.chat.firstUnread = ""
					}
				}
			})
			return
		}
	}
	if len(batch) > 0 {
		next()
	}
}
