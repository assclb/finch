package desktop

import (
	"cmp"
	"context"
	"strings"
	"time"

	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type topNoticeSource interface {
	ChatTopNotice(context.Context, string) (protocol.TopNotice, error)
}

type chatTopNoticeState struct {
	slot      taskSlot
	chatID    string
	loaded    bool
	loading   bool
	dismissed bool
	retryAt   time.Time
	notice    protocol.TopNotice
	preview   string
}

func (a *App) ensureTopNotice() {
	if a.live == nil || a.active == "" || isThreadFeedID(a.active) {
		return
	}
	p := a.people[a.active]
	if p == nil || p.members <= 1 {
		return
	}
	src := a.live.caps.topNotice
	if src == nil {
		return
	}
	tn := &a.chat.topNotice
	if tn.chatID == a.active && (tn.loaded || tn.loading || (!tn.retryAt.IsZero() && time.Now().Before(tn.retryAt))) {
		return
	}
	chatID := a.active
	tn.chatID = chatID
	tn.loaded = false
	tn.loading = true
	tn.dismissed = false
	tn.retryAt = time.Time{}
	tn.notice = protocol.TopNotice{}
	tn.preview = ""
	lookup := a.live.caps.msgByID
	l := a.live
	tn.slot.run(a, 8*time.Second, func(ctx context.Context) func() {
		notice, err := src.ChatTopNotice(ctx, chatID)
		var preview string
		if err == nil && notice.Active() && notice.Kind == protocol.TopNoticeMessage && notice.MessageID != "" {
			if m, e := a.db.Get(chatID, notice.MessageID); e == nil && m.ID != "" && !m.Removed && m.ChatID == chatID {
				preview = strings.Join(strings.Fields(previewText(m.Content)), " ")
			} else if lookup != nil {
				if m, e := lookup.MessageByID(ctx, notice.MessageID); e == nil && m.ID != "" && !m.Removed && (m.ChatID == "" || m.ChatID == chatID) {
					preview = strings.Join(strings.Fields(previewText(m.Content)), " ")
				}
			}
		}
		return func() {
			if a.active != chatID || a.chat.topNotice.chatID != chatID {
				return
			}
			a.chat.topNotice.loading = false
			if err != nil {
				a.chat.topNotice.retryAt = time.Now().Add(30 * time.Second)
				return
			}
			if notice.Kind == protocol.TopNoticeMessage && l.recalled[messageRef{chatID, notice.MessageID}] {
				a.chat.topNotice.loaded = true
				return
			}
			a.chat.topNotice.loaded = true
			a.chat.topNotice.notice = notice
			a.chat.topNotice.preview = preview
		}
	})
}

func (a *App) topNoticeBanner(c *ui.Context) {
	a.ensureTopNotice()
	tn := &a.chat.topNotice
	if tn.chatID != a.active || !tn.loaded || tn.dismissed || !tn.notice.Active() {
		return
	}
	pal := colors(c)
	p := a.people[a.active]
	tag := "置顶消息"
	text := tn.preview
	if tn.notice.Kind == protocol.TopNoticeAnnouncement {
		tag = "置顶群公告"
		text = cmp.Or(strings.Join(strings.Fields(tn.notice.Content), " "), strings.Join(strings.Fields(p.announcement), " "), tn.notice.DocURL, "点击查看群公告")
	} else if text == "" {
		text = "点击查看群置顶消息"
	}

	ui.Row(c.Key("top-notice-"+a.active)).Height(36).Shrink(0).Padding(0, 14, 0, 22).Gap(8).
		AlignItems(ui.Center).Background(pal.sidebar).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule).Children(func() {
		symbol(c, "pin.fill", 12, pal.blue)
		ui.Text(c, tag).FontSize(12).FontWeight(600).TextColor(pal.blue).Shrink(0)
		b := ui.ButtonBase(c.Key("tn-jump")).Label("查看置顶内容").Grow(1).MinWidth(0).Justify(ui.Start).AlignItems(ui.Center).Height(28).Radius(6).PaddingX(4)
		if b.Hovered() {
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Text(c, text).FontSize(12.5).TextColor(pal.ink).MaxLines(1).MinWidth(0)
		})
		if b.Clicked() {
			if tn.notice.Kind == protocol.TopNoticeAnnouncement {
				if tn.notice.DocURL != "" && safeLink(tn.notice.DocURL) {
					c.Services().OpenURL(tn.notice.DocURL)
				} else {
					a.selectPanel("会话信息")
				}
			} else if tn.notice.MessageID != "" {
				a.jumpToCloudMessage(a.active, tn.notice.MessageID, false)
			}
		}
		if tool(c, "收起置顶栏", "xmark", false) {
			tn.dismissed = true
		}
	})
}
