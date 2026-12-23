package desktop

import (
	"context"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

const recallReeditTTL = 5 * time.Minute

type recalledDraft struct {
	text     string
	title    string
	markdown bool
	mentions []im.Mention
	emoji    emojiDraft
	at       time.Time
}

// Optional on top of the basic conversation service.
type messageActions interface {
	Recall(context.Context, im.Message) error
	React(context.Context, protocol.Chat, string, string, bool) error
	ReadThrough(context.Context, protocol.Chat, int32, []string) (int, error)
	ForwardWithKeys(context.Context, protocol.Chat, []string, bool, []string) ([]string, error)
}

type actionUpdate struct {
	reaction string
	remove   bool
	busy     bool
	label    string
	until    time.Time
}

func (a *App) actionBusy(m im.Message) bool {
	if a.live == nil {
		return false
	}
	u := a.live.updates[ref(m)]
	return u != nil && (u.busy || time.Now().Before(u.until))
}

func (a *App) actionStatus(c *ui.Context, m im.Message) {
	u := a.live.updates[ref(m)]
	if u == nil {
		return
	}
	if !u.until.IsZero() {
		if d := time.Until(u.until); d > 0 {
			c.After(d)
		} else {
			u.label = "撤回尚未确认，请刷新或重试"
		}
	}
	ui.Text(c, u.label).FontSize(12).TextColor(colors(c).muted)
}

func (a *App) canRecall(m im.Message) bool {
	if m.Removed || m.Direction != "out" || m.ChatID != a.active || !a.writable(m.ChatID) || a.actionBusy(m) {
		return false
	}
	if a.live == nil {
		return m.ClientID != ""
	}
	return m.From == a.live.account.ID && m.ID != ""
}

func (a *App) rememberRecalled(m im.Message) {
	if m.Direction != "out" || m.Removed || m.Attachment != nil || (m.Type != 4 && m.Type != 2) {
		return
	}
	text := strings.TrimSpace(m.Content)
	if text == "" {
		return
	}
	var mentions []im.Mention
	var emotions []im.Fragment
	seenMention := map[string]bool{}
	for _, f := range m.Fragments {
		if f.Start < 0 || f.End <= f.Start || f.End > len(m.Content) {
			continue
		}
		if f.MentionID != "" && !seenMention[f.MentionID] {
			seenMention[f.MentionID] = true
			name := strings.TrimPrefix(strings.TrimSpace(m.Content[f.Start:f.End]), "@")
			if name != "" {
				mentions = append(mentions, im.Mention{Name: name, UserID: f.MentionID})
			}
		}
		if f.Emotion != "" {
			emotions = append(emotions, f)
		}
	}
	title := ""
	body := m.Content
	isMarkdown := m.Type == 2
	if isMarkdown && len(m.Fragments) > 0 && m.Fragments[0].Heading && m.Fragments[0].Start == 0 && m.Fragments[0].End <= len(m.Content) {
		title = strings.TrimSpace(m.Content[:m.Fragments[0].End])
		body = strings.TrimLeft(m.Content[m.Fragments[0].End:], "\n")
	}
	if a.recalled == nil {
		a.recalled = make(map[messageRef]recalledDraft)
	}
	if len(a.recalled) >= 16 {
		var oldestKey messageRef
		var oldestAt time.Time
		for k, v := range a.recalled {
			if oldestAt.IsZero() || v.at.Before(oldestAt) {
				oldestKey, oldestAt = k, v.at
			}
		}
		delete(a.recalled, oldestKey)
	}
	ed := emojiDraft{text: body}
	if !isMarkdown && len(emotions) > 0 {
		ed.runs = emotions
	}
	a.recalled[ref(m)] = recalledDraft{
		text:     body,
		title:    title,
		markdown: isMarkdown,
		mentions: mentions,
		emoji:    ed,
		at:       time.Now(),
	}
}

func (a *App) canReeditRecall(m im.Message) bool {
	if !m.Removed || m.Direction != "out" || len(a.recalled) == 0 {
		return false
	}
	rec, ok := a.recalled[ref(m)]
	if !ok || strings.TrimSpace(rec.text) == "" {
		return false
	}
	if time.Since(rec.at) > recallReeditTTL {
		delete(a.recalled, ref(m))
		return false
	}
	return true
}

func (a *App) reeditRecall(c *ui.Context, m im.Message) {
	rec, ok := a.recalled[ref(m)]
	if !ok {
		return
	}
	p := a.people[m.ChatID]
	if p == nil {
		return
	}
	p.edit = nil
	p.draft = rec.text
	p.title = rec.title
	p.mentions = slices.Clone(rec.mentions)
	p.emoji = emojiDraft{text: rec.text, runs: slices.Clone(rec.emoji.runs)}
	a.input.markdown = rec.markdown && a.live != nil && a.live.canSend(m.ChatID)
	a.input.richPreview = false
	a.input.dismissPicker()
	a.input.focusDraft = true
	if c != nil {
		a.input.composer.Focus(c)
	}
}

func (a *App) recall(m im.Message) {
	if !a.canRecall(m) {
		return
	}
	a.rememberRecalled(m)
	l := a.live
	if l == nil {
		if a.recallPreview(m) != nil {
			a.problem = "撤回失败"
		}
		return
	}
	key := ref(m)
	u := &actionUpdate{busy: true, label: "正在撤回…"}
	l.updates[key] = u
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 15*time.Second)
		defer cancel()
		err := l.actions.Recall(ctx, m)
		return func() {
			// A push can arrive before the request returns.
			l.observeAccess(err)
			if l.updates[key] != u {
				return
			}
			u.busy = false
			if err != nil {
				u.label = "撤回失败，请重试"
				return
			}
			u.label = "等待撤回确认"
			u.until = time.Now().Add(15 * time.Second)
			if a.active == m.ChatID {
				a.fetch("")
			}
		}
	})
}
