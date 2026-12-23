package desktop

import (
	"crypto/rand"
	"strings"
	"time"

	"finch/internal/preview"
	"finch/internal/im"
	"finch/internal/im/protocol"
)

func (a *App) echo(p *contact, text string, attachment *im.Attachment, now time.Time) error {
	d := protocol.Draft{Key: "local-" + rand.Text(), Parent: p.reply.ID, Text: text, Attachment: attachment}
	if text != "" {
		d.Emotions = p.pickedEmoji()
		for _, who := range p.mentions {
			if who.UserID != previewAll {
				d.Mentions = append(d.Mentions, who)
			}
		}
	}
	return a.echoDraft(d, p.mentions, now)
}

func (a *App) echoDraft(d protocol.Draft, mentions []im.Mention, now time.Time) error {
	chat := a.chatInfo(a.active)
	if d.Attachment != nil && a.media.items[d.Attachment.Key] == nil {
		return protocol.ErrPacket
	}
	m, err := preview.Post(chat, d, now)
	if err != nil {
		return err
	}
	// Preview-only: group-wide mention flag is tracked locally.
	for _, who := range mentions {
		if who.UserID == previewAll && strings.Contains(d.Text, "@所有人") {
			m.MentionAll = true
		}
	}
	_, err = a.db.Sync([]im.Message{m})
	return err
}

func (a *App) recallPreview(m im.Message) error {
	removed, err := preview.Recall(m)
	if err != nil {
		return err
	}
	rows := []im.Message{removed}
	if _, err = a.db.Sync(rows); err != nil {
		return err
	}
	a.forgetRemoved(rows)
	if m.Attachment != nil && !a.db.HasAttachment(m.Attachment.Key) {
		a.media.remove(m.Attachment.Key)
	}
	if err = a.refresh(); err != nil {
		return err
	}
	return a.reloadTimeline(false)
}
