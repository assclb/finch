package desktop

import (
	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
	"strings"
)

var quickReactions = []string{"THUMBSUP", "OK", "HEART", "CLAP", "LAUGH", "THANKS", "DONE", "PARTY", "GLANCE", "BLACKFACE", "THINKING", "FACEPALM", "Fire", "WAVE", "FINGERHEART", "FullMoonFace"}

func (a *App) reactionButton(c *ui.Context, m im.Message) {
	if m.Removed || m.Type == im.SystemMessage || !a.writable(m.ChatID) || a.actionBusy(m) {
		return
	}
	p := &a.chat.responses.picker
	b := toolButton(c, "回应 "+m.ID, "face.smiling", p.target == ref(m))
	if b.Clicked() {
		if p.target == ref(m) {
			*p = reactionPicker{}
			return
		}
		*p = reactionPicker{target: ref(m)}
	}
	if p.target == ref(m) {
		a.reactionPicker(c, b, m)
	}
}

func (a *App) reactionBar(c *ui.Context, m im.Message) {
	if m.Removed || m.Type == im.SystemMessage {
		return
	}
	pal := colors(c)
	w := &a.chat.responses
	enabled := a.writable(m.ChatID) && !a.actionBusy(m)
	groups := w.rows[m.ID]
	if a.live == nil {
		if k := a.reactions[reactionKey(m)]; k != "" {
			groups = []protocol.Reaction{{Kind: k, Mine: true, Count: 1}}
		}
	}
	if len(groups) == 0 {
		return
	}
	width := max(160, min(345, a.chat.width-240))
	if a.pane.name == "话题" && m.ThreadOnly {
		width = min(width, 240)
	}
	ui.Row(c.Key("reactions")).Gap(4).Wrap().MaxWidth(width).Children(func() {
		for _, g := range groups {
			glyph := a.customEmojiLabel(g.Kind)
			var names []string
			for _, id := range g.People {
				name := a.members.people[id].Name
				if a.live != nil && id == a.live.account.ID {
					name = a.live.account.Name
					if name == "" {
						name = "我"
					}
				}
				if name != "" {
					names = append(names, name)
				}
			}
			text := number(g.Count)
			if g.Count == 1 && len(names) == 1 {
				text = names[0]
			} else if g.Count == 1 && g.Mine {
				text = "我"
			}
			label := "添加回应 " + glyph
			fg, bg := pal.muted, pal.sidebar
			if g.Mine {
				label = "取消回应 " + glyph
				fg, bg = pal.blue, pal.search
			}
			tip := strings.TrimSpace(strings.Join(names, "、") + "  " + number(g.Count) + " 人回应")
			if e := a.customEmoji.entries[g.Kind]; e != nil && e.res.Text != "" {
				tip = e.res.Text + " · " + tip
			}
			b := ui.ButtonBase(c.Key(g.Kind)).Label(label).Tooltip(tip).Disabled(!enabled).Height(24).Radius(12).PaddingX(8).Gap(5).AlignItems(ui.Center)
			if b.Hovered() && enabled {
				bg = pal.hover
			}
			b.Background(bg).Children(func() {
				a.drawEmoji(c, g.Kind, 16)
				ui.Text(c, text).MaxWidth(98).MaxLines(1).FontSize(12).TextColor(fg)
			})
			if enabled && b.Clicked() {
				a.react(m, g.Kind)
			}
		}
	})
}

// Keep only three glyph keys for a visited conversation. Do not retain
// participants or request reaction lists for unopened conversations.
type reactionSummary struct {
	id    string
	icons [3]string
}

func (t *thread) updateSummary(id string, groups []protocol.Reaction) {
	if t.last.ID != id {
		return
	}
	t.summary = reactionSummary{id: id}
	for i, g := range groups[:min(len(groups), len(t.summary.icons))] {
		t.summary.icons[i] = g.Kind
	}
}

func (a *App) drawThreadReactions(c *ui.Context, t *thread, m im.Message) {
	if t == nil || t.reading || t.readError != "" || m.Removed || m.ID == "" || t.summary.id != m.ID || t.summary.icons[0] == "" {
		return
	}
	pal := colors(c)
	ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Label("最新消息回应").Children(func() {
		for i, kind := range t.summary.icons {
			if kind == "" {
				break
			}
			ui.Box(c.Key(i)).Height(18).MinWidth(18).PaddingX(2).Center().Clip().Radius(6).Background(pal.control).Children(func() {
				a.drawEmoji(c, kind, 14)
			})
		}
		ui.Box(c).Size(1, 12).MarginStart(3).Background(pal.outline)
	})
}
