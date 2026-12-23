package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// Pending rows have no server message ID. Keep them outside search, reactions,
// context menus, history cursors and the persistent timeline.
func (a *App) pendingRows() []*textDelivery {
	if a.live == nil || a.chat.newer || a.chat.match != "" {
		return nil
	}
	if t := a.live.inbox[a.active]; t != nil {
		// The list can still ask for keys after a click removes an item.
		return slices.Clone(t.outbox)
	}
	return nil
}

func (a *App) deliveryRow(c *ui.Context, d *textDelivery) {
	pal := colors(c)
	t := a.live.inbox[a.active]
	ui.Row(c).AlignItems(ui.Start).Gap(8).Margin(9, 0, 0).Children(func() {
		ui.Spacer(c)
		if d.phase == sendingText || d.phase == queuedText || d.phase == checkingText {
			label := "发送中"
			if d.phase == checkingText {
				label = "正在核对"
			}
			ui.Spinner(c).Size(15, 15).Margin(11, 0, 0).Label(label).Tooltip(label)
		}
		ui.Column(c).AlignItems(ui.End).Gap(4).MinWidth(0).Children(func() {
			if d.draft.Parent != "" {
				ui.Text(c, "引用回复").FontSize(12).TextColor(pal.muted)
			}
			width := min(float32(560), a.chat.width*.70)
			ui.Text(c, d.draft.Text).Selectable().MaxWidth(width).Padding(8, 13).Radius(10).
				Background(pal.outgoing).TextColor(pal.ink).LineHeight(1.4).FontSize(float32(15 + a.prefs.Font))
			if d.phase != uncertainText && d.phase != rejectedText {
				return
			}
			ui.Row(c).AlignItems(ui.Center).Gap(5).Wrap().MaxWidth(a.chat.width - 110).Children(func() {
				if d.confirmRetry {
					ui.Text(c, "可能重复发送").FontSize(12).TextColor(pal.draft)
					if action(c, "取消重发") {
						d.confirmRetry = false
					}
					if action(c, "确认重发") {
						d.retry(a, t)
					}
					return
				}
				if d.phase == rejectedText {
					symbol(c, "exclamationmark.circle.fill", 15, pal.danger)
					ui.Text(c, "发送失败").FontSize(12).TextColor(pal.danger)
				} else {
					ui.Text(c, "待确认").FontSize(12).TextColor(pal.draft)
					if tool(c, "核对发送结果", "arrow.clockwise", false) {
						a.checkText(t, d)
					}
				}
				if a.live.canSend(t.chat.ID) && action(c, "重发") {
					if d.phase == rejectedText {
						d.retry(a, t)
					} else {
						d.confirmRetry = true
					}
				}
				if tool(c, "移除本地待发记录", "xmark", false) {
					t.removeText(d)
				}
			})
		})
		a.selfAvatar(c, 35)
	})
}

func (d *textDelivery) retry(a *App, t *thread) {
	d.phase, d.confirmRetry = queuedText, false
	a.advanceText(t)
}
