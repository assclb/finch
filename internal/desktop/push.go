package desktop

import (
	"context"
	"slices"

	"finch/internal/im"
	"finch/internal/im/storage"
	"golang.org/x/net/websocket"
)

// StreamService keeps optional media and member capabilities on the same client.
type StreamService interface {
	Service
	ReadPush(context.Context, *websocket.Conn, func([]im.Message) error) error
}

// NewSession binds a pre-authorized connection. The window owns the stream
// until its context is canceled. No account or session state is stored here.
func NewSession(ctx context.Context, db *storage.Store, client StreamService, stream *websocket.Conn) *App {
	a := NewConnected(ctx, db, client)
	a.bindStream(ctx, client, stream, nil)
	a.live.online = stream != nil
	return a
}

func (a *App) applyPush(rows []im.Message) error {
	l := a.live
	rows = l.redactBatch(rows)
	save := make([]im.Message, 0, len(rows))
	removed := map[messageRef]bool{}
	positions := map[*thread]*batchPositions{}
	refresh, activeChanged := false, false
	for _, m := range rows {
		if m.Removed {
			removed[ref(m)] = true
		}
		t := l.inbox[m.ChatID]
		if t == nil {
			if !isTopicOnlyMessage(m) || m.Mentioned {
				refresh = true
			}
			continue
		}
		if m.Position > 0 || (m.Position == 0 && !isTopicOnlyMessage(m) && t.chat.Position == 0 && t.covered < 0) {
			if positions[t] == nil {
				positions[t] = &batchPositions{}
			}
			if err := positions[t].add(m); err != nil {
				return err
			}
		}
		if m.ChatID != a.active && !t.loaded {
			continue
		}
		m.ChatName = t.chat.Name
		if m.ChatType == 0 {
			m.ChatType = t.chat.Type
		}
		if t.chat.Thread && m.Scope == "chat" {
			m.Scope, m.Anchor = m.ResolveScope(m.ThreadID, true)
		}
		save = append(save, m)
		activeChanged = activeChanged || m.ChatID == a.active
	}
	// Don't publish a cursor, preview or notification for a rolled-back batch.
	changed, err := a.db.Sync(save)
	if err != nil {
		return err
	}
	if refresh {
		for _, m := range rows {
			if l.inbox[m.ChatID] == nil && m.Direction == "in" && !m.Removed && !removed[ref(m)] && m.ID != "" && (!isTopicOnlyMessage(m) || m.Mentioned) {
				l.queuePendingNotice(m)
			}
		}
		a.refreshInbox()
	}
	a.confirmTexts(rows)
	a.publishPush(rows, removed)
	a.forgetRemoved(rows)
	// A push can contain multiple conversations and out-of-order positions.
	// Only request history for a gap that survives the entire committed batch.
	for t, seen := range positions {
		if !t.loaded {
			continue
		}
		t.covered = seen.through(t.covered)
		if t.covered == t.chat.Position {
			t.gapProblem = ""
		}
		a.repair(t)
	}
	if changed == 0 || !activeChanged {
		return nil
	}
	return a.reloadTimeline(false)
}

func (a *App) publishPush(rows []im.Message, removed map[messageRef]bool) {
	l := a.live
	latest := map[*thread]int{}
	for i, m := range rows {
		t := l.inbox[m.ChatID]
		if t == nil {
			if isTopicOnlyMessage(m) {
				a.handleThreadPush(m, removed)
			}
			continue
		}
		if !isTopicOnlyMessage(m) {
			t.chat.HasMessages = true
		}
		if m.Position > int64(t.chat.Position) {
			t.chat.Position = int32(m.Position)
		}
		// The newest item can be our own reply. An earlier inbound
		// message in this same batch still identifies the other party.
		if t.chat.Type == im.Direct && t.peerID == "" {
			t.rememberPeer(m)
		}
		// Topic-only replies live inside a thread rather than the main chat
		// timeline. Route them into the participated MSG_THREAD feed card
		// (just like Official Feishu) instead of bumping the main group chat.
		if isTopicOnlyMessage(m) {
			a.handleThreadPush(m, removed)
			continue
		}
		// Compare notices with the pre-batch preview. A later position may
		// arrive first in this batch without making the earlier one a replay.
		if !advancesPreview(t.last, m) {
			continue
		}
		if m.ID != t.last.ID && !removed[ref(m)] {
			if m.Direction == "in" {
				a.incoming(m)
			}
			a.emitIncoming(m, false)
		}
		if prior, ok := latest[t]; !ok || advancesPreview(rows[prior], m) {
			latest[t] = i
		}
	}
	for i, m := range rows {
		t := l.inbox[m.ChatID]
		if index, ok := latest[t]; !ok || index != i {
			continue
		}
		a.previewLast(t, m)
		if i := slices.IndexFunc(a.chats, func(row storage.ChatSummary) bool { return row.ID == m.ChatID }); i > 0 {
			row := a.chats[i]
			copy(a.chats[1:i+1], a.chats[:i])
			a.chats[0] = row
			a.order()
		}
	}
}

func isTopicOnlyMessage(m im.Message) bool {
	return m.ThreadOnly || (m.Position == 0 && m.IsTopicReply())
}

func advancesPreview(prev, m im.Message) bool {
	if isTopicOnlyMessage(m) {
		return false
	}
	if m.ID == prev.ID {
		return !prev.Removed && (m.Removed || m.Updated >= prev.Updated)
	}
	if isTopicOnlyMessage(prev) {
		return true
	}
	return m.Created >= prev.Created && (m.Position == 0 || m.Position > prev.Position)
}

func (l *connection) queuePendingNotice(m im.Message) {
	if l.pendingNotices == nil {
		l.pendingNotices = make(map[string][]im.Message)
	}
	if _, exists := l.pendingNotices[m.ChatID]; !exists && len(l.pendingNotices) >= 50 {
		return
	}
	list := l.pendingNotices[m.ChatID]
	if slices.ContainsFunc(list, func(v im.Message) bool { return v.ID == m.ID }) {
		return
	}
	list = append(list, m)
	if len(list) > 5 {
		list = list[len(list)-5:]
	}
	l.pendingNotices[m.ChatID] = list
}

func (l *connection) takePendingNotices(chatID string) []im.Message {
	if len(l.pendingNotices) == 0 {
		return nil
	}
	list := l.pendingNotices[chatID]
	delete(l.pendingNotices, chatID)
	return list
}
