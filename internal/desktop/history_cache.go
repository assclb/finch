package desktop

import (
	"slices"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type messageRef struct{ Chat, ID string }

func ref(m im.Message) messageRef { return messageRef{m.ChatID, m.ID} }

func (a *App) retainChat(id string) error {
	l := a.live
	if i := slices.Index(l.recent, id); i >= 0 {
		l.recent = slices.Delete(l.recent, i, i+1)
	}
	l.recent = append(l.recent, id)
	// Keep drafts and short sidebar previews when dropping cold history.
	for len(l.recent) > 8 {
		cold := l.recent[0]
		if err := a.db.ForgetHistory(cold); err != nil {
			l.recent = l.recent[:len(l.recent)-1]
			return err
		}
		a.evictRemoteChat(cold)
		l.recent = l.recent[1:]
		if t := l.inbox[cold]; t != nil {
			t.loaded = false
			t.covered = 0
			t.gapProblem = ""
			t.next = ""
		}
	}
	return nil
}

// Only connected-mode snapshots belong to this cache. Drafts and offline
// originals have independent ownership.
func (a *App) evictRemoteChat(chat string) {
	if f := a.live.retryForward; f != nil && f.rows[0].ChatID == chat {
		a.live.retryForward = nil
	}
	for key := range a.live.updates {
		if key.Chat == chat {
			delete(a.live.updates, key)
		}
	}
	if d := a.media.downloading; d != nil && d.Chat == chat {
		a.releaseRemote(*d)
	}
	for id := range a.media.remote {
		if id.Chat == chat {
			a.releaseRemote(id)
		}
	}
	a.voice.mu.Lock()
	voiceInChat := a.voice.key.Chat == chat && (a.voice.loading || a.voice.playing)
	a.voice.mu.Unlock()
	if voiceInChat {
		a.voice.stop()
	}
}

// Remember only recall IDs for this connection, independently of the eight
// cached timelines. Old pages must not bring back content after eviction.
func (l *connection) redact(m im.Message) im.Message {
	if m.Removed || l.recalled[ref(m)] {
		return m.AsRemoved()
	}
	return m
}

func (l *connection) redactBatch(rows []im.Message) []im.Message {
	copied := false
	for i, m := range rows {
		if !m.Removed && !l.recalled[ref(m)] {
			continue
		}
		if !copied {
			rows = slices.Clone(rows)
			copied = true
		}
		rows[i] = m.AsRemoved()
	}
	return rows
}

func (a *App) syncHistory(rows []im.Message) (int, error) {
	rows = a.live.redactBatch(rows)
	n, err := a.db.Sync(rows)
	if err == nil {
		a.confirmTexts(rows)
		a.forgetRemoved(rows)
	}
	return n, err
}

// Acknowledgement ends the draft even if its timeline has gone cold.
// The next open fetches authoritative history instead of reviving that cache.
func (a *App) acceptReceipt(t *thread, m im.Message, asset *localAsset) error {
	if !slices.Contains(a.live.recent, m.ChatID) || a.live.recalled[ref(m)] {
		if asset != nil {
			a.media.remove(asset.ref.Key)
		}
		return nil
	}
	n, err := a.db.Save([]im.Message{m})
	if err != nil {
		if asset != nil {
			a.media.remove(asset.ref.Key)
		}
		return err
	}
	if asset != nil {
		a.bindAsset(m, asset)
	}
	if m.Direction == "out" && !m.Removed && m.ID != "" {
		a.emitIncoming(m, m.ThreadOnly)
	}
	if n > 0 && advancesPreview(t.last, m) {
		a.previewLast(t, m)
	}
	return nil
}

// A list can report a recall before history or the push stream. Do not open
// a cold timeline just to store a marker.
func (a *App) inboxRecalls(chats []protocol.Chat) error {
	var removed, cached []im.Message
	active := false
	for _, chat := range chats {
		m := chat.Last
		if !m.Removed || m.ID == "" || a.live.recalled[ref(m)] {
			continue
		}
		m = m.AsRemoved()
		removed = append(removed, m)
		if slices.Contains(a.live.recent, chat.ID) {
			cached = append(cached, m)
			active = active || chat.ID == a.active
		}
	}
	if len(removed) == 0 {
		return nil
	}
	changed, err := a.db.Sync(cached)
	if err != nil {
		return err
	}
	a.forgetRemoved(removed)
	if changed > 0 && active {
		return a.reloadTimeline(false)
	}
	return nil
}

func (a *App) forgetRemoved(rows []im.Message) {
	for _, m := range rows {
		if !m.Removed {
			continue
		}
		key := ref(m)
		if a.live != nil {
			if a.live.recalled == nil {
				a.live.recalled = make(map[messageRef]bool)
			}
			a.live.recalled[key] = true
			if a.active == m.ChatID {
				delete(a.chat.responses.rows, m.ID)
			}
			delete(a.live.updates, key)
			a.releaseRemote(key)
		}
		if a.pane.name == "聊天记录" && ref(a.pane.record.msg) == key {
			a.selectPanel("")
		}
		a.unstar(m)
		delete(a.reactions, reactionKey(m))
		if p := a.people[m.ChatID]; p != nil {
			p.forgetNotice(m.ID)
			if a.active == m.ChatID && a.chat.firstUnread == m.ID {
				a.chat.firstUnread = ""
			}
			delete(p.readers, m.ID)
			if p.edit != nil && p.edit.original.ID == m.ID {
				p.edit = nil
			}
			if p.reply.ID == m.ID {
				p.reply = im.Message{}
			}
		}
		matches := func(v im.Message) bool { return ref(v) == key }
		a.pane.files = slices.DeleteFunc(a.pane.files, matches)
		a.pane.library.cloudItems = slices.DeleteFunc(a.pane.library.cloudItems, matches)
		if a.chat.topNotice.chatID == m.ChatID && a.chat.topNotice.notice.MessageID == m.ID {
			a.chat.topNotice.notice = protocol.TopNotice{}
			a.chat.topNotice.preview = ""
		}
		if loading, playing, _ := a.voice.stateFor(key); loading || playing {
			a.voice.stop()
		}
		if a.live != nil && a.live.retryForward != nil && slices.ContainsFunc(a.live.retryForward.rows, matches) {
			a.live.retryForward = nil
		}
		n := len(a.selection.rows)
		a.selection.rows = slices.DeleteFunc(a.selection.rows, matches)
		if len(a.selection.rows) != n && a.pane.name == "转发" {
			a.pane.forward = nil
			a.pane.merge = false
			a.problem = "原消息已撤回，请重新选择"
			if len(a.selection.rows) == 0 {
				a.selectPanel("")
			}
		}
	}
}
