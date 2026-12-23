package desktop

import (
	"finch/internal/im"
	"finch/internal/im/protocol"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func composeTool(c *ui.Context, label, icon string, on bool) bool {
	return toolButton(c, label, icon, on).KeepFocus().Clicked()
}

func (a *App) compose(c *ui.Context) {
	pal := colors(c)
	p := a.people[a.active]
	if a.problem != "" {
		ui.Text(c.Key("compose-problem"), a.problem).TextColor(pal.danger).MarginX(24)
	}
	disabled := false
	hint, tip, sendIcon := "", "仅发送到本地预览", "paperplane.fill"
	if l := a.live; l != nil {
		t := l.inbox[a.active]
		if t.gapProblem != "" {
			ui.Text(c.Key("compose-gap"), t.gapProblem).FontSize(12).TextColor(pal.danger).MarginX(20)
		}
		uploadLabel := "上传"
		if t.batch != nil && t.batch.total > 1 {
			uploadLabel = fmt.Sprintf("上传 (%d/%d)", t.batch.sent+1, t.batch.total)
		}
		t.sendingFile.bar(c, uploadLabel)
		a.media.download.bar(c, "下载")
		tip = "以本人身份发送到飞书"
		if t.warning != "" {
			ui.Text(c.Key("compose-warning"), t.warning).TextColor(pal.danger).FontSize(13).MarginX(22)
		}
		if !l.canSend(a.active) {
			hint = "当前连接只读"
			tip = "当前连接只读"
			disabled = true
		}
		if t.sending {
			sendIcon = "clock"
			disabled = true
			tip = "正在发送上一条附件，可先继续输入"
			if t.sendingFile == nil {
				hint = "正在发送…"
			}
		}
	}
	if a.media.done != nil {
		hint = a.media.status
		disabled = true
	}
	a.replyBar(c, p)
	picked := a.pick(c)
	box := ui.Column(c.Key("composer")).Shrink(0).Margin(0, 18, 14).Padding(8, 10).Background(pal.composer).Border(1, pal.outline).Radius(12).Gap(6)
	if box.FocusWithin() {
		box.BorderColor(pal.focus)
	}
	hasText := strings.TrimSpace(p.draft) != ""
	box.Children(func() {
		a.attachmentDrafts(c, p, hasText)
		a.richComposerHeader(c, p)
		if hint != "" {
			ui.Text(c.Key("compose-hint"), hint).FontSize(12).TextColor(pal.muted).MarginX(4)
		}
		var input ui.Element
		ui.Row(c.Key("input-row")).Gap(6).AlignItems(ui.Center).Children(func() {
			input = a.draftInput(c, p, picked)
			ui.Row(c.Key("compose-tools")).Shrink(0).AlignItems(ui.Center).Gap(1).Children(func() {
				if composeTool(c, "表情", "face.smiling", a.input.picker == "emoji" || a.input.picker == "stickers") {
					if a.input.picker == "emoji" || a.input.picker == "stickers" {
						a.input.dismissPicker()
					} else {
						target := a.stickers.lastTab
						if target != "stickers" {
							target = "emoji"
						}
						a.toggle(target)
					}
				}
				if a.canMention() && composeTool(c, "提及成员", "at", a.input.picker == "mention") {
					a.toggle("mention")
				}
				if a.live != nil && a.live.canSend(a.active) && composeTool(c, "富文本编辑（标题 / 代码块 / 列表 / 加粗）", "textformat", a.input.markdown) {
					a.input.markdown = !a.input.markdown
					if !a.input.markdown {
						a.input.richPreview = false
					}
				}
				if a.canAttach() {
					if composeTool(c, "发送图片", "photo", false) {
						a.attach(nil, nil, false)
					}
					a.screenshotTools(c)
					if composeTool(c, "发送文件", "paperclip", false) {
						a.attach(nil, nil, true)
					}
				}
				empty := disabled || len(p.attachments) == 0 && strings.TrimSpace(p.draft) == ""
				b := ui.ButtonBase(c.Key("send-btn")).Label("发送").Tooltip(tip+" · "+a.sendKeyHint()).Size(33, 31).Center().MarginStart(4).Radius(7).Gap(5).Disabled(empty).KeepFocus()
				col, labelColor := pal.primary, white
				if empty {
					col, labelColor = pal.disabled, pal.disabledText
				} else if b.Hovered() {
					col = pal.primaryHover
				}
				b.Background(col).Children(func() {
					symbol(c, sendIcon, 15, labelColor)
				})
				a.bindComposerKeys(c, input, &p.draft, func() bool {
					return !disabled && (len(p.attachments) > 0 || strings.TrimSpace(p.draft) != "")
				}, func() {
					if err := a.send(time.Now()); err != nil {
						a.problem = "发送失败，请检查本地缓存"
					}
				}, true, func() bool { return a.input.picker == "mention" }, &a.input.mentionIndex, &a.input.mentionConfirm, a.input.dismissPicker)
				if !empty && b.Clicked() {
					if err := a.send(time.Now()); err != nil {
						a.problem = "发送失败，请检查本地缓存"
					}
					a.input.composer.Focus(c)
				}
			})
		})
		a.richComposerToolbar(c, p, input)
		if a.live != nil && a.live.canSend(a.active) {
			a.bindRichEditing(c, input, p)
		}
	})
}

func (a *App) draftInput(c *ui.Context, p *contact, picked string) ui.Element {
	pal := colors(c)
	placeholder := "发送给" + p.name + "…"
	if a.live != nil && a.live.inbox[a.active].selfChat() {
		placeholder = "可以向自己发送文件或转发消息"
	}
	maxLines := 5
	if a.input.markdown {
		maxLines = 10
	}
	input := ui.TextAreaBase(c.Key("draft-"+a.active), &p.draft).Bind(&a.input.composer).Label("输入消息").
		FontSize(14.5).TextColor(pal.ink).Grow(1).MinWidth(0).Lines(1, maxLines).PaddingX(3).Placeholder(placeholder).PlaceholderColor(pal.muted)
	if a.input.focusDraft {
		a.input.focusDraft = false
		if !input.Focused() {
			end := utf8.RuneCountInString(p.draft)
			input.SetTextSelection(end, end)
			a.input.composer.Focus(c)
		}
	}
	if a.canAttach() {
		svc := c.Services()
		input.OnPaste(func(string) bool { return a.paste(svc) })
	}
	if a.canMention() && picked == "" && input.Changed() {
		a.trackMention(input, p)
	}
	p.emoji.sync(p.draft)
	if picked != "" {
		lo, hi := input.TextSelection()
		if lo > hi {
			lo, hi = hi, lo
		}
		runes := []rune(p.draft)
		lo, hi = min(lo, len(runes)), min(hi, len(runes))
		if prefix := a.input.mentionPrefix; prefix != "" && strings.HasSuffix(string(runes[:lo]), prefix) {
			lo -= utf8.RuneCountInString(prefix)
		}
		a.input.mentionPrefix = ""
		key := ""
		if wire, ok := strings.CutPrefix(picked, "emoji:"); ok {
			key, picked = wire, im.Emoji(wire)
		} else if strings.HasPrefix(picked, "Lark_Emoji_") {
			key, picked = picked, im.Emoji(picked)
		}
		input.ReplaceText(lo, hi, picked).Focus()
		p.emoji.change(p.draft, len(string(runes[:lo])), len(string(runes[:hi])), key)
	}
	p.emoji.decorate(input, pal.composer)
	return input
}

func (a *App) sendKeyHint() string {
	if a.prefs.CmdEnterToSend {
		return "⌘ Enter"
	}
	return "Enter（Shift+Enter 换行）"
}

func (a *App) latestEditableMessage() (im.Message, bool) {
	for i := len(a.chat.messages) - 1; i >= 0; i-- {
		m := a.chat.messages[i]
		if a.canEdit(m) {
			return m, true
		}
	}
	return im.Message{}, false
}

func (a *App) bindSubmitKey(input ui.Element, text *string, canSend func() bool, submit func()) {
	a.bindComposerKeys(nil, input, text, canSend, submit, false, nil, nil, nil, nil)
}

func (a *App) bindComposerKeys(c *ui.Context, input ui.Element, text *string, canSend func() bool, submit func(), allowUpEdit bool, mentionOpen func() bool, mentionIndex *int, mentionConfirm *bool, dismissMention func()) {
	input.OnTextKey(func(k ui.TextKey) bool {
		if mentionOpen != nil && mentionOpen() {
			switch k.Key {
			case ui.KeyUp:
				if mentionIndex != nil {
					*mentionIndex--
					if c != nil {
						c.Invalidate()
					}
				}
				return true
			case ui.KeyDown:
				if mentionIndex != nil {
					*mentionIndex++
					if c != nil {
						c.Invalidate()
					}
				}
				return true
			case ui.KeyTab:
				if mentionConfirm != nil {
					*mentionConfirm = true
					if c != nil {
						c.Invalidate()
					}
				}
				return true
			case ui.KeyEnter:
				if k.Mods == 0 {
					if mentionConfirm != nil {
						*mentionConfirm = true
						if c != nil {
							c.Invalidate()
						}
					}
					return true
				}
			case ui.KeyEscape:
				if dismissMention != nil {
					dismissMention()
					if c != nil {
						c.Invalidate()
					}
				}
				return true
			}
		}
		if allowUpEdit && k.Key == ui.KeyUp && k.Mods == 0 && k.Text() == "" && a.input.picker == "" && !a.selection.multi {
			if p := a.people[a.active]; p != nil && p.edit == nil && len(p.attachments) == 0 {
				if m, ok := a.latestEditableMessage(); ok {
					a.startEdit(p, m)
					if c != nil {
						c.Invalidate()
					}
					return true
				}
			}
		}
		if k.Key != ui.KeyEnter {
			return false
		}
		if a.prefs.CmdEnterToSend {
			if k.Mods == 0 && a.continueMarkdownList(k, text) {
				return true
			}
			if k.Mods != ui.Cmd {
				return false
			}
		} else {
			if k.Mods == ui.Shift && a.continueMarkdownList(k, text) {
				return true
			}
			if k.Mods != 0 && k.Mods != ui.Cmd {
				return false
			}
			if k.Mods == 0 && text != nil && protocol.HasUnclosedFence(*text) {
				return false
			}
		}
		before := k.Text()
		*text = before
		if !canSend() {
			return k.Mods == 0 && !a.prefs.CmdEnterToSend
		}
		submit()
		if *text != before {
			k.SetText(*text)
		}
		return true
	})
}

func (a *App) toggle(which string) {
	a.input.mentionPrefix, a.input.mentionQuery, a.input.pickerQuery = "", "", ""
	a.input.mentionIndex, a.input.mentionConfirm = 0, false
	if a.input.picker == which {
		a.input.picker = ""
	} else {
		a.input.picker = which
	}
}

func (a *App) pick(c *ui.Context) string {
	pal := colors(c)
	if a.input.picker == "" {
		return ""
	}
	if a.input.picker == "mention" {
		return a.mentionPicker(c)
	}
	const pickerPanelHeight = float32(308)
	var picked string
	ui.Column(c.Key("emoji-panel")).Height(pickerPanelHeight).Shrink(0).Margin(0, 20, 8).Padding(8).Gap(6).Radius(10).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
		ui.Row(c).Height(28).Shrink(0).AlignItems(ui.Center).Gap(5).Children(func() {
			for i, label := range []string{"常用表情", "表情包"} {
				mode := []string{"emoji", "stickers"}[i]
				b := ui.ButtonBase(c.Key(mode)).Height(26).PaddingX(10).Center().Radius(6).Label(label)
				fg := pal.muted
				if mode == a.input.picker {
					b.Background(pal.selected)
					fg = pal.blue
				} else if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() { ui.Text(c, label).FontSize(13).TextColor(fg) })
				if b.Clicked() {
					a.stickers.lastTab = mode
					a.input.picker = mode
					a.input.pickerQuery = ""
				}
			}
			searchHint := "搜索表情…"
			if a.input.picker == "stickers" {
				searchHint = "搜索表情包…"
			}
			ui.Row(c.Key("picker-search")).Height(26).Width(min(float32(170), max(float32(100), a.chat.width-260))).
				PaddingX(7).Gap(5).AlignItems(ui.Center).Background(pal.search).Radius(6).Border(1, pal.rule).Children(func() {
				symbol(c, "magnifyingglass", 11, pal.muted)
				ui.TextInputBase(c.Key("picker-query"), &a.input.pickerQuery).MinWidth(0).Grow(1).FontSize(12).
					Label("筛选表情").Placeholder(searchHint).PlaceholderColor(pal.muted)
				if a.input.pickerQuery != "" {
					clr := ui.ButtonBase(c.Key("picker-clear")).Label("清除表情搜索").Size(16, 16).Center().Radius(8).KeepFocus()
					clr.Children(func() { symbol(c, "xmark.circle.fill", 11, pal.muted) })
					if clr.Clicked() {
						a.input.pickerQuery = ""
					}
				}
			})
			ui.Spacer(c)
			if tool(c, "关闭表情", "xmark", false) {
				a.input.dismissPicker()
			}
		})
		if a.input.picker == "stickers" {
			a.stickerPicker(c)
			return
		}
		picked = a.emojiPicker(c)
	})
	return picked
}

type emojiGridRow struct {
	header  string
	section string
	keys    []string
}

func (a *App) emojiPicker(c *ui.Context) string {
	pal := colors(c)
	s := &a.stickers
	all := officialEmojiKeys()
	avail := max(float32(240), a.chat.width-70)
	cols := max(6, int((avail+4)/38))
	gap := float32(4)
	if cols > 1 {
		gap = min(float32(10), max(float32(4), (avail-float32(cols)*34)/float32(cols-1)))
	}

	sheet := installedEmoji()
	query := strings.TrimSpace(a.input.pickerQuery)
	filtered := all
	if query != "" {
		filtered = make([]string, 0, 24)
		for _, k := range all {
			if contains(sheet.label(k)+" "+im.Emoji(k)+" "+k, query) {
				filtered = append(filtered, k)
			}
		}
	}

	valid := make(map[string]bool, len(all))
	for _, k := range all {
		valid[k] = true
	}
	var recent []string
	if query == "" {
		for _, k := range s.recentEmoji {
			if valid[k] {
				recent = append(recent, k)
			}
		}
	}

	var rows []emojiGridRow
	appendSection := func(title, section string, keys []string) {
		if len(keys) == 0 {
			return
		}
		if title != "" {
			rows = append(rows, emojiGridRow{header: title, section: section})
		}
		for i := 0; i < len(keys); i += cols {
			end := min(len(keys), i+cols)
			rows = append(rows, emojiGridRow{section: section, keys: keys[i:end]})
		}
	}
	if len(recent) > 0 {
		appendSection("最近使用", "recent", recent)
		appendSection("全部表情", "all", filtered)
	} else {
		appendSection("", "all", filtered)
	}

	s.emojiList.Key = func(i int) any {
		r := rows[i]
		if r.header != "" {
			return "ehdr-" + r.header
		}
		if len(r.keys) > 0 {
			return "erow-" + r.section + "-" + r.keys[0]
		}
		return i
	}
	var picked string
	if len(rows) == 0 {
		ui.Column(c).Grow(1).MinHeight(0).Center().Children(func() {
			ui.Text(c, "没有匹配的表情").FontSize(13).TextColor(pal.muted)
		})
	} else {
		ui.List(c.Key("emoji-grid"), &s.emojiList, len(rows), func(i int) {
			r := rows[i]
			if r.header != "" {
				ui.Text(c, r.header).FontSize(11.5).FontWeight(550).TextColor(pal.muted).Padding(4, 2, 2, 4)
				return
			}
			ui.Row(c).Gap(gap).Padding(2, 0).Children(func() {
				for _, key := range r.keys {
					choice := im.Emoji(key)
					tip := sheet.label(key)
					if tip == "" {
						tip = choice
					}
					b := ui.ButtonBase(c.Key(r.section+"-"+key)).Size(34, 34).Center().Radius(6).Label(choice).Tooltip(tip).KeepFocus()
					if b.Hovered() {
						b.Background(pal.hover)
					}
					b.Children(func() { drawEmoji(c, key, 24) })
					if b.Clicked() {
						picked = "emoji:" + key
						s.rememberRecentEmoji(key)
						a.input.dismissPicker()
					}
				}
			})
		}).Grow(1).MinHeight(0).Basis(0)
	}

	ui.Row(c).Height(28).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
		footer := "官方表情 " + number(len(all))
		if query != "" {
			footer = "匹配表情 " + number(len(filtered)) + " / " + number(len(all))
		}
		ui.Text(c, footer).FontSize(12).TextColor(pal.muted)
		ui.Spacer(c)
		ui.Text(c, "点击插入输入框").FontSize(11.5).TextColor(pal.muted)
	})
	return picked
}
