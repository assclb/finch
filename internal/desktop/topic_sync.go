package desktop

import (
	"context"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type summarySource interface {
	TopicSummaries(context.Context, protocol.Chat, map[string]string) (map[string]protocol.TopicSummary, error)
}

// One optional lookup per history page. Conversation loading never waits
// for reply snippets, and a failure leaves the current history untouched.
func (a *App) topicSummaries(chat protocol.Chat, page []im.Message) {
	l := a.live
	src, ok := l.api.(summarySource)
	if !ok || chat.Type == im.Direct {
		return
	}
	roots := make(map[string]string)
	for _, m := range page {
		if m.Scope == "topic" && !m.Removed && m.ThreadID != "" && m.ThreadID != "0" && !m.IsTopicReply() {
			roots[m.ThreadID] = m.ID
		}
	}
	if len(roots) == 0 {
		return
	}
	generation := l.generation
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		summaries, err := src.TopicSummaries(ctx, chat, roots)
		return func() {
			if err != nil || l.generation != generation || chat.ID != a.active {
				return
			}
			var updates []im.Message
			for root, s := range summaries {
				m, e := a.db.Get(chat.ID, root)
				if e != nil || m.Removed || roots[m.ThreadID] != root {
					continue
				}
				if m.ThreadEnd != s.Last || m.ThreadReplies != s.Count {
					m.ThreadEnd, m.ThreadReplies = s.Last, s.Count
					updates = append(updates, m)
				}
				updates = append(updates, s.Replies...)
			}
			if len(updates) > 0 {
				if n, e := a.syncHistory(updates); e == nil && n > 0 {
					_ = a.reloadTimeline(false)
				}
			}
		}
	})
}
