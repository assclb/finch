package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

type shortcutSource interface {
	Shortcuts(context.Context) ([]string, error)
}

type shortcutState struct {
	ranks           map[string]int
	loading, failed bool
}

func (a *App) refreshShortcuts() {
	l := a.live
	src, ok := l.api.(shortcutSource)
	if !ok || l.shortcuts.loading {
		return
	}
	l.shortcuts.loading = true
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
		defer cancel()
		ids, err := src.Shortcuts(ctx)
		return func() {
			l.shortcuts.loading = false
			l.shortcuts.failed = err != nil
			if err != nil {
				return
			}
			ranks := make(map[string]int, len(ids))
			for i, id := range ids {
				ranks[id] = i + 1
			}
			l.shortcuts.ranks = ranks
		}
	})
}

func (a *App) remotePin(id string) int {
	if a.live == nil {
		return 0
	}
	return a.live.shortcuts.ranks[id]
}

func (a *App) pinned(id string) bool { return a.people[id].pinned || a.remotePin(id) != 0 }

func (a *App) pinStatus(c *ui.Context) {
	l := a.live
	if l == nil {
		return
	}
	if _, ok := l.api.(shortcutSource); !ok {
		return
	}
	s := l.shortcuts
	shown := 0
	for id := range s.ranks {
		if l.inbox[id] != nil {
			shown++
		}
	}
	label := "飞书置顶 " + number(shown) + " 个"
	switch {
	case s.loading:
		label = "正在同步飞书置顶…"
	case s.failed:
		label = "置顶同步失败，点击刷新重试"
	case shown < len(s.ranks):
		label = "飞书置顶已加载 " + number(shown) + " / " + number(len(s.ranks))
	}
	ui.Row(c).MarginX(14).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(colors(c).muted).MinWidth(0).MaxLines(1)
		ui.Spacer(c)
		if !s.loading && tool(c, "刷新置顶", "arrow.clockwise", false) {
			a.refreshShortcuts()
		}
	})
	if shown < len(s.ranks) && l.next != "" && !l.listing && action(c, "加载更多会话") {
		a.list(l.next)
	}
}
