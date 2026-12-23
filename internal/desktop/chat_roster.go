package desktop

import (
	"cmp"
	"context"
	"strings"
	"time"

	"finch/internal/im/protocol"
)

const (
	maxCachedRosters = 12
	trimRosterKeep   = 4
	maxRosterMembers = 300
	rosterPageSize   = 150
)

type chatMemberSource interface {
	ChatMembers(context.Context, string, int64, string, int32) (protocol.ChatMembersPage, error)
}

type chatRoster struct {
	members    []colleague
	loaded     bool
	loading    bool
	nextCursor int64
	nextOffset string
	used       uint64
	retry      time.Time
}

type chatRosterCache struct {
	chats  map[string]*chatRoster
	serial uint64
}

func (c *chatRosterCache) touch(chatID string) *chatRoster {
	if c.chats == nil {
		return nil
	}
	r := c.chats[chatID]
	if r != nil {
		c.serial++
		r.used = c.serial
	}
	return r
}

func (c *chatRosterCache) trim() {
	if len(c.chats) <= trimRosterKeep {
		return
	}
	for len(c.chats) > trimRosterKeep {
		var oldest string
		least := c.serial + 1
		for id, r := range c.chats {
			if !r.loading && r.used < least {
				least, oldest = r.used, id
			}
		}
		if oldest == "" {
			return
		}
		delete(c.chats, oldest)
	}
}

func (c *chatRosterCache) evictIfNeeded() {
	for len(c.chats) >= maxCachedRosters {
		var oldest string
		least := c.serial + 1
		for id, r := range c.chats {
			if !r.loading && r.used < least {
				least, oldest = r.used, id
			}
		}
		if oldest == "" {
			return
		}
		delete(c.chats, oldest)
	}
}

func (a *App) ensureChatRoster(chatID string) {
	if a.live == nil || chatID == "" {
		return
	}
	p := a.people[chatID]
	if p == nil || p.members < 2 {
		return
	}
	r := a.roster.touch(chatID)
	if r != nil && (r.loaded || r.loading || time.Now().Before(r.retry)) {
		return
	}
	a.fetchChatRoster(chatID, false)
}

func (a *App) loadMoreChatRoster(chatID string) {
	if a.live == nil || chatID == "" {
		return
	}
	r := a.roster.touch(chatID)
	if r == nil || r.loading || len(r.members) >= maxRosterMembers || (r.nextCursor == 0 && r.nextOffset == "") {
		return
	}
	a.fetchChatRoster(chatID, true)
}

func (a *App) fetchChatRoster(chatID string, more bool) {
	l := a.live
	source, ok := l.api.(chatMemberSource)
	if !ok || l.account.ID == "" {
		return
	}
	if a.roster.chats == nil {
		a.roster.chats = make(map[string]*chatRoster)
	}
	r := a.roster.chats[chatID]
	if r == nil {
		a.roster.evictIfNeeded()
		r = &chatRoster{}
		a.roster.chats[chatID] = r
	}
	a.roster.serial++
	r.used = a.roster.serial
	if r.loading {
		return
	}
	var cursor int64
	var offset string
	if more {
		cursor, offset = r.nextCursor, r.nextOffset
	}
	r.loading = true
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		page, err := source.ChatMembers(ctx, chatID, cursor, offset, rosterPageSize)
		return func() {
			r.loading = false
			if err != nil {
				l.observeAccess(err)
				r.retry = time.Now().Add(30 * time.Second)
				return
			}
			r.loaded = true
			r.retry = time.Time{}
			r.nextCursor, r.nextOffset = page.NextCursor, page.NextOffset
			seen := make(map[string]bool, len(r.members)+len(page.Members))
			if !more {
				r.members = r.members[:0]
			} else {
				for _, existing := range r.members {
					seen[existing.id] = true
				}
			}
			for _, m := range page.Members {
				if m.ID == "" || seen[m.ID] {
					continue
				}
				seen[m.ID] = true
				name := strings.TrimSpace(cmp.Or(m.Nickname, m.Name))
				if name == "" {
					name = "成员"
				}
				if a.members.people == nil {
					a.members.people = make(map[string]protocol.Profile)
				}
				if len(a.members.people) < 256 || a.members.people[m.ID].Name != "" {
					old := a.members.people[m.ID]
					a.members.people[m.ID] = protocol.Profile{
						Name:      cmp.Or(name, old.Name),
						AvatarURL: cmp.Or(m.AvatarURL, old.AvatarURL),
					}
				}
				if len(r.members) < maxRosterMembers {
					r.members = append(r.members, colleague{id: m.ID, name: name, team: m.ID})
				}
			}
		}
	})
}

func (a *App) rosterState(chatID string) (loading, hasMore bool) {
	if a.live == nil || a.roster.chats == nil {
		return false, false
	}
	r := a.roster.chats[chatID]
	if r == nil {
		return false, false
	}
	return r.loading, len(r.members) < maxRosterMembers && (r.nextCursor != 0 || r.nextOffset != "")
}
