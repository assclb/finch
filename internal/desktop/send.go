package desktop

import (
	"context"
	"crypto/rand"
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

func allImageAssets(files []*localAsset) bool {
	if len(files) == 0 {
		return false
	}
	for _, f := range files {
		if f == nil || !f.ref.Image {
			return false
		}
	}
	return true
}

func (a *App) send(now time.Time) error {
	p := a.people[a.active]
	text := strings.TrimSpace(p.draft)
	if text == "" && len(p.attachments) == 0 {
		return nil
	}
	if a.live != nil {
		return a.submit(p, text)
	}
	for len(p.attachments) > 0 {
		if err := a.echo(p, "", &p.attachments[0].ref, now); err != nil {
			return err
		}
		p.attachments = p.attachments[1:]
	}
	if text != "" {
		if err := a.echo(p, text, nil, now); err != nil {
			return err
		}
	}
	p.title = ""
	p.draft = ""
	p.mentions = nil
	p.emoji = emojiDraft{}
	p.reply = im.Message{}
	a.input.markdown = false
	a.input.richPreview = false
	if err := a.refresh(); err != nil {
		return err
	}
	return a.open(a.active)
}

func (a *App) submit(p *contact, text string) error {
	l := a.live
	t := l.inbox[a.active]
	if !l.canSend(a.active) {
		return protocol.ErrReadOnly
	}
	if t.sending {
		return nil
	}
	mentions := selectedMentions(text, p.mentions)
	_, canPost := l.api.(draftSender)
	emotions := p.pickedEmoji()
	if !canPost {
		emotions = nil
	}
	if len(mentions) > 0 {
		if _, err := im.SplitMentions(text, mentions); err != nil || !canPost || !a.canMention() {
			t.warning = "提及对象不明确，请删除后重新选择"
			return nil
		}
	}
	chatID := a.active
	title := strings.TrimSpace(p.title)
	draft := protocol.Draft{
		Parent:   p.reply.ID,
		Title:    title,
		Text:     text,
		Mentions: mentions,
		Emotions: emotions,
		Markdown: a.input.markdown || title != "" || protocol.HasMarkdownFence(text),
	}
	if len(p.attachments) == 0 {
		a.enqueueText(t, p, draft)
		return nil
	}
	if _, ok := l.api.(mediaSender); !ok {
		return protocol.ErrReadOnly
	}
	// Single-message mixed text + images Post when all attachments are images and
	// there are no custom emotion runs requiring plain-text encoding.
	if text != "" && canPost && len(emotions) == 0 && allImageAssets(p.attachments) {
		a.sendMixedImagePost(chatID, t, p, draft)
		return nil
	}
	var caption *protocol.Draft
	if text != "" {
		c := draft
		caption = &c
	}
	batch := &fileBatch{
		files:       slices.Clone(p.attachments),
		caption:     caption,
		reply:       p.reply,
		rawDraft:    p.draft,
		rawTitle:    p.title,
		rawMentions: slices.Clone(p.mentions),
		rawEmoji:    emojiDraft{text: p.emoji.text, runs: slices.Clone(p.emoji.runs)},
		wasMarkdown: a.input.markdown,
		total:       len(p.attachments),
	}
	// Detach and clear the composer immediately so the user can keep typing
	// their next message without waiting for uploads or losing focus.
	p.attachments = nil
	p.title, p.draft, p.mentions, p.emoji, p.reply = "", "", nil, emojiDraft{}, im.Message{}
	a.input.markdown = false
	a.input.richPreview = false
	t.batch = batch
	a.sendNextFile(chatID, t, p)
	return nil
}

func (a *App) sendMixedImagePost(chatID string, t *thread, p *contact, draft protocol.Draft) {
	l := a.live
	sender, ok := l.api.(mediaSender)
	if !ok {
		t.warning = "当前连接不支持图文混排发送"
		return
	}
	files := slices.Clone(p.attachments)
	reply := p.reply
	rawDraft, rawTitle := p.draft, p.title
	rawMentions := slices.Clone(p.mentions)
	rawEmoji := emojiDraft{text: p.emoji.text, runs: slices.Clone(p.emoji.runs)}
	wasMarkdown := a.input.markdown

	p.attachments = nil
	p.title, p.draft, p.mentions, p.emoji, p.reply = "", "", nil, emojiDraft{}, im.Message{}
	a.input.markdown = false
	a.input.richPreview = false

	var totalSize int64
	for _, f := range files {
		totalSize += f.ref.Size
	}
	task := newProgress(l.ctx, totalSize)
	t.sending = true
	t.sendingFile = task
	t.warning = ""
	chat := t.chat
	draft.Key = rand.Text()
	draft.Markdown = draft.Markdown || wasMarkdown

	l.job(func() func() {
		defer task.stop()
		uploaded := make([]im.Attachment, 0, len(files))
		for _, f := range files {
			key, err := uploadFile(sender, chat, task, f, f.ref)
			if err != nil {
				return func() {
					t.sending = false
					t.sendingFile = nil
					l.observeAccess(err)
					t.warning = "图片上传失败，草稿已保留"
					a.restoreFailedBatch(t, p, &fileBatch{
						files: files, caption: &draft, reply: reply,
						rawDraft: rawDraft, rawTitle: rawTitle, rawMentions: rawMentions, rawEmoji: rawEmoji, wasMarkdown: wasMarkdown,
					})
				}
			}
			att := f.ref
			att.Key = key
			uploaded = append(uploaded, att)
		}
		if task.ctx.Err() != nil {
			return func() {
				t.sending = false
				t.sendingFile = nil
				t.warning = "已取消发送，草稿已保留"
				a.restoreFailedBatch(t, p, &fileBatch{
					files: files, caption: &draft, reply: reply,
					rawDraft: rawDraft, rawTitle: rawTitle, rawMentions: rawMentions, rawEmoji: rawEmoji, wasMarkdown: wasMarkdown,
				})
			}
		}
		draft.Images = uploaded
		ctx, cancel := context.WithTimeout(task.ctx, 20*time.Second)
		defer cancel()
		msgID, err := sender.Post(ctx, chat, draft)
		return func() {
			t.sending = false
			t.sendingFile = nil
			if err != nil {
				l.observeAccess(err)
				t.warning = "图文消息发送失败，草稿已保留"
				a.restoreFailedBatch(t, p, &fileBatch{
					files: files, caption: &draft, reply: reply,
					rawDraft: rawDraft, rawTitle: rawTitle, rawMentions: rawMentions, rawEmoji: rawEmoji, wasMarkdown: wasMarkdown,
				})
				return
			}
			content, frags := protocol.PreviewDraft(draft)
			m := im.Message{
				ID: msgID, ClientID: draft.Key, ChatID: chat.ID, ChatName: chat.Name, ChatType: chat.Type,
				From: chat.SelfID, SenderName: "我", Direction: "out", Type: 2,
				Content: content, Fragments: frags, Parent: draft.Parent,
				Created: time.Now().Unix(), Scope: "chat",
			}
			m.Scope, m.Anchor = m.ResolveScope("", chat.Thread)
			cacheErr := a.acceptReceipt(t, m, nil)
			if cacheErr == nil {
				for i, f := range files {
					bindMsg := m
					attCopy := uploaded[i]
					bindMsg.Attachment = &attCopy
					a.bindAsset(bindMsg, f)
				}
			} else {
				t.warning = "消息已发送，请刷新查看"
			}
			if a.active == chatID {
				_ = a.reloadTimeline(false)
				if !a.chat.newer && a.chat.match == "" {
					a.chat.feed.ScrollToEnd()
				}
			}
		}
	})
}

func (a *App) sendNextFile(chatID string, t *thread, p *contact) {
	b := t.batch
	if b == nil || len(b.files) == 0 {
		t.sending = false
		t.batch = nil
		if b != nil && b.caption != nil {
			a.enqueueText(t, nil, *b.caption)
		}
		return
	}
	file := b.files[0]
	fileDraft := protocol.Draft{Parent: b.reply.ID, Attachment: &file.ref}
	t.sending, t.warning = true, ""
	a.dispatch(t, &t.fileAttempt, fileDraft, file, func(result sendResult) {
		if result.failure != "" {
			t.sending = false
			t.warning = result.failure
			a.restoreFailedBatch(t, p, b)
			return
		}
		if result.cacheErr != nil {
			t.warning = "消息已发送，请刷新查看"
		}
		if a.active == chatID {
			_ = a.reloadTimeline(false)
			if !a.chat.newer && a.chat.match == "" {
				a.chat.feed.ScrollToEnd()
			}
		}
		b.files = b.files[1:]
		b.sent++
		if len(b.files) > 0 {
			if !a.live.canSend(chatID) {
				t.sending = false
				t.warning = "剩余草稿未发送"
				a.restoreFailedBatch(t, p, b)
				return
			}
			a.sendNextFile(chatID, t, p)
			return
		}
		t.sending = false
		caption := b.caption
		t.batch = nil
		if caption != nil {
			if !a.live.canSend(chatID) {
				t.warning = "剩余草稿未发送"
				a.enqueueRejectedText(t, *caption)
				return
			}
			a.enqueueText(t, nil, *caption)
		}
	})
}

func (a *App) restoreFailedBatch(t *thread, p *contact, b *fileBatch) {
	t.batch = nil
	if b == nil {
		return
	}
	if len(b.files) > 0 {
		p.attachments = append(slices.Clone(b.files), p.attachments...)
	}
	if p.reply.ID == "" && b.reply.ID != "" {
		p.reply = b.reply
	}
	if b.caption != nil {
		if strings.TrimSpace(p.draft) == "" && strings.TrimSpace(p.title) == "" {
			p.draft = b.rawDraft
			p.title = b.rawTitle
			p.mentions = slices.Clone(b.rawMentions)
			p.emoji = emojiDraft{text: b.rawEmoji.text, runs: slices.Clone(b.rawEmoji.runs)}
			a.input.markdown = b.wasMarkdown
		} else {
			a.enqueueRejectedText(t, *b.caption)
		}
	}
}
