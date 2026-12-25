package desktop

import (
	"context"
	"crypto/rand"
	"slices"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type draftSender interface {
	Post(context.Context, protocol.Chat, protocol.Draft) (string, error)
}

// One attempt belongs to a particular text draft, attachment or topic.
// Keep the local file key separate from the remote key returned by Upload.
type sendAttempt struct {
	draft    *protocol.Draft
	uploaded string
}

func (r *sendAttempt) prepare(d protocol.Draft) protocol.Draft {
	old := r.draft
	if old != nil && old.Parent == d.Parent && old.Root == d.Root && old.InThread == d.InThread && old.SyncToChat == d.SyncToChat && old.Markdown == d.Markdown && old.Title == d.Title &&
		slices.Equal(old.Emotions, d.Emotions) && old.Sticker == d.Sticker && old.Text == d.Text && slices.Equal(old.Mentions, d.Mentions) &&
		((old.Attachment == nil && d.Attachment == nil) || (old.Attachment != nil && d.Attachment != nil && old.Attachment.Key == d.Attachment.Key)) {
		return *old
	}
	d = snapshotDraft(d)
	*r = sendAttempt{draft: &d}
	return d
}

func snapshotDraft(d protocol.Draft) protocol.Draft {
	d.Key = rand.Text()
	d.Mentions = slices.Clone(d.Mentions)
	d.Emotions = slices.Clone(d.Emotions)
	if d.Attachment != nil {
		ref := *d.Attachment
		d.Attachment = &ref
	}
	return d
}

// A failed local write after a positive receipt must never trigger a resend.
type sendResult struct {
	failure  string
	cacheErr error
}

func (a *App) dispatch(t *thread, retry *sendAttempt, draft protocol.Draft, file *localAsset, finish func(sendResult)) {
	l, chat := a.live, t.chat
	req := retry.prepare(draft)
	uploaded := retry.uploaded
	var task *progress
	if file != nil {
		task = newProgress(l.ctx, req.Attachment.Size)
		t.sendingFile = task
	}
	l.job(func() func() {
		ctx := l.ctx
		var err error
		if task != nil {
			ctx = task.ctx
			if uploaded == "" {
				uploaded, err = uploadFile(l.api.(mediaSender), chat, task, file, *req.Attachment)
			}
			ref := *req.Attachment
			ref.Key = uploaded
			req.Attachment = &ref
		}
		if req.InThread || req.Sticker.Key != "" {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
		}
		var id string
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			id, err = l.postDraft(ctx, chat, req)
		}
		return func() {
			if task != nil {
				task.stop()
				t.sendingFile = nil
			}
			if err != nil || id == "" {
				retry.uploaded = uploaded
				warning := "未确认发送结果，草稿已保留。请刷新核对后再重试"
				if task != nil {
					warning = uploadWarning(err, uploaded)
				}
				if l.observeAccess(err) {
					warning = err.Error()
				}
				finish(sendResult{failure: warning})
				return
			}
			*retry = sendAttempt{}
			m := outgoingMessage(chat, req, id, time.Now())
			finish(sendResult{cacheErr: a.acceptReceipt(t, m, file)})
		}
	})
}

func (l *connection) postDraft(ctx context.Context, chat protocol.Chat, req protocol.Draft) (string, error) {
	if req.InThread || req.Markdown || req.Title != "" || req.Sticker.Key != "" || req.Attachment != nil || len(req.Mentions) > 0 || len(req.Emotions) > 0 {
		if sender, ok := l.api.(draftSender); ok {
			return sender.Post(ctx, chat, req)
		}
	}
	return l.api.Send(ctx, chat, req.Key, req.Parent, req.Text)
}

func outgoingMessage(chat protocol.Chat, d protocol.Draft, id string, now time.Time) im.Message {
	m := im.Message{ID: id, ClientID: d.Key, ChatID: chat.ID, ChatName: chat.Name, ChatType: chat.Type,
		From: chat.SelfID, SenderName: "我", Direction: "out", Created: now.Unix(),
		Type: 4, Content: d.Text, Fragments: d.Emotions, Parent: d.Parent, Scope: "chat", Attachment: d.Attachment}
	if d.Sticker.Key == "" && d.Attachment == nil && len(d.Emotions) == 0 {
		if d.Markdown || d.Title != "" || protocol.HasMarkdownFence(d.Text) {
			m.Type = 2
			m.Content, m.Fragments = protocol.PreviewMarkdown(d.Title, d.Text)
		} else if len(d.Mentions) > 0 {
			if spans, err := im.SplitMentions(d.Text, d.Mentions); err == nil {
				pos := 0
				for _, sp := range spans {
					end := pos + len(sp.Text)
					if sp.UserID != "" {
						m.Fragments = append(m.Fragments, im.Fragment{Start: pos, End: end, MentionID: sp.UserID})
					}
					pos = end
				}
			}
		}
	}
	if d.InThread {
		m.Root, m.Anchor, m.Scope, m.ThreadID = d.Root, d.Root, "topic", d.Root
		if !d.SyncToChat && !chat.Thread {
			m.ThreadOnly = true
		}
	}
	if d.Sticker.Key != "" {
		m.Type, m.Content = im.StickerMessage, "[表情包]"
		m.Attachment = &im.Attachment{Key: d.Sticker.Key, Image: true, Name: "表情包"}
	}
	if f := d.Attachment; f != nil {
		m.Type, m.Content = im.FileMessage, "[文件] "+f.Name
		if f.Image {
			m.Type, m.Content = im.ImageMessage, "[图片]"
		}
	}
	return m
}
