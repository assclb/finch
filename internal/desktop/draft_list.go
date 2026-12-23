package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (p *contact) pendingMessage() (kind, text string) {
	text = strings.TrimSpace(p.draft)
	switch {
	case len(p.attachments) > 0:
		kind = number(len(p.attachments)) + " 个附件"
		if text == "" {
			text = p.attachments[0].ref.Name
		}
	case p.reply.ID != "":
		kind = "引用回复"
		if text == "" {
			text = p.reply.SenderName + "  " + previewText(p.reply.Content)
		}
	case text != "":
		kind = "消息"
	}
	return kind, previewText(text)
}

func (p *contact) firstTopicPreview() string {
	first := ""
	for root, d := range p.topicDrafts {
		if d != nil && strings.TrimSpace(d.Text) != "" && (first == "" || root < first) {
			first = root
		}
	}
	if first == "" {
		return ""
	}
	return previewText(p.topicDrafts[first].Text)
}

func (p *contact) pendingTopics() []string {
	var roots []string
	for root, d := range p.topicDrafts {
		if d != nil && strings.TrimSpace(d.Text) != "" {
			roots = append(roots, root)
		}
	}
	slices.Sort(roots)
	return roots
}

// An empty root denotes the chat composer. Topic drafts keep their own
// parent even if the original message has fallen out of the history cache.
func (a *App) resumeDraft(key messageRef) {
	a.choose(key.Chat)
	if a.active != key.Chat || a.problem != "" {
		return
	}
	p := a.people[key.Chat]
	if key.ID != "" {
		if d := p.topicDrafts[key.ID]; d != nil {
			a.showTopic(key, d)
		}
		return
	}
	a.input.focusDraft = true
}

func (a *App) draftList(c *ui.Context) {
	pal := colors(c)
	ui.Scroll(c.Key("drafts")).Grow(1).MinHeight(0).Padding(0, 8, 10).Gap(2).Children(func() {
		empty := true
		for _, chat := range a.chats {
			p := a.people[chat.ID]
			if kind, text := p.pendingMessage(); kind != "" {
				empty = false
				a.draftRow(c, messageRef{Chat: chat.ID}, kind, text)
			}
			for _, root := range p.pendingTopics() {
				empty = false
				a.draftRow(c, messageRef{chat.ID, root}, "话题回复", previewText(p.topicDrafts[root].Text))
			}
		}
		if empty {
			ui.Text(c, "暂无草稿").FontSize(13).TextColor(pal.muted).MarginY(24).AlignSelf(ui.Center)
		}
	})
}

func (a *App) draftRow(c *ui.Context, key messageRef, kind, text string) {
	c = c.Key(key)
	p := a.people[key.Chat]
	pal := colors(c)
	active := a.active == key.Chat && a.pane.name == "" && p.edit == nil && !a.selection.multi
	if key.ID != "" {
		active = a.pane.topic.key == key
	} else if p.edit != nil {
		kind = "有消息在编辑"
	}
	label := "继续写 " + p.name + " " + kind
	if key.ID != "" {
		label += " " + text
	}
	b := ui.ButtonBase(c).Height(64).Shrink(0).Padding(0, 10).Radius(9).Label(label).Selected(active)
	if active {
		b.Background(pal.selected)
	} else if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Row(c).Fill().Gap(11).AlignItems(ui.Center).Children(func() {
			a.chatAvatar(c, key.Chat, 39, b.InViewMargin(68))
			ui.Column(c).MinWidth(0).Grow(1).Gap(5).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					ui.Text(c, p.name).MinWidth(0).Grow(1).FontSize(14).FontWeight(600).TextColor(pal.ink).MaxLines(1)
					ui.Text(c, kind).FontSize(11).TextColor(pal.draft).Shrink(0)
				})
				ui.Text(c, strings.ReplaceAll(text, "\n", " ")).FontSize(12.5).TextColor(pal.muted).MaxLines(1).MinWidth(0)
			})
		})
	})
	if b.Clicked() {
		a.resumeDraft(key)
	}
}
