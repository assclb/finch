package desktop

import (
	"cmp"
	"context"
	"strings"
	"time"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

type cardActionRunner interface {
	TriggerCardAction(context.Context, im.Message, im.CardButton) (im.Message, error)
}

type cardActionState struct {
	busyKey    string
	confirmID  string
	confirmKey string
	confirm    im.CardButton
	msgRef     messageRef
	notice     string
	isErr      bool
}

func visibleCardButtons(btns []im.CardButton) []im.CardButton {
	if len(btns) == 0 {
		return nil
	}
	out := make([]im.CardButton, 0, len(btns))
	for _, b := range btns {
		if b.ID == "open-card" && b.Cmd == 0 && b.ActionURL == "" && im.IsInternalCardActionAPI(b.OpenURL) {
			continue
		}
		out = append(out, b)
	}
	return out
}

func (a *App) cardButtons(c *ui.Context, m im.Message) {
	st := &a.cardAction
	key := ref(m)
	btns := visibleCardButtons(m.Buttons)
	hasNotice := st.msgRef == key && st.notice != ""
	hasConfirm := st.msgRef == key && st.confirmID != ""
	if len(btns) == 0 && !hasNotice && !hasConfirm {
		return
	}
	pal := colors(c)
	if len(btns) > 0 {
		ui.Row(c).Wrap().Gap(6).Children(func() {
			for i, btn := range btns {
				btnKey := m.ID + ":" + btn.ID + ":" + number(i)
				busy := st.busyKey == btnKey
				disabled := btn.Disabled || busy || (st.busyKey != "" && st.msgRef == key)
				bg, fg, border := pal.control, pal.controlText, pal.rule
				switch btn.Style {
				case "primary":
					bg, fg, border = pal.primary, white, pal.primary
				case "danger":
					bg, fg, border = pal.canvas, pal.danger, pal.danger
				}
				if disabled {
					bg, fg, border = pal.disabled, pal.disabledText, pal.rule
				}
				label := btn.Label
				if busy {
					label = "处理中…"
				}
				b := ui.ButtonBase(c.Key(btnKey)).Height(30).PaddingX(12).Radius(7).Center().
					Background(bg).Border(1, border).Label(btn.Label).Disabled(disabled)
				if !disabled && b.Hovered() {
					if btn.Style == "primary" {
						b.Background(pal.primaryHover)
					} else {
						b.Background(pal.hover)
					}
				}
				b.Children(func() {
					ui.Text(c, label).FontSize(13).FontWeight(550).TextColor(fg).MaxLines(1)
				})
				if !disabled && b.Clicked() {
					a.handleCardButtonClick(c, m, btn, btnKey)
				}
			}
		})
	}
	if hasConfirm {
		prompt := cmp.Or(st.confirm.ConfirmText, st.confirm.ConfirmTitle, "确认执行「"+st.confirm.Label+"」？")
		ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(8, 10).Radius(8).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
			ui.Text(c, prompt).Grow(1).MinWidth(0).FontSize(12.5).TextColor(pal.ink)
			if action(c, "取消") {
				st.confirmID, st.confirmKey = "", ""
				st.confirm = im.CardButton{}
			}
			if action(c, "确认执行") {
				btn := st.confirm
				btnKey := cmp.Or(st.confirmKey, m.ID+":"+btn.ID)
				st.confirmID, st.confirmKey = "", ""
				st.confirm = im.CardButton{}
				a.executeCardAction(c, m, btn, btnKey)
			}
		})
	}
	if hasNotice {
		col := pal.muted
		if st.isErr {
			col = pal.danger
		}
		ui.Text(c, st.notice).FontSize(12).TextColor(col)
	}
}

func isOpenURLCardButton(btn im.CardButton) bool {
	return btn.OpenURL != "" && (btn.Method == 4 || (btn.Cmd == 0 && btn.ActionURL == ""))
}

func cardActionErrMessage(err error) string {
	if err == nil {
		return "卡片操作失败，请重试"
	}
	msg := strings.TrimSpace(err.Error())
	if msg == "" || len([]rune(msg)) > 48 ||
		strings.Contains(msg, "http://") || strings.Contains(msg, "https://") ||
		strings.Contains(msg, "context ") || strings.Contains(msg, "EOF") || strings.Contains(msg, "dial ") {
		return "卡片操作失败，请重试"
	}
	return msg
}

func (a *App) handleCardButtonClick(c *ui.Context, m im.Message, btn im.CardButton, btnKey string) {
	st := &a.cardAction
	key := ref(m)
	st.msgRef = key
	st.confirmID, st.confirmKey, st.confirm = "", "", im.CardButton{}
	st.notice, st.isErr = "", false
	if isOpenURLCardButton(btn) {
		c.Services().OpenURL(btn.OpenURL)
		return
	}
	if btn.ConfirmTitle != "" || btn.ConfirmText != "" {
		st.confirmID = btn.ID
		st.confirmKey = btnKey
		st.confirm = btn
		return
	}
	a.executeCardAction(c, m, btn, btnKey)
}

func (a *App) executeCardAction(c *ui.Context, m im.Message, btn im.CardButton, btnKey string) {
	st := &a.cardAction
	key := ref(m)
	st.msgRef = key
	if isOpenURLCardButton(btn) {
		c.Services().OpenURL(btn.OpenURL)
		return
	}
	if a.live == nil {
		st.notice, st.isErr = "本地预览已触发「"+btn.Label+"」", false
		return
	}
	runner, ok := a.live.api.(cardActionRunner)
	if !ok || !a.live.canSend(m.ChatID) || (btn.Cmd <= 0 && btn.ActionURL == "") {
		st.notice, st.isErr = "该卡片交互暂需在飞书中完成", true
		return
	}
	l := a.live
	chatID := m.ChatID
	st.busyKey = btnKey
	st.notice, st.isErr = "", false
	l.job(func() func() {
		ctx, cancel := context.WithTimeout(l.ctx, 15*time.Second)
		defer cancel()
		updated, err := runner.TriggerCardAction(ctx, m, btn)
		return func() {
			if st.busyKey == btnKey {
				st.busyKey = ""
			}
			if err != nil {
				l.observeAccess(err)
				st.msgRef = key
				st.notice, st.isErr = cardActionErrMessage(err), true
				return
			}
			if updated.ID == m.ID {
				if updated.ChatName == "" {
					updated.ChatName = m.ChatName
				}
				if updated.ChatType == 0 {
					updated.ChatType = m.ChatType
				}
				if updated.Scope == "" {
					updated.Scope, updated.Anchor = m.Scope, m.Anchor
				}
				if updated.Position == 0 {
					updated.Position = m.Position
				}
				if !l.recalled[ref(updated)] {
					if n, e := a.db.Sync([]im.Message{updated}); e == nil && n > 0 {
						if t := l.inbox[chatID]; t != nil && (t.last.ID == updated.ID || advancesPreview(t.last, updated)) {
							a.previewLast(t, updated)
						}
						if a.active == chatID {
							_ = a.reloadTimeline(false)
						}
					}
				}
			}
			st.msgRef = key
			st.notice, st.isErr = "已提交「"+btn.Label+"」", false
		}
	})
}
