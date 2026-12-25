package desktop

import (
	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

// Only collapse children whose root is rendered in this window. Keep the
// original window for unread calculations, member lookups and media navigation.
func foldTopics(messages []im.Message, counts map[string]int, target string) ([]im.Message, map[string][]im.Message) {
	rows := make([]im.Message, 0, len(messages))
	groups := make(map[string][]im.Message, len(counts))
	for _, m := range messages {
		if !m.IsTopicReply() || m.ID == target || m.Removed || counts[m.Root] == 0 || (!m.ThreadOnly && m.Position > 0) {
			rows = append(rows, m)
			continue
		}
		group := groups[m.Root]
		if len(group) == 5 {
			copy(group, group[1:])
			group = group[:4]
		}
		groups[m.Root] = append(group, m)
	}
	return rows, groups
}

func (a *App) topicRoot(m im.Message) bool {
	return a.topicEligible(m) && !m.IsTopicReply() && (m.Scope == "topic" || m.ThreadReplies > 0 || a.chat.replyCounts[m.ID] > 0)
}

// The root, its reply preview and the discussion action share one surface.
func (a *App) topicCard(c *ui.Context, m im.Message, bg ui.Color, width float32) {
	pal := colors(c)
	active := a.pane.name == "话题" && a.pane.topic.key == ref(m)
	box := ui.Column(c.Key("topic-card")).Width(width).Gap(7).Padding(10, 12, 8).Background(bg).Radius(10)
	if active {
		box.Border(1, pal.blue)
	}
	box.Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			symbol(c, "text.bubble.fill", 13, pal.blue)
			ui.Text(c, "话题").FontSize(12).FontWeight(600).TextColor(pal.blue)
		})
		a.messageBody(c, m, bg, width-26)
		ui.Box(c).Height(1).Background(pal.rule)
		a.topicMarker(c, m, true)
	})
}

func (a *App) topicMarker(c *ui.Context, m im.Message, card bool) {
	pal := colors(c)
	label := "回复话题"
	count := max(m.ThreadReplies, a.chat.replyCounts[m.ID])
	if m.IsTopicReply() {
		label = "查看话题"
	} else if count > 0 {
		label = number(count) + " 条回复"
	}
	b := ui.ButtonBase(c.Key("topic")).Label(label).Tooltip("在右侧打开话题").Radius(5).Padding(0)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		block := ui.Column(c).Gap(6).Padding(2, 4)
		if card {
			block.Grow(1).Basis(0).MinWidth(0)
		}
		block.Children(func() {
			for _, reply := range a.chat.previews[m.ID] {
				ui.Row(c.Key(reply.ID)).ContextMenu(a.menuFor(c, reply)).Gap(6).AlignItems(ui.Start).Children(func() {
					name := a.senderName(reply)
					if reply.Direction == "out" {
						a.selfAvatar(c, 20)
					} else {
						a.avatar(c, reply.From, name, a.members.people[reply.From].AvatarURL, 20, false)
					}
					ui.Text(c, name).FontSize(12.5).MaxWidth(76).MaxLines(1).TextColor(pal.ink).FontWeight(550)
					emojiPreview(c, previewText(reply.Content), reply).Grow(1).Basis(0).MinWidth(0).MaxLines(2).LineHeight(1.4).FontSize(12.5).TextColor(pal.muted)
				})
			}
			ui.Row(c).Gap(6).Height(21).AlignItems(ui.Center).Children(func() {
				fg := pal.muted
				if card || b.Hovered() {
					fg = pal.blue
				}
				symbol(c, "ellipsis.bubble", 13, fg)
				action := "回复话题"
				if !card {
					action = label
				}
				ui.Text(c, action).FontSize(12.5).FontWeight(550).TextColor(fg)
				if card {
					ui.Spacer(c)
					if count > 0 {
						ui.Text(c, label).TextColor(fg).FontSize(12)
					}
					symbol(c, "chevron.right", 10, fg)
				}
			})
		})
	})
	if b.Clicked() {
		a.openTopic(m)
	}
}
