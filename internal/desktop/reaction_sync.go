package desktop

import (
	"context"
	"errors"
	"slices"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type reactionSource interface {
	Reactions(context.Context, protocol.Chat, []string) (map[string][]protocol.Reaction, error)
}

// Keep only the current conversation and open topic. A nil slice can
// represent a successfully checked message with no reactions.
type reactionWindow struct {
	rows     map[string][]protocol.Reaction
	checked  map[string]bool
	loading  *uint64
	revision uint64
	picker   reactionPicker
}

func (w *reactionWindow) invalidate(id string) {
	if w.checked[id] || w.loading != nil {
		delete(w.checked, id)
		w.revision++
	}
}
func (w *reactionWindow) reload() { clear(w.checked); w.revision++ }

func (a *App) syncReactions() {
	l := a.live
	if l == nil || a.hidden || a.active == "" || l.loading == a.active {
		return
	}
	src, ok := l.api.(reactionSource)
	if !ok {
		return
	}
	w := &a.chat.responses
	if w.loading != nil {
		return
	}
	if w.rows == nil {
		w.rows = make(map[string][]protocol.Reaction)
	}
	if w.checked == nil {
		w.checked = make(map[string]bool)
	}
	var ids []string
	add := func(rows []im.Message) {
		for i := len(rows) - 1; i >= 0 && len(ids) < 50; i-- {
			m := rows[i]
			if m.ID != "" && m.ChatID == a.active && !m.Removed && m.Type != im.SystemMessage && !w.checked[m.ID] && !l.recalled[ref(m)] && !a.actionBusy(m) && !slices.Contains(ids, m.ID) {
				ids = append(ids, m.ID)
			}
		}
	}
	if a.pane.name == "话题" {
		add(a.pane.topic.page.Messages)
	}
	add(a.chat.rows)
	if len(ids) == 0 {
		return
	}
	if len(w.checked)+len(w.rows) > 512 {
		keep := map[string]bool{}
		for _, m := range a.chat.rows {
			keep[m.ID] = true
		}
		for _, m := range a.pane.topic.page.Messages {
			keep[m.ID] = true
		}
		for id := range w.checked {
			if !keep[id] {
				delete(w.checked, id)
			}
		}
		for id := range w.rows {
			if !keep[id] {
				delete(w.rows, id)
			}
		}
	}
	chat, version := l.inbox[a.active].chat, w.revision
	w.loading = &version
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		rows, err := src.Reactions(ctx, chat, ids)
		return func() {
			if a.active != chat.ID || w.loading != &version {
				return
			}
			w.loading = nil
			if version != w.revision {
				return
			}
			for _, id := range ids {
				if l.recalled[messageRef{chat.ID, id}] {
					continue
				}
				w.checked[id] = true
				if err == nil {
					groups, found := rows[id]
					w.rows[id] = groups
					if cur := l.inbox[chat.ID]; cur != nil {
					cur.updateSummary(id, groups)
				}
					key := messageRef{chat.ID, id}
					// A delayed push can settle an uncertain response. Never
					// dismiss a different action or infer removal from a missing row.
					if u := l.updates[key]; found && u != nil && u.reaction != "" && !u.busy {
						mine := slices.ContainsFunc(groups, func(g protocol.Reaction) bool { return g.Kind == u.reaction && g.Mine })
						if mine != u.remove {
							delete(l.updates, key)
						}
					}
				}
			}
		}
	})
}

func (a *App) reacted(m im.Message, kind string) bool {
	if a.live == nil {
		return a.reactions[reactionKey(m)] == kind
	}
	for _, group := range a.chat.responses.rows[m.ID] {
		if group.Kind == kind {
			return group.Mine
		}
	}
	return false
}

func (a *App) reactConnected(m im.Message, kind string) {
	if !a.writable(m.ChatID) || m.ChatID != a.active || a.actionBusy(m) {
		return
	}
	l := a.live
	chat := l.inbox[m.ChatID].chat
	key := ref(m)
	remove := a.reacted(m, kind)
	u := &actionUpdate{busy: true, label: "正在更新回应…"}
	l.updates[key] = u
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 15*time.Second)
		defer cancel()
		err := l.actions.React(ctx, chat, m.ID, kind, remove)
		return func() {
			l.observeAccess(err)
			if l.updates[key] != u {
				return
			}
			if errors.Is(err, protocol.ErrReactionUnconfirmed) || errors.Is(err, context.DeadlineExceeded) {
				*u = actionUpdate{label: "回应尚未确认，请刷新查看", reaction: kind, remove: remove}
				if a.active == chat.ID {
					a.chat.responses.invalidate(m.ID)
				}
				return
			}
			if err != nil {
				*u = actionUpdate{label: "回应更新失败，请重试"}
				return
			}
			delete(l.updates, key)
			if a.active != m.ChatID {
				if t := l.inbox[m.ChatID]; t != nil && t.summary.id == m.ID {
					t.summary = reactionSummary{}
				}
				return
			}
			w := &a.chat.responses
			if w.rows == nil {
				w.rows = make(map[string][]protocol.Reaction)
			}
			groups := w.rows[m.ID]
			i := slices.IndexFunc(groups, func(g protocol.Reaction) bool { return g.Kind == kind })
			if i < 0 && !remove {
				groups = append(groups, protocol.Reaction{Kind: kind})
				i = len(groups) - 1
			}
			if i >= 0 && groups[i].Mine == remove {
				g := &groups[i]
				g.Mine = !remove
				if remove {
					g.Count--
					g.People = slices.DeleteFunc(g.People, func(id string) bool { return id == chat.SelfID })
					if g.Count <= 0 {
						groups = slices.Delete(groups, i, i+1)
					}
				} else {
					g.Count++
					g.People = append(g.People, chat.SelfID)
				}
			}
			w.rows[m.ID] = groups
			if cur := l.inbox[chat.ID]; cur != nil {
				cur.updateSummary(m.ID, groups)
			}
			w.invalidate(m.ID)
		}
	})
}
