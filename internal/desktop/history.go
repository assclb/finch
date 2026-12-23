package desktop

import (
	"slices"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

func (a *App) load(chat, term, center string) error {
	w, err := a.db.Window(storage.Timeline{ChatID: chat, Match: term, ExcludeTopicOnly: a.live != nil, IncludeMessage: a.chat.jump}, center)
	if err != nil {
		return err
	}
	var counts map[string]int
	if p := a.people[chat]; p != nil && p.members > 1 {
		counts, err = a.db.ReplyCounts(chat, w.Messages)
		if err != nil {
			return err
		}
	}
	a.chat.replyCounts = counts
	a.chat.messages = w.Messages
	a.chat.rows, a.chat.previews = w.Messages, nil
	if term == "" && len(counts) > 0 {
		a.chat.rows, a.chat.previews = foldTopics(w.Messages, counts, center)
		if a.live != nil {
			var missing []string
			for root, count := range counts {
				if len(a.chat.previews[root]) < min(count, 5) {
					missing = append(missing, root)
				}
			}
			if len(missing) > 0 {
				if batched, e := a.db.TopicPreviews(chat, missing, center, 5); e == nil {
					if a.chat.previews == nil {
						a.chat.previews = make(map[string][]im.Message, len(batched))
					}
					for root, recent := range batched {
						a.chat.previews[root] = recent
					}
				}
			}
		}
	}
	a.chat.parents = w.Parents
	a.chat.older, a.chat.newer = w.Older, w.Newer
	a.chat.match = term
	a.problem = ""
	return nil
}

func (a *App) history(c *ui.Context) {
	if a.chat.focused != "" && !c.Now().Before(a.chat.highlightUntil) {
		a.chat.focused = ""
	}
	term := strings.TrimSpace(a.chat.find)
	if a.chat.jump != "" || term != a.chat.match {
		target := a.chat.jump
		err := a.load(a.active, term, target)
		a.chat.jump = ""
		if err != nil {
			a.problem = "暂时找不到原消息"
			return
		}
		a.chat.focused = target
		if target != "" {
			a.chat.highlightUntil = c.Now().Add(2 * time.Second)
			c.After(2 * time.Second)
		}
		a.chat.feed = ui.ListState{FollowEnd: true}
		if target != "" {
			idx := slices.IndexFunc(a.chat.rows, func(m im.Message) bool { return m.ID == target })
			if idx >= 0 {
				a.chat.feed.ScrollTo(idx, ui.Center)
			}
		} else {
			a.chat.feed.ScrollToEnd()
		}
		return
	}
	first, last := a.chat.feed.Visible()
	if last < first || first < 0 || last >= len(a.chat.rows) {
		return
	}
	var center string
	if a.chat.older && first <= 2 {
		center = a.chat.rows[first].ID
	} else if a.chat.newer && last >= len(a.chat.rows)-3 {
		center = a.chat.rows[last].ID
	}
	if center != "" {
		if err := a.load(a.active, term, center); err != nil {
			a.problem = "历史消息加载失败"
			return
		}
		a.chat.feed.HoldPlace()
		return
	}
	// Automatically pull the next older cloud page when scrolling near the top.
	if !a.chat.older && first <= 1 && a.live != nil && a.chat.match == "" && a.live.loading == "" && !a.chat.feed.AtEnd() {
		if t := a.live.inbox[a.active]; t != nil && t.loaded && t.next != "" && a.chat.lastAutoNext != t.next {
			a.chat.lastAutoNext = t.next
			a.fetch(t.next)
		}
	}
}

func (a *App) locate(m im.Message) {
	a.chat.searching = false
	a.chat.find = ""
	a.chat.jump = m.ID
}

func (a *App) latest(c *ui.Context) {
	pal := colors(c)
	if len(a.chat.rows) == 0 || a.chat.match != "" || (!a.chat.newer && a.chat.feed.AtEnd()) {
		return
	}
	ui.Row(c).AlignSelf(ui.End).Margin(0, 20, 6, 0).Children(func() {
		b := ui.ButtonBase(c).Label("回到最新").Radius(7).Height(28).Gap(5).PaddingX(10).Background(pal.selected)
		b.Children(func() {
			symbol(c, "arrow.down", 12, pal.blue)
			ui.Text(c, "回到最新").FontSize(12).TextColor(pal.blue)
		})
		if b.Clicked() {
			a.people[a.active].anchor = ""
			_ = a.open(a.active)
		}
	})
}

func (a *App) excerpt(m im.Message) string {
	return a.senderName(m) + "  " + strings.Join(strings.Fields(m.Content), " ")
}

func (a *App) replyBar(c *ui.Context, p *contact) {
	pal := colors(c)
	if p.reply.ID == "" {
		return
	}
	ui.Row(c).AlignItems(ui.Center).Margin(0, 20, 6).Gap(8).PaddingX(9).Height(34).Shrink(0).Radius(7).Background(pal.sidebar).Children(func() {
		symbol(c, "arrowshape.turn.up.left", 13, pal.blue)
		ui.Text(c, a.excerpt(p.reply)).FontSize(12.5).TextColor(pal.muted).Grow(1).MinWidth(0).Basis(0).MaxLines(1)
		if tool(c, "取消引用", "xmark", false) {
			p.reply = im.Message{}
		}
	})
}

func (a *App) citation(c *ui.Context, m im.Message) {
	pal := colors(c)
	parent, ok := a.chat.parents[m.Parent]
	if !ok {
		if a.live != nil {
			if _, canLookup := a.live.api.(messageLookup); canLookup && m.Parent != "" {
				b := ui.ButtonBase(c.Key("cite-load-"+m.ID)).Label("加载原消息 "+m.ID).Tooltip("从云端拉取原消息与上下文").
					Padding(3, 8).BorderWidth(0, 0, 0, 2).BorderColor(pal.rule)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() { ui.Text(c, "[原消息未缓存 · 点击加载]").FontSize(12).TextColor(pal.blue) })
				if b.Clicked() {
					chatID, parentID := m.ChatID, m.Parent
					a.deferAction(c, func() { a.jumpToCloudMessage(chatID, parentID, false) })
				}
				return
			}
		}
		ui.Text(c, "[原消息未缓存]").FontSize(12).TextColor(pal.muted)
		return
	}
	b := ui.ButtonBase(c).Label("定位原消息 "+m.ID).Tooltip("查看原消息").MaxWidth(min(495, a.chat.width*.60)).
		Padding(4, 8).BorderWidth(0, 0, 0, 2).BorderColor(pal.blue)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() { ui.Text(c, a.excerpt(parent)).MaxLines(1).FontSize(12.5).TextColor(pal.muted) })
	if b.Clicked() {
		a.locate(parent)
	}
}
