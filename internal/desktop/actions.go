package desktop

import (
	"crypto/rand"
	"errors"
	"slices"
	"time"

	"finch/internal/preview"
	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
)

func (a *App) chatInfo(id string) protocol.Chat {
	p := a.people[id]
	kind := im.Direct
	if p.members > 1 {
		kind = im.Group
	}
	return protocol.Chat{ID: id, Name: p.name, SelfID: preview.SelfID, Type: kind}
}

func (a *App) readLocal(id string, unread int) {
	p := a.people[id]
	if a.live != nil || unread < 1 {
		return
	}
	page, err := a.db.Page(storage.Timeline{ChatID: id}, nil, min(unread, 500))
	if err != nil || len(page.Messages) == 0 {
		return
	}
	var ids []string
	var pos int32
	for _, m := range page.Messages {
		ids = append(ids, m.ID)
		pos = max(pos, int32(m.Position))
	}
	if preview.MarkRead(a.chatInfo(id), pos, ids) == nil {
		p.setUnread(0)
	}
}

func reactionKey(m im.Message) string { return m.ChatID + "\x00" + m.ID }

func (a *App) react(m im.Message, kind string) {
	if m.Removed || m.Type == im.SystemMessage || kind == "" {
		return
	}
	if a.reactions == nil {
		a.reactions = map[string]string{}
	}
	k := reactionKey(m)
	if a.live != nil {
		a.reactConnected(m, kind)
		return
	}
	apply := func(emoji string, remove bool) bool {
		return preview.React(a.chatInfo(m.ChatID), m.ID, emoji, remove) == nil
	}
	old := a.reactions[k]
	if old != "" {
		if !apply(old, true) {
			return
		}
		delete(a.reactions, k)
	}
	if old != kind && apply(kind, false) {
		a.reactions[k] = kind
	}
}

func (a *App) unstar(m im.Message) {
	if i := slices.Index(a.stars, ref(m)); i >= 0 {
		a.stars = slices.Delete(a.stars, i, i+1)
		a.starsRev++
	}
}
func (a *App) bookmark(m im.Message) {
	if m.Removed {
		return
	}
	if slices.Contains(a.stars, ref(m)) {
		a.unstar(m)
	} else {
		a.stars = append([]messageRef{ref(m)}, a.stars...)
		a.starsRev++
	}
}
func (a *App) toggleSelection(m im.Message) {
	if m.Removed || m.Type == im.SystemMessage {
		return
	}
	a.selection.multi = true
	if i := slices.IndexFunc(a.selection.rows, func(v im.Message) bool { return ref(v) == ref(m) }); i >= 0 {
		a.selection.rows = slices.Delete(a.selection.rows, i, i+1)
	} else {
		seq := a.db.Sequence(m.ChatID, m.ID)
		i, _ := slices.BinarySearchFunc(a.selection.rows, m, func(x, y im.Message) int {
			if x.Created != y.Created {
				return int(x.Created - y.Created)
			}
			return int(a.db.Sequence(x.ChatID, x.ID) - seq)
		})
		a.selection.rows = slices.Insert(a.selection.rows, i, m)
	}
}

func (a *App) forwardLocalRows(srcRows []im.Message, dest string, merge bool, comment string) error {
	if a.live != nil || a.people[dest] == nil || len(srcRows) == 0 {
		return errors.New("请选择目标会话和消息")
	}
	target := a.chatInfo(dest)
	var ids []string
	var rows []im.Message
	for _, src := range srcRows {
		m, err := a.db.Get(src.ChatID, src.ID)
		if err != nil || m.Removed || m.ChatID != srcRows[0].ChatID {
			return errors.New("原消息不可用")
		}
		ids = append(ids, m.ID)
		rows = append(rows, m)
	}
	result, err := preview.Forward(target, ids, merge)
	if err != nil {
		return err
	}
	if merge {
		rows = []im.Message{im.Transcript(rows[0].ChatName, rows, false)}
	}
	now := time.Now()
	for i, m := range rows {
		rows[i] = im.Message{ID: result[i], ClientID: result[i], ChatID: dest, ChatName: target.Name, ChatType: target.Type, Created: now.Unix(), Scope: "chat", Direction: "out", SenderName: "我", From: preview.SelfID, Type: m.Type, Content: m.Content, Attachment: m.Attachment, Fragments: m.Fragments, Record: m.Record}
	}
	if _, err = a.db.Save(rows); err != nil {
		return err
	}
	if comment != "" {
		msg, err := preview.Post(target, protocol.Draft{Key: "local-" + rand.Text(), Text: comment}, now)
		if err != nil {
			return err
		}
		if _, err = a.db.Save([]im.Message{msg}); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) forwardLocal(dest string, merge bool) error {
	if err := a.forwardLocalRows(a.selection.rows, dest, merge, ""); err != nil {
		return err
	}
	if err := a.refresh(); err != nil {
		return err
	}
	return a.open(dest)
}

func (a *App) badge() {
	if a.SetBadge == nil {
		return
	}
	n := 0
	for _, p := range a.people {
		if !p.muted {
			n += p.unread
		}
	}
	if n != a.lastBadge {
		a.SetBadge(n)
		a.lastBadge = n
	}
}

// Inject a synthetic arrival only when explicitly requested in the preview.
func (a *App) sampleArrival(id string) { a.simulateArrival(id, false) }
func (a *App) simulateArrival(id string, mention bool) {
	if a.live != nil {
		return
	}
	chat := a.chatInfo(id)
	m := im.Message{ID: rand.Text(), ChatID: id, ChatName: chat.Name, ChatType: chat.Type, Created: time.Now().Unix(), Scope: "chat", Direction: "in", SenderName: chat.Name, Type: 4, Content: "这是本地提醒测试，点击会话查看。"}
	if mention {
		m.Mentioned = true
		m.Content = "@我 请确认一下最新方案。"
		if group := roster(id); len(group) > 0 {
			m.SenderName = group[0].name
		}
	}
	if _, err := a.db.Save([]im.Message{m}); err != nil {
		return
	}
	if id == a.active {
		_ = a.reloadTimeline(false)
	}
	_ = a.refresh()
	a.incoming(m)
}
