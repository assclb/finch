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

type messageEditor interface {
	Edit(context.Context, protocol.Chat, im.Message, string) (im.Message, error)
}

type draftMessageEditor interface {
	EditDraft(context.Context, protocol.Chat, im.Message, protocol.Draft) (im.Message, error)
}

// Edits are separate from the composer's pending text, files and reply.
type messageEdit struct {
	original      im.Message
	title         string
	text, problem string
	isPost        bool
	mentions      []im.Mention
	emoji         emojiDraft
	saving        bool
}

func editable(m im.Message) bool {
	if m.Direction != "out" || m.Removed || m.Attachment != nil || (m.Type != 4 && m.Type != 2) {
		return false
	}
	for _, f := range m.Fragments {
		if f.Photo != nil {
			return false
		}
		// Prevent lossy edits on rich Posts containing structures that cannot round-trip cleanly.
		if m.Type == 2 && (f.Code || f.Emotion != "" || f.Href != "") {
			return false
		}
	}
	return true
}

func (a *App) canEdit(m im.Message) bool {
	if !editable(m) {
		return false
	}
	if a.live == nil {
		return true
	}
	_, ok := a.live.api.(messageEditor)
	if !ok {
		_, ok = a.live.api.(draftMessageEditor)
	}
	return ok && m.ChatID == a.active && m.From == a.live.account.ID && m.ID != "" && a.live.canSend(m.ChatID) && !a.actionBusy(m)
}

func (a *App) startEdit(p *contact, m im.Message) {
	if p == nil || !a.canEdit(m) {
		return
	}
	title := ""
	body := m.Content
	isPost := m.Type == 2
	if isPost && len(m.Fragments) > 0 && m.Fragments[0].Heading && m.Fragments[0].Start == 0 && m.Fragments[0].End <= len(m.Content) {
		title = strings.TrimSpace(m.Content[:m.Fragments[0].End])
		body = strings.TrimLeft(m.Content[m.Fragments[0].End:], "\n")
	}
	var mentions []im.Mention
	var emotions []im.Fragment
	seen := map[string]bool{}
	for _, f := range m.Fragments {
		if f.Start < 0 || f.End <= f.Start || f.End > len(m.Content) {
			continue
		}
		if f.MentionID != "" && !seen[f.MentionID] {
			seen[f.MentionID] = true
			name := strings.TrimPrefix(strings.TrimSpace(m.Content[f.Start:f.End]), "@")
			if name != "" {
				mentions = append(mentions, im.Mention{Name: name, UserID: f.MentionID})
			}
		}
		if f.Emotion != "" && !isPost {
			emotions = append(emotions, f)
		}
	}
	p.edit = &messageEdit{
		original: m,
		title:    title,
		text:     body,
		isPost:   isPost,
		mentions: mentions,
		emoji:    emojiDraft{text: body, runs: emotions},
	}
	a.input.dismissPicker()
}

func (a *App) saveEdit(p *contact) {
	e := p.edit
	if e == nil || e.saving || a.people[a.active] != p || e.original.ChatID != a.active {
		return
	}
	text := strings.TrimSpace(e.text)
	title := strings.TrimSpace(e.title)
	if text == "" && title == "" {
		return
	}
	m, err := a.db.Get(a.active, e.original.ID)
	if err != nil || !editable(m) || m.Updated != e.original.Updated || m.Content != e.original.Content {
		e.problem = "原消息已变化，请取消后重新打开"
		return
	}
	origTitle := ""
	origBody := m.Content
	if m.Type == 2 && len(m.Fragments) > 0 && m.Fragments[0].Heading && m.Fragments[0].Start == 0 && m.Fragments[0].End <= len(m.Content) {
		origTitle = strings.TrimSpace(m.Content[:m.Fragments[0].End])
		origBody = strings.TrimLeft(m.Content[m.Fragments[0].End:], "\n")
	}
	if text == strings.TrimSpace(origBody) && title == origTitle {
		p.edit = nil
		a.input.focusDraft = true
		return
	}
	e.emoji.sync(e.text)
	mentions := slices.DeleteFunc(slices.Clone(e.mentions), func(mt im.Mention) bool {
		return !strings.Contains(text, "@"+mt.Name)
	})
	draft := protocol.Draft{
		Title:    title,
		Text:     text,
		Markdown: e.isPost || title != "" || protocol.HasMarkdownFence(text),
		Mentions: mentions,
	}
	if !draft.Markdown {
		draft.Emotions = e.emoji.trimmedRuns(e.text)
	}
	if a.live != nil {
		a.saveLiveEdit(p, e, m, draft)
		return
	}
	if draft.Markdown {
		m.Type = 2
		m.Content, m.Fragments = protocol.PreviewMarkdown(title, text)
	} else {
		m.Content = text
		m.Fragments = draft.Emotions
	}
	m.Updated = max(time.Now().Unix(), m.Updated+1, m.Created+1)
	m.MentionAll = m.MentionAll && strings.Contains(text, "@所有人")
	if n, err := a.db.Sync([]im.Message{m}); err != nil || n != 1 {
		e.problem = "修改未保存，请重试"
		return
	}
	delete(p.readers, m.ID)
	if p.reply.ID == m.ID {
		p.reply = m
	}
	if a.refresh() != nil || a.reloadTimeline(false) != nil {
		a.problem = "修改已保存，请重新打开会话"
	}
	if a.pane.name == "话题" {
		a.loadTopic()
	}
	p.edit = nil
	a.input.focusDraft = true
}

func (a *App) saveLiveEdit(p *contact, e *messageEdit, m im.Message, draft protocol.Draft) {
	l := a.live
	draftEditor, hasDraft := l.api.(draftMessageEditor)
	editor, hasPlain := l.api.(messageEditor)
	t := l.inbox[a.active]
	if (!hasDraft && !hasPlain) || t == nil || !l.canSend(a.active) {
		e.problem = "当前连接不支持编辑"
		return
	}
	chatID := a.active
	chat := t.chat
	e.saving = true
	e.problem = ""
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 15*time.Second)
		defer cancel()
		var updated im.Message
		var err error
		if hasDraft {
			updated, err = draftEditor.EditDraft(ctx, chat, m, draft)
		} else {
			updated, err = editor.Edit(ctx, chat, m, draft.Text)
		}
		return func() {
			e.saving = false
			if err != nil {
				l.observeAccess(err)
				e.problem = "修改失败，请重试"
				return
			}
			if updated.ChatName == "" {
				updated.ChatName = m.ChatName
			}
			if updated.ChatType == 0 {
				updated.ChatType = m.ChatType
			}
			if updated.Scope == "" {
				updated.Scope, updated.Anchor = m.Scope, m.Anchor
			}
			if updated.Position == 0 {
				updated.Position = m.Position
			}
			if updated.Updated <= m.Updated {
				updated.Updated = max(time.Now().Unix(), m.Updated+1, m.Created+1)
			}
			if l.recalled[ref(updated)] {
				if p.edit == e {
					p.edit = nil
				}
				return
			}
			n, err := a.db.Sync([]im.Message{updated})
			if err != nil {
				e.problem = "已提交到飞书，本地刷新失败"
				return
			}
			if n > 0 {
				if cur := l.inbox[chatID]; cur != nil && cur.last.ID == updated.ID {
					a.previewLast(cur, updated)
				}
				if p.reply.ID == updated.ID {
					p.reply = updated
				}
			}
			if p.edit == e {
				p.edit = nil
				a.input.focusDraft = true
			}
			if a.active == chatID {
				_ = a.reloadTimeline(false)
			}
			if a.pane.name == "话题" && a.pane.topic.key.Chat == chatID {
				a.loadTopic()
			}
		}
	})
}

func (a *App) editBox(c *ui.Context, p *contact) {
	e := p.edit
	pal := colors(c)
	ui.Column(c.Key(ref(e.original))).Margin(0, 20, 18).Padding(12).Shrink(0).Gap(8).Radius(12).Background(pal.composer).Border(1, pal.focus).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			symbol(c, "pencil", 14, pal.blue)
			label := "编辑消息"
			if e.isPost {
				label = "编辑富文本消息"
			}
			ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(pal.blue)
			ui.Text(c, e.problem).FontSize(12).TextColor(pal.danger)
		})
		if e.isPost {
			ti := ui.TextInputBase(c.Key("edit-title"), &e.title).Label("编辑标题").FontSize(14.5).FontWeight(650).
				TextColor(pal.ink).Placeholder("标题（可选）").PlaceholderColor(pal.muted).Padding(2, 3, 4, 3).WidthPercent(100)
			if e.saving {
				ti.Disabled(true)
			}
			ui.Box(c).Height(1).WidthPercent(100).Background(pal.rule)
		}
		maxLines := 5
		if e.isPost {
			maxLines = 9
		}
		input := ui.TextAreaBase(c, &e.text).Label("修改消息内容").Lines(2, maxLines).FontSize(14.5).TextColor(pal.ink).AutoFocus()
		if e.saving {
			input.Disabled(true)
		}
		if !e.isPost {
			e.emoji.sync(e.text)
			e.emoji.decorate(input, pal.composer)
		}
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "Esc 取消    "+a.sendKeyHint()+" 保存").FontSize(12).TextColor(pal.muted)
			ui.Spacer(c)
			if !e.saving && action(c, "取消编辑") {
				p.edit = nil
				a.input.focusDraft = true
				return
			}
			empty := e.saving || (strings.TrimSpace(e.text) == "" && strings.TrimSpace(e.title) == "")
			color := pal.primary
			if empty {
				color = pal.disabled
			}
			label := "保存修改"
			if e.saving {
				label = "保存中…"
			}
			b := ui.ButtonBase(c).Label("保存修改").Height(30).PaddingX(12).Radius(7).Background(color).Disabled(empty)
			b.Children(func() { ui.Text(c, label).TextColor(white).FontSize(13).FontWeight(550) })
			a.bindSubmitKey(input, &e.text, func() bool {
				return !e.saving && (strings.TrimSpace(e.text) != "" || strings.TrimSpace(e.title) != "")
			}, func() { a.saveEdit(p) })
			if !empty && (b.Clicked() || input.Shortcut(ui.Cmd, ui.KeyEnter)) {
				a.saveEdit(p)
			}
		})
	})
}
