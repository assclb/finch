package desktop

import (
	"context"
	"slices"
	"time"

	"finch/internal/im/storage"
)

type chatPinController interface {
	SetChatPin(context.Context, string, bool) error
}

type chatMuteController interface {
	SetChatMute(context.Context, string, bool) error
}

type chatHideController interface {
	HideChat(context.Context, string) error
}

func (a *App) canCloudPin() bool {
	if a.live == nil || !a.live.account.CanSend || a.live.writeBlocked {
		return false
	}
	_, ok := a.live.api.(chatPinController)
	return ok
}

func (a *App) canCloudMute() bool {
	if a.live == nil || !a.live.account.CanSend || a.live.writeBlocked {
		return false
	}
	_, ok := a.live.api.(chatMuteController)
	return ok
}

func (a *App) canCloudHide() bool {
	if a.live == nil || !a.live.account.CanSend || a.live.writeBlocked {
		return false
	}
	_, ok := a.live.api.(chatHideController)
	return ok
}

func (a *App) toggleChatPin(id string) {
	p := a.people[id]
	if p == nil {
		return
	}
	if a.live == nil {
		p.togglePin()
		return
	}
	l := a.live
	ctrl, ok := l.api.(chatPinController)
	if !ok || !l.canSend(id) {
		p.togglePin()
		return
	}
	wasPinned := a.pinned(id)
	want := !wasPinned
	prevLocalPin, prevOrder := p.pinned, p.pinOrder
	prevRank := l.shortcuts.ranks[id]
	if want {
		p.pinned = true
		p.pinOrder = time.Now().UnixNano()
		if l.shortcuts.ranks == nil {
			l.shortcuts.ranks = map[string]int{}
		}
		l.shortcuts.ranks[id] = 1
	} else {
		p.pinned = false
		p.pinOrder = 0
		delete(l.shortcuts.ranks, id)
	}
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		err := ctrl.SetChatPin(ctx, id, want)
		return func() {
			if err != nil {
				l.observeAccess(err)
				p.pinned, p.pinOrder = prevLocalPin, prevOrder
				if prevRank > 0 {
					if l.shortcuts.ranks == nil {
						l.shortcuts.ranks = map[string]int{}
					}
					l.shortcuts.ranks[id] = prevRank
				} else {
					delete(l.shortcuts.ranks, id)
				}
				if t := l.inbox[id]; t != nil {
					t.warning = "置顶同步失败，请稍后重试"
				}
				return
			}
			// Re-sync shortcut ordering from Feishu server cleanly.
			a.refreshShortcuts()
		}
	})
}

func (a *App) toggleChatMute(id string) {
	p := a.people[id]
	if p == nil {
		return
	}
	if a.live == nil {
		p.muted = !p.muted
		return
	}
	l := a.live
	ctrl, ok := l.api.(chatMuteController)
	if !ok || !l.canSend(id) {
		p.muted = !p.muted
		return
	}
	prev := p.muted
	want := !prev
	p.muted = want
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		err := ctrl.SetChatMute(ctx, id, want)
		return func() {
			if err != nil {
				l.observeAccess(err)
				p.muted = prev
				if t := l.inbox[id]; t != nil {
					t.warning = "免打扰同步失败，请稍后重试"
				}
				return
			}
			if t := l.inbox[id]; t != nil {
				t.chat.Muted = want
				t.chat.MutedKnown = true
			}
		}
	})
}

func (a *App) hideConversation(id string) {
	if a.live == nil {
		a.removeChatLocally(id)
		return
	}
	l := a.live
	ctrl, ok := l.api.(chatHideController)
	if !ok || !l.canSend(id) {
		return
	}
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		defer cancel()
		err := ctrl.HideChat(ctx, id)
		return func() {
			if err != nil {
				l.observeAccess(err)
				if t := l.inbox[id]; t != nil {
					t.warning = "移除会话失败，请稍后重试"
				}
				return
			}
			a.removeChatLocally(id)
		}
	})
}

func (a *App) removeChatLocally(id string) {
	wasActive := a.active == id
	if wasActive {
		a.selectPanel("")
		a.active = ""
		a.chat.messages = nil
		a.chat.rows = nil
	}
	a.chats = slices.DeleteFunc(a.chats, func(row storage.ChatSummary) bool {
		return row.ID == id
	})
	if a.live != nil {
		_ = a.db.ForgetHistory(id)
		a.evictRemoteChat(id)
		delete(a.live.inbox, id)
		delete(a.live.shortcuts.ranks, id)
		a.live.recent = slices.DeleteFunc(a.live.recent, func(c string) bool { return c == id })
	}
	if p := a.people[id]; p != nil {
		for _, f := range p.attachments {
			a.media.remove(f.ref.Key)
		}
		for _, td := range p.topicDrafts {
			for _, f := range td.attachments {
				a.media.remove(f.ref.Key)
			}
		}
	}
	delete(a.people, id)
	if wasActive && len(a.chats) > 0 {
		a.choose(a.chats[0].ID)
	}
}
