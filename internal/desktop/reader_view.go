package desktop

import (
	"cmp"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func (a *App) readerButton(c *ui.Context, m im.Message) {
	v := a.chat.receipts.rows[m.ID]
	pal := colors(c)
	hint := "查看阅读详情"
	if v != nil && v.known {
		hint = "已读 " + number(v.read) + " 人，未读 " + number(v.unread) + " 人"
	}
	b := ui.ButtonBase(c.Key("reader-status")).Label("阅读详情 "+m.ID).Tooltip(hint).Size(22, 22).Shrink(0).Center().Radius(11)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		if v == nil || !v.known {
			symbol(c, "ellipsis", 11, pal.muted)
			return
		}
		readerRing(c, v.read, v.unread)
	})
	if b.Clicked() {
		if a.pane.name == "阅读详情" && a.pane.receipt.ID == m.ID {
			a.selectPanel("")
			return
		}
		a.selectPanel("阅读详情")
		a.pane.receipt = m
	}
}

func readerRing(c *ui.Context, read, unread int) {
	pal := colors(c)
	if unread == 0 {
		symbol(c, "checkmark.circle", 13, pal.muted)
		return
	}
	// The path starts at three o'clock. Rotate to measure clockwise from noon.
	ui.Box(c).Size(14, 14).Rotate(-90).Draw(func(p *ui.Painter, r ui.Rect) {
		var ring ui.Path
		ring.Circle(r.X+r.W/2, r.Y+r.H/2, 5.5)
		if read == 0 {
			p.StrokePath(&ring, 1.3, pal.blue)
			return
		}
		p.StrokePath(&ring, 1.8, pal.blue.Alpha(.2))
		p.StrokePath(ring.Trim(0, float32(read)/float32(read+unread)), 1.8, pal.blue)
	})
}

const readerPageSize = 30

func (d *readerDetails) visible() []string {
	ids := d.state.Readers
	if d.unread {
		ids = d.state.Unreaders
	}
	start := min(d.page*readerPageSize, len(ids))
	return ids[start:min(start+readerPageSize, len(ids))]
}

func (a *App) readerSidebar(c *ui.Context, width float32) {
	pal := colors(c)
	p := a.pane
	m := p.receipt
	d := &p.details
	w := &a.chat.receipts
	ui.Column(c.Key("readers")).Width(width).Shrink(0).BorderWidth(0, 0, 0, 1).BorderColor(pal.rule).Background(pal.canvas).Children(func() {
		ui.Row(c).Height(64).Shrink(0).PaddingX(16).AlignItems(ui.Center).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule).DragWindow().Children(func() {
			symbol(c, "checkmark.circle", 17, pal.blue)
			ui.Text(c, "阅读详情").FontSize(17).FontWeight(650)
			ui.Spacer(c)
			if tool(c, "刷新阅读详情", "arrow.clockwise", false) {
				w.invalidate(m.ID)
			}
			if tool(c, "关闭面板", "xmark", false) {
				a.selectPanel("")
			}
		})
		if a.pane != p {
			return
		}
		ui.Column(c).Padding(14, 16).Grow(1).MinHeight(0).Gap(14).Children(func() {
			if !a.canShowReaders(m) {
				ui.Text(c, "原消息已不可用").FontSize(14).TextColor(pal.muted)
				return
			}
			ui.Text(c, previewText(m.Content)).MaxLines(3).FontSize(14).TextColor(pal.ink).Padding(12).Background(pal.sidebar).Radius(9)
			if d.count == nil || d.count != w.rows[m.ID] {
				ui.Text(c, "正在获取阅读详情…").FontSize(13).TextColor(pal.muted)
				return
			}
			if !d.count.known {
				ui.Text(c, "暂时无法获取阅读详情").FontSize(14).TextColor(pal.muted)
				if action(c, "重新获取") {
					w.invalidate(m.ID)
				}
				return
			}
			s := d.state
			ui.Row(c).Gap(6).Children(func() {
				for i, n := range []int{s.Read, s.Unread} {
					label := []string{"已读 ", "未读 "}[i] + number(n) + " 人"
					b := ui.ButtonBase(c.Key(i)).Label(label).Grow(1).Basis(0).Height(34).Center().Radius(7)
					color := pal.muted
					if d.unread == (i == 1) {
						b.Background(pal.selected)
						color = pal.blue
					} else if b.Hovered() {
						b.Background(pal.hover)
					}
					b.Children(func() { ui.Text(c, label).FontSize(14).FontWeight(550).TextColor(color) })
					if b.Clicked() {
						d.unread = i == 1
						d.page = 0
					}
				}
			})
			total, ids, empty := s.Read, s.Readers, "暂时还没有人读过"
			if d.unread {
				total, ids, empty = s.Unread, s.Unreaders, "全部已读"
			}
			if total == 0 {
				ui.Text(c, empty).FontSize(14).TextColor(pal.muted)
				return
			}
			if len(ids) < total {
				msg := "飞书未返回成员名单"
				if len(ids) > 0 {
					msg = "飞书仅返回 " + number(len(ids)) + " 人的名单"
				}
				ui.Text(c, msg).FontSize(13).TextColor(pal.muted)
			}
			pages := (len(ids) + readerPageSize - 1) / readerPageSize
			d.page = max(0, min(d.page, pages-1))
			ui.Scroll(c.Key(d.unread).Key(d.page)).Grow(1).MinHeight(0).Children(func() {
				for _, id := range d.visible() {
					person := a.members.people[id]
					alias := id
					if len(alias) > 4 && numericID(alias) {
						alias = "成员 · " + alias[len(alias)-4:]
					}
					name := cmp.Or(person.Name, alias)
					ui.Row(c.Key(id)).Height(46).Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
						a.clickableAvatar(c, "reader-"+id, id, name, person.AvatarURL, 32)
						ui.Text(c, name).MaxLines(1).MinWidth(0).FontSize(14)
					})
				}
			})
			if pages > 1 {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					if d.page > 0 && tool(c, "上一页成员", "chevron.left", false) {
						d.page--
					}
					ui.Spacer(c)
					ui.Text(c, number(d.page+1)+" / "+number(pages)).FontSize(13).TextColor(pal.muted)
					ui.Spacer(c)
					if d.page+1 < pages && tool(c, "下一页成员", "chevron.right", false) {
						d.page++
					}
				})
			}
		})
	})
}
