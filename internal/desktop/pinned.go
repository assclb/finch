package desktop

import (
	"cmp"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

func (p *contact) togglePin() {
	p.pinned = !p.pinned
	p.pinOrder = 0
	if p.pinned {
		p.pinOrder = time.Now().UnixNano()
	}
}

// Keep shortcuts in the order they were pinned, independent of inbox activity.
func (a *App) pinIDs() []string {
	var ids []string
	for _, chat := range a.chats {
		if a.pinned(chat.ID) {
			ids = append(ids, chat.ID)
		}
	}
	slices.SortFunc(ids, func(x, y string) int {
		rx, ry := a.remotePin(x), a.remotePin(y)
		if rx != 0 || ry != 0 {
			if rx == 0 {
				return 1
			}
			if ry == 0 {
				return -1
			}
			return cmp.Compare(rx, ry)
		}
		return cmp.Or(cmp.Compare(a.people[x].pinOrder, a.people[y].pinOrder), cmp.Compare(x, y))
	})
	return ids
}

func (a *App) pinShelf(c *ui.Context, width float32) {
	if ids := a.pinIDs(); len(ids) > 0 {
		ui.Column(c.Key("shortcuts")).Shrink(0).Margin(9, 0, 0).Children(func() { a.pinGrid(c, width, ids, true) })
	}
}

func (a *App) pinGrid(c *ui.Context, width float32, ids []string, compact bool) {
	cols := max(1, int((width-17)/54))
	tile := (width-17)/float32(cols) - 3
	for start := 0; start < len(ids); start += cols {
		ui.Row(c.Key(start)).PaddingX(10).Gap(3).Shrink(0).Children(func() {
			for i := start; i < min(start+cols, len(ids)); i++ {
				if compact && i == cols-1 && len(ids) > cols {
					pal := colors(c)
					b := ui.ButtonBase(c.Key("expand")).Size(tile, 62).Radius(8).Center().Label("展开全部置顶").Tooltip("展开全部置顶")
					if b.Hovered() {
						b.Background(pal.hover)
					}
					b.Children(func() {
						ui.Column(c).Center().Gap(4).Children(func() {
							ui.Box(c).Size(34, 34).Radius(17).Background(pal.control).Center().Children(func() {
								ui.Text(c, "+"+number(len(ids)-i)).FontSize(13).FontWeight(600).TextColor(pal.blue)
							})
							ui.Text(c, "更多").FontSize(11.5).TextColor(pal.muted)
						})
					})
					if b.Clicked() {
						a.sidebar.filter = pinnedFilter
					}
					return
				}
				a.pinTile(c.Key(ids[i]), ids[i], tile)
			}
		})
		if compact {
			break
		}
	}
}

func (a *App) pinTile(c *ui.Context, id string, width float32) {
	p := a.people[id]
	pal := colors(c)
	active := a.active == id
	b := ui.ButtonBase(c).Size(width, 62).Padding(0).Radius(8).Center().Selected(active).Label("置顶 " + p.name).Tooltip(p.name).ContextMenu(a.chatMenu(id))
	fg := pal.ink
	if b.Hovered() {
		b.Background(pal.hover)
	}
	if active {
		b.Background(pal.selected)
		fg = pal.controlText
	}
	b.Children(func() {
		ui.Column(c).Width(width - 2).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(34, 34).Children(func() {
				a.chatAvatar(c, id, 34, b.InViewMargin(68))
				if p.unread > 0 {
					bg := pal.danger
					if p.muted {
						bg = pal.muted
					}
					label := number(p.unread)
					if p.unread > 999 {
						label = "999+"
					}
					ui.Box(c).Absolute().Top(-3).Right(-5).Height(16).MinWidth(16).Radius(8).PaddingX(4).Background(bg).Center().Children(func() { ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(white) })
				}
			})
			ui.Text(c, p.name).FontSize(11.5).MaxLines(1).MaxWidth(width - 3).TextColor(fg)
		})
	})
	if b.Clicked() {
		a.choose(id)
	}
}
