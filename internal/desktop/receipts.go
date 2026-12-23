package desktop

import (
	"slices"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

// Preview readers are explicitly simulated per message. MarkRead only
// describes what the current user read and never populates this list.
func (a *App) receiptMarker(c *ui.Context, m im.Message) {
	if a.live != nil || m.Direction != "out" || m.ChatID == "notes" || m.Removed {
		return
	}
	p := a.people[m.ChatID]
	read := len(p.readers[m.ID])
	total := max(1, p.members-1)
	label := "未读"
	if total > 1 {
		label = number(read) + " / " + number(total) + " 已读"
	} else if read > 0 {
		label = "已读"
	}
	pal := colors(c)
	col := pal.blue
	if read >= total {
		col = pal.muted
	}
	b := ui.ButtonBase(c).Label("阅读详情 " + m.ID).Tooltip("查看本地阅读详情").Height(18).Gap(4).AlignItems(ui.Center)
	b.Children(func() {
		readerRing(c, read, max(0, total-read))
		ui.Text(c, label).FontSize(11).TextColor(col)
	})
	if b.Clicked() {
		a.selectPanel("阅读详情")
		a.pane.receipt = m
	}
}

func (a *App) receiptView(c *ui.Context) {
	m := a.pane.receipt
	p := a.people[m.ChatID]
	people := roster(m.ChatID)
	if who, ok := colleagueByChat(m.ChatID); ok {
		people = []colleague{who}
	}
	readers := p.readers[m.ID]
	pal := colors(c)
	ui.Text(c, m.Content).FontSize(15).MaxLines(3).Background(pal.sidebar).Padding(12).Radius(9)
	ui.Text(c, "本地模拟回执，仅用于预览").TextColor(pal.muted).FontSize(12)
	total := max(1, p.members-1)
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, "已读 "+number(len(readers))+" 人    未读 "+number(total-len(readers))+" 人").FontSize(14).FontWeight(600)
		ui.Spacer(c)
		if total > 1 && len(readers) < total && action(c, "模拟全部已读") {
			for _, who := range people {
				p.recordRead(m.ID, who)
			}
		}
	})
	ui.Scroll(c).Grow(1).MinHeight(0).Gap(2).Children(func() {
		for _, who := range people {
			if who.chat == "notes" {
				continue
			}
			ui.Row(c.Key(who.id)).Height(48).Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
				a.avatar(c, "", who.name, "", 32, false)
				ui.Text(c, who.name).FontSize(14)
				ui.Spacer(c)
				if slices.Contains(readers, who.id) {
					symbol(c, "checkmark.circle", 14, pal.blue)
					ui.Text(c, "已读").FontSize(13).TextColor(pal.muted)
				} else {
					b := ui.ButtonBase(c).Label("模拟已读 " + who.name).Radius(7).Background(pal.control).Height(28).PaddingX(10)
					b.Children(func() { ui.Text(c, "模拟已读").FontSize(13).TextColor(pal.controlText) })
					if b.Clicked() {
						p.recordRead(m.ID, who)
					}
				}
			})
		}
	})
}

func (p *contact) recordRead(id string, who colleague) {
	if who.chat == "notes" || slices.Contains(p.readers[id], who.id) {
		return
	}
	if p.readers == nil {
		p.readers = make(map[string][]string)
	}
	p.readers[id] = append(p.readers[id], who.id)
}
