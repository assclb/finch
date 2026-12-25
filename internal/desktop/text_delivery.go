package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type deliveryPhase uint8

const (
	queuedText deliveryPhase = iota
	sendingText
	checkingText
	uncertainText
	rejectedText
)

// Only the UI thread mutates a delivery. An intentional new send gets a new
// message CID even for identical text. Only an explicit retry keeps its CID.
type textDelivery struct {
	draft        protocol.Draft
	created      time.Time
	phase        deliveryPhase
	confirmRetry bool
	stopCheck    context.CancelFunc
}

func (a *App) enqueueText(t *thread, p *contact, draft protocol.Draft) {
	d := &textDelivery{draft: snapshotDraft(draft), created: time.Now()}
	t.outbox = append(t.outbox, d)
	t.warning = ""
	if p != nil {
		p.title, p.draft, p.reply, p.mentions, p.emoji = "", "", im.Message{}, nil, emojiDraft{}
		a.input.markdown = false
		a.input.richPreview = false
	}
	if a.active == t.chat.ID && !a.chat.newer && a.chat.match == "" {
		a.chat.feed.ScrollToEnd()
	}
	a.advanceText(t)
}

func (a *App) enqueueRejectedText(t *thread, draft protocol.Draft) {
	d := &textDelivery{draft: snapshotDraft(draft), created: time.Now(), phase: rejectedText}
	t.outbox = append(t.outbox, d)
	if a.active == t.chat.ID && !a.chat.newer && a.chat.match == "" {
		a.chat.feed.ScrollToEnd()
	}
}

// Serialize writes in each conversation. Read-back never blocks the next send.
func (a *App) advanceText(t *thread) {
	l, chat := a.live, t.chat
	var next *textDelivery
	for _, d := range t.outbox {
		if d.phase == sendingText {
			return
		}
		if d.phase == queuedText {
			if !l.canSend(chat.ID) {
				d.phase = rejectedText
			} else if next == nil {
				next = d
			}
		}
	}
	if next == nil {
		return
	}
	next.phase = sendingText
	req := next.draft
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 20*time.Second)
		defer cancel()
		id, err := l.postDraft(ctx, chat, req)
		return func() {
			if !slices.Contains(t.outbox, next) {
				return // A push already settled this attempt, even if the request timed out.
			}
			switch {
			case err == nil && validReceiptID(id):
				t.removeText(next)
				m := outgoingMessage(chat, req, id, next.created)
				if e := a.acceptReceipt(t, m, nil); e != nil || a.active == chat.ID && a.reloadTimeline(false) != nil {
					t.warning = "消息已发送，请刷新查看"
				}
			case l.observeAccess(err), errors.Is(err, protocol.ErrSendRejected):
				next.phase = rejectedText
			default:
				a.checkText(t, next)
			}
			a.advanceText(t)
		}
	})
}

func validReceiptID(id string) bool {
	return strings.TrimSpace(id) != "" && id != "0" && !strings.HasPrefix(id, "-")
}

func (t *thread) removeText(d *textDelivery) {
	if i := slices.Index(t.outbox, d); i >= 0 {
		if d.stopCheck != nil {
			d.stopCheck()
		}
		t.outbox = slices.Delete(t.outbox, i, i+1)
	}
}

func (d *textDelivery) matches(chat protocol.Chat, m im.Message) bool {
	return m.ChatID == chat.ID && m.Direction == "out" && m.From == chat.SelfID &&
		m.ClientID != "" && m.ClientID == d.draft.Key && validReceiptID(m.ID)
}

func (a *App) confirmTexts(rows []im.Message) {
	for _, m := range rows {
		t := a.live.inbox[m.ChatID]
		if t == nil || len(t.outbox) == 0 || t.chat.SelfID != a.live.account.ID {
			continue
		}
		for _, d := range t.outbox {
			if d.matches(t.chat, m) {
				t.removeText(d)
				a.advanceText(t)
				break
			}
		}
	}
}

func (a *App) checkText(t *thread, d *textDelivery) {
	l, chat := a.live, t.chat
	automatic := d.phase == sendingText
	ctx, cancel := context.WithTimeout(l.ctx, 6*time.Second)
	d.phase, d.confirmRetry, d.stopCheck = checkingText, false, cancel
	l.job(func() func() {
		defer cancel()
		// Let the usual push win without an extra inbox/history request.
		if automatic {
			select {
			case <-ctx.Done():
				return func() {}
			case <-time.After(300 * time.Millisecond):
			}
		}
		m, err := d.lookup(ctx, l.api, chat)
		return func() {
			if !slices.Contains(t.outbox, d) {
				return
			}
			d.phase, d.stopCheck = uncertainText, nil
			if err != nil {
				l.observeAccess(err)
				return
			}
			if m.ID != "" {
				// Only apply the exact match. A stale history page must not roll
				// back other edits, recalls or the user's current scroll position.
				if a.applyPush([]im.Message{m}) != nil {
					t.removeText(d)
					t.warning = "消息已发送，请刷新查看"
				}
			}
		}
	})
}

// History ends at chat.Position. The pre-send position cannot include a new
// message, so first obtain the latest position without navigating the inbox.
func (d *textDelivery) lookup(ctx context.Context, api Service, chat protocol.Chat) (im.Message, error) {
	box, err := api.List(ctx, chat.SelfID, "")
	if err != nil {
		return im.Message{}, err
	}
	if box.Account.ID != chat.SelfID {
		return im.Message{}, protocol.ErrAccount
	}
	for _, fresh := range box.Chats {
		if fresh.ID == chat.ID && fresh.SelfID == chat.SelfID {
			if d.matches(chat, fresh.Last) {
				return fresh.Last, nil
			}
			chat.Position = max(chat.Position, fresh.Position)
			chat.HasMessages = chat.HasMessages || fresh.HasMessages
			break
		}
	}
	page, err := api.History(ctx, chat, "")
	if err == nil {
		for _, m := range page.Messages {
			if d.matches(chat, m) {
				return m, nil
			}
		}
	}
	return im.Message{}, err
}
