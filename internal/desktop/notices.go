package desktop

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type notice struct {
	ID      string
	Mention bool
	seq     uint64
}

// Keep a bounded tail of IDs, not message bodies. Older server counts may
// include messages that haven't been loaded on this device.
func (p *contact) setUnread(n int) {
	p.unread = max(0, n)
	if len(p.notices) > p.unread {
		p.notices = p.notices[len(p.notices)-p.unread:]
	}
	if p.unread == 0 {
		p.notices = nil
	}
}
func (p *contact) latestMention() string {
	for i := len(p.notices) - 1; i >= 0; i-- {
		if p.notices[i].Mention {
			return p.notices[i].ID
		}
	}
	return ""
}
func (p *contact) forgetNotice(id string) {
	i := slices.IndexFunc(p.notices, func(n notice) bool { return n.ID == id })
	if i >= 0 {
		p.notices = slices.Delete(p.notices, i, i+1)
		p.setUnread(p.unread - 1)
	}
}

func (a *App) isChatActive(chatID string) bool {
	if a.active != chatID || (a.pane.name != "" && a.pane.name != "话题") || a.display.asset != nil || a.preview != 0 || a.hidden {
		return false
	}
	if a.WindowFocused != nil && !a.WindowFocused() {
		return false
	}
	return true
}

func (a *App) deliverNotice(p *contact, m im.Message) {
	if p == nil || !a.prefs.Alerts || p.muted || a.Notify == nil || (a.prefs.GroupMentionsOnly && p.members > 1 && !m.Mentioned) {
		return
	}
	title := p.name
	if p.members == 1 && strings.HasPrefix(title, "单聊") && m.SenderName != "" && !numericID(m.SenderName) {
		title = m.SenderName
	}
	body := "收到一条新消息"
	if m.Mentioned {
		body = "有人在群里 @了你"
	}
	if a.prefs.NotifyPreview {
		snippet := strings.Join(strings.Fields(previewText(m.Content)), " ")
		if r := []rune(snippet); len(r) > 72 {
			snippet = string(r[:72]) + "…"
		}
		if snippet != "" {
			if p.members > 1 {
				if sender := a.resolvedSender(m); sender != "" {
					snippet = sender + "：" + snippet
				}
			}
			if m.Mentioned {
				body = "[有人@我] " + snippet
			} else {
				body = snippet
			}
		}
	}
	key := ref(m)
	a.Notify(title, body, func() { a.openNotice(key) })
}

func (a *App) deliverNewChatNotice(t *thread, p *contact, m im.Message) {
	a.emitIncoming(m, false)
	if p == nil || !a.prefs.Alerts || p.muted || a.Notify == nil || (a.prefs.GroupMentionsOnly && p.members > 1 && !m.Mentioned) {
		return
	}
	peerID := cmp.Or(t.peerID, m.From)
	needsProfile := a.live != nil && t.chat.Type == im.Direct && strings.HasPrefix(p.name, "单聊") &&
		(m.SenderName == "" || numericID(m.SenderName)) && peerID != "" && peerID != a.live.account.ID
	if source, ok := a.live.api.(profileSource); needsProfile && ok {
		l := a.live
		chatID := t.chat.ID
		l.job(func() func() {
			ctx, cancel := context.WithTimeout(l.ctx, 3*time.Second)
			defer cancel()
			people, err := source.Profiles(ctx, []string{peerID})
			return func() {
				if err == nil {
					if prof := people[peerID]; prof.Name != "" || prof.AvatarURL != "" {
						if a.members.people == nil {
							a.members.people = make(map[string]protocol.Profile)
						}
						old := a.members.people[peerID]
						a.members.people[peerID] = protocol.Profile{
							Name:      cmp.Or(prof.Name, old.Name),
							AvatarURL: cmp.Or(prof.AvatarURL, old.AvatarURL),
						}
						if cur := l.inbox[chatID]; cur != nil && a.people[chatID] != nil {
							a.people[chatID].name = a.chatName(cur)
						}
					}
				}
				if cur := a.people[chatID]; cur != nil && !a.isChatActive(chatID) {
					a.deliverNotice(cur, m)
				}
			}
		})
		return
	}
	a.deliverNotice(p, m)
}

func (a *App) incoming(m im.Message) {
	p := a.people[m.ChatID]
	if p == nil || m.Direction != "in" || m.Removed || m.ID == "" {
		return
	}
	if slices.ContainsFunc(p.notices, func(n notice) bool { return n.ID == m.ID }) {
		return
	}
	active := a.isChatActive(m.ChatID)
	if !active || a.live != nil && a.live.actions != nil {
		p.unread++
		item := notice{ID: m.ID, Mention: m.Mentioned}
		if a.live != nil {
			// A list request started before this push may still report the old count.
			a.live.readVersion++
			item.seq = a.live.readVersion
			a.live.inbox[m.ChatID].readVersion = a.live.readVersion
			if p.unread == 1 && a.active == m.ChatID {
				a.chat.firstUnread = m.ID
			}
		}
		p.notices = append(p.notices, item)
		if len(p.notices) > 100 {
			p.notices = slices.Delete(p.notices, 0, 1)
		}
	}
	if active {
		return
	}
	a.deliverNotice(p, m)
}

func (a *App) openNotice(key messageRef) {
	if a.people[key.Chat] == nil {
		return
	}
	a.closeViewer()
	a.sidebar.filter, a.sidebar.query = 0, ""
	a.choose(key.Chat)
	if a.active != key.Chat {
		return
	}
	if m, e := a.db.Get(key.Chat, key.ID); e == nil {
		a.locate(m)
		return
	}
	if a.live != nil {
		a.chat.pendingNotice = key
	}
}

func (a *App) afterInboxLoad(id string) {
	if a.active != id {
		return
	}
	p := a.people[id]
	if p.unread > 0 && a.chat.firstUnread == "" {
		if k, err := a.db.UnreadAnchor(id, p.unread); err == nil {
			a.chat.firstUnread = k
		}
	}
	if a.chat.pendingNotice.Chat != id {
		return
	}
	k := a.chat.pendingNotice
	a.chat.pendingNotice = messageRef{}
	if m, e := a.db.Get(k.Chat, k.ID); e == nil {
		a.locate(m)
	} else {
		a.problem = "提醒对应的消息尚未加载，请查看更早消息"
	}
}
