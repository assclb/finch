package desktop

import (
	"cmp"
	"net/url"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func (a *App) shareCardView(c *ui.Context, m im.Message, width float32) {
	card := m.Share
	if card == nil {
		return
	}
	pal := colors(c)
	cardW := min(width, 286)
	anchorKey := "share-" + m.ID + "-" + card.ID

	var icon, tag, title, sub string
	switch card.Kind {
	case "user":
		icon, tag = "person.crop.rectangle", "个人名片"
		title = cmp.Or(a.members.people[card.ID].Name, card.Title, "联系人")
		sub = card.Subtitle
	case "group":
		icon, tag = "person.3.fill", "群名片"
		title = cmp.Or(card.Title, "群聊")
		sub = card.Subtitle
	case "location":
		icon, tag = "mappin.and.ellipse", "位置"
		title = cmp.Or(card.Title, "位置信息")
		sub = card.Subtitle
	default:
		return
	}

	b := ui.ButtonBase(c.Key(anchorKey)).Width(cardW).Padding(12, 14).Radius(11).
		Background(pal.canvas).Border(1, pal.rule).AlignItems(ui.Stretch).
		Label(tag + " " + title).ContextMenu(a.menuFor(c, m))
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				switch card.Kind {
				case "user":
					av := cmp.Or(a.members.people[card.ID].AvatarURL, card.AvatarURL)
					a.avatar(c, card.ID, title, av, 38, false)
				case "group":
					if a.people[card.ID] != nil {
						a.chatAvatar(c, card.ID, 38, true)
					} else {
						fallbackAvatar(c, card.ID, title, 38, true)
					}
				case "location":
					ui.Box(c).Size(38, 38).Radius(10).Background(pal.selected).Center().Shrink(0).Children(func() {
						symbol(c, icon, 18, pal.blue)
					})
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(pal.ink).MaxLines(1)
					if sub != "" {
						ui.Text(c, sub).FontSize(12).TextColor(pal.muted).MaxLines(2)
					}
				})
			})
			ui.Box(c).Height(1).WidthPercent(100).Background(pal.rule)
			ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
				symbol(c, icon, 11, pal.muted)
				ui.Text(c, tag).FontSize(11.5).TextColor(pal.muted)
				ui.Spacer(c)
				if card.Kind == "user" && card.ID != "" && a.live != nil {
					ui.Text(c, "查看资料").FontSize(11.5).TextColor(pal.blue)
				} else if card.Kind == "group" && card.ID != "" && a.people[card.ID] != nil {
					ui.Text(c, "进入群聊").FontSize(11.5).TextColor(pal.blue)
				} else if card.Kind == "location" {
					ui.Text(c, "地图查看").FontSize(11.5).TextColor(pal.blue)
				}
			})
		})
	})
	if b.Clicked() {
		switch card.Kind {
		case "user":
			if card.ID != "" && a.live != nil {
				av := cmp.Or(a.members.people[card.ID].AvatarURL, card.AvatarURL)
				a.toggleProfilePopover(anchorKey, card.ID, title, av)
			}
		case "group":
			if card.ID != "" && a.people[card.ID] != nil {
				target := card.ID
				a.deferAction(c, func() { a.choose(target) })
			}
		case "location":
			if card.Lat != "" && card.Lng != "" {
				q := url.QueryEscape(title)
				c.Services().OpenURL("https://maps.apple.com/?ll=" + url.QueryEscape(card.Lat+","+card.Lng) + "&q=" + q)
			} else if title != "" {
				c.Services().WriteClipboard(title + " " + sub)
			}
		}
	}
	if card.Kind == "user" && a.profileCard.anchorKey == anchorKey {
		a.attachProfilePopover(c, b, anchorKey)
	}
}
