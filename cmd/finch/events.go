package main

import (
	"sync"

	"finch/internal/desktop"
	"finch/internal/localapi"
)

type eventHub struct {
	mu   sync.Mutex
	subs map[chan localapi.Event]struct{}
}

func newEventHub() *eventHub {
	return &eventHub{subs: make(map[chan localapi.Event]struct{})}
}

func (h *eventHub) Subscribe() (<-chan localapi.Event, func()) {
	ch := make(chan localapi.Event, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

func (h *eventHub) Publish(ev localapi.Event) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
			// Never block the desktop UI thread for a slow watcher.
		}
	}
}

func incomingToLocalEvent(ev desktop.IncomingEvent) localapi.Event {
	return localapi.Event{
		Type:        "message",
		Mode:        ev.Mode,
		ChatID:      ev.ChatID,
		ChatName:    ev.ChatName,
		ChatType:    ev.ChatType,
		IsDirect:    ev.IsDirect,
		IsSelfChat:  ev.IsSelfChat,
		MsgID:       ev.MsgID,
		MsgType:     ev.MsgType,
		SenderID:    ev.SenderID,
		SenderName:  ev.SenderName,
		SenderIsBot: ev.SenderIsBot,
		Content:     ev.Content,
		Links:       ev.Links,
		Created:     ev.Created,
		RootID:      ev.RootID,
		ParentID:    ev.ParentID,
		ThreadID:    ev.ThreadID,
		ThreadOnly:  ev.ThreadOnly,
		AtMe:        ev.AtMe,
		AtAll:       ev.AtAll,
		FromSelf:    ev.FromSelf,
		Muted:       ev.Muted,
	}
}

func matchesWatchFilter(q localapi.Request, ev localapi.Event) bool {
	if ev.Type != "message" {
		return true
	}
	if q.Chat != "" && ev.ChatID != q.Chat {
		return false
	}
	if q.AtMeOnly && !ev.AtMe {
		return false
	}
	if q.IgnoreMuted && ev.Muted {
		return false
	}
	return true
}
