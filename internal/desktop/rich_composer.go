package desktop

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

func (a *App) richComposerHeader(c *ui.Context, p *contact) {
	if !a.input.markdown {
		return
	}
	pal := colors(c)
	ui.Column(c.Key("rich-hdr")).Gap(6).Children(func() {
		ui.TextInputBase(c.Key("rich-title-"+a.active), &p.title).Label("富文本标题").
			FontSize(15).FontWeight(650).TextColor(pal.ink).Placeholder("添加标题（可选）").PlaceholderColor(pal.muted).
			Padding(2, 3, 4, 3).WidthPercent(100)
		ui.Box(c).Height(1).WidthPercent(100).Background(pal.rule)
		a.richPreviewBox(c, p)
	})
}

func (a *App) richComposerToolbar(c *ui.Context, p *contact, input ui.Element) {
	if !a.input.markdown {
		return
	}
	pal := colors(c)
	btn := func(label, tip string, active bool, bold, italic, strike bool) bool {
		b := ui.ButtonBase(c.Key("fmt-"+label)).Label(tip).Tooltip(tip).Height(24).PaddingX(7).Radius(5).Center().KeepFocus()
		fg := pal.muted
		if active {
			b.Background(pal.selected)
			fg = pal.blue
		} else if b.Hovered() {
			b.Background(pal.hover)
			fg = pal.ink
		}
		b.Children(func() {
			sp := ui.Span{Text: label, Size: 12.5, Color: fg}
			if bold {
				sp.Weight = 700
			}
			if italic {
				sp.Italic = true
			}
			if strike {
				sp.Strikethrough = true
			}
			ui.RichText(c, sp)
		})
		return b.Clicked()
	}
	ui.Row(c.Key("rich-bar")).AlignItems(ui.Center).Gap(3).Wrap().Children(func() {
		if btn("B", "加粗 (⌘B)", false, true, false, false) {
			a.wrapSelection(c, input, p, "**", "**")
		}
		if btn("I", "斜体 (⌘I)", false, false, true, false) {
			a.wrapSelection(c, input, p, "*", "*")
		}
		if btn("S", "删除线", false, false, false, true) {
			a.wrapSelection(c, input, p, "~~", "~~")
		}
		if btn("</>", "行内代码 (⌘E)", false, false, false, false) {
			a.wrapSelection(c, input, p, "`", "`")
		}
		if btn("代码块", "插入代码块", false, false, false, false) {
			a.insertCodeFence(c, input, p)
		}
		if btn("引用", "插入引用块", false, false, false, false) {
			a.prefixCurrentLine(c, input, p, "> ")
		}
		if btn("• 列表", "插入无序列表", false, false, false, false) {
			a.prefixCurrentLine(c, input, p, "- ")
		}
		if btn("1. 列表", "插入有序列表", false, false, false, false) {
			a.prefixCurrentLine(c, input, p, "1. ")
		}
		ui.Spacer(c)
		if btn("预览", "切换实时效果预览", a.input.richPreview, false, false, false) {
			a.input.richPreview = !a.input.richPreview
		}
		if btn("收起", "退出富文本模式", false, false, false, false) {
			a.input.markdown = false
			a.input.richPreview = false
		}
	})
}

func (a *App) richPreviewBox(c *ui.Context, p *contact) {
	if !a.input.richPreview {
		return
	}
	title := strings.TrimSpace(p.title)
	text := strings.TrimSpace(p.draft)
	if title == "" && text == "" {
		return
	}
	pal := colors(c)
	content, frags := protocol.PreviewMarkdown(title, text)
	preview := im.Message{
		ID:        "rich-preview",
		ChatID:    a.active,
		Type:      2,
		Direction: "out",
		Content:   content,
		Fragments: frags,
	}
	previewW := max(a.chat.width-120, 260)
	ui.Scroll(c.Key("rich-preview")).Gap(4).Padding(8, 10).Radius(8).Background(pal.sidebar).Border(1, pal.rule).MaxHeight(190).Children(func() {
		ui.Text(c, "发送效果预览").FontSize(11.5).TextColor(pal.muted)
		a.body(c, preview, pal.outgoing, min(previewW, 480))
	})
}

func (a *App) bindRichEditing(c *ui.Context, input ui.Element, p *contact) {
	if input.Shortcut(ui.Cmd, ui.KeyB) {
		a.input.markdown = true
		a.wrapSelection(c, input, p, "**", "**")
	} else if input.Shortcut(ui.Cmd, ui.KeyI) {
		a.input.markdown = true
		a.wrapSelection(c, input, p, "*", "*")
	} else if input.Shortcut(ui.Cmd, ui.KeyE) {
		a.input.markdown = true
		a.wrapSelection(c, input, p, "`", "`")
	}
}

func (a *App) wrapSelection(c *ui.Context, input ui.Element, p *contact, prefix, suffix string) {
	runes := []rune(p.draft)
	lo, hi := input.TextSelection()
	if lo > hi {
		lo, hi = hi, lo
	}
	lo, hi = min(max(lo, 0), len(runes)), min(max(hi, 0), len(runes))
	selected := string(runes[lo:hi])
	replacement := prefix + selected + suffix
	input.ReplaceText(lo, hi, replacement)
	cursor := lo + utf8.RuneCountInString(prefix) + utf8.RuneCountInString(selected)
	if selected == "" {
		cursor = lo + utf8.RuneCountInString(prefix)
	}
	input.SetTextSelection(cursor, cursor)
	a.input.composer.Focus(c)
}

func (a *App) insertCodeFence(c *ui.Context, input ui.Element, p *contact) {
	runes := []rune(p.draft)
	lo, hi := input.TextSelection()
	if lo > hi {
		lo, hi = hi, lo
	}
	lo, hi = min(max(lo, 0), len(runes)), min(max(hi, 0), len(runes))
	selected := string(runes[lo:hi])
	lead := ""
	if lo > 0 && runes[lo-1] != '\n' {
		lead = "\n"
	}
	head := lead + "```\n"
	tail := "\n```"
	input.ReplaceText(lo, hi, head+selected+tail)
	cursor := lo + utf8.RuneCountInString(head) + utf8.RuneCountInString(selected)
	input.SetTextSelection(cursor, cursor)
	a.input.composer.Focus(c)
}

func (a *App) prefixCurrentLine(c *ui.Context, input ui.Element, p *contact, marker string) {
	runes := []rune(p.draft)
	lo, hi := input.TextSelection()
	if lo > hi {
		lo, hi = hi, lo
	}
	lo = min(max(lo, 0), len(runes))
	lineStart := lo
	for lineStart > 0 && runes[lineStart-1] != '\n' {
		lineStart--
	}
	input.ReplaceText(lineStart, lineStart, marker)
	cursor := lo + utf8.RuneCountInString(marker)
	input.SetTextSelection(cursor, cursor)
	a.input.composer.Focus(c)
}

// continueMarkdownList handles smart bullet/numbered list continuation when
// inserting a newline in the composer. Returns true if it handled the key.
func (a *App) continueMarkdownList(k ui.TextKey, text *string) bool {
	s := k.Text()
	if s == "" {
		return false
	}
	idx := strings.LastIndexByte(s, '\n')
	line := s[idx+1:]
	var next string
	switch {
	case line == "- " || line == "* ":
		next = s[:idx+1]
	case strings.HasPrefix(line, "- "):
		next = s + "\n- "
	case strings.HasPrefix(line, "* "):
		next = s + "\n* "
	default:
		dot := strings.Index(line, ". ")
		if dot <= 0 || dot > 4 {
			return false
		}
		n, err := strconv.Atoi(line[:dot])
		if err != nil || n <= 0 {
			return false
		}
		if len(line) == dot+2 {
			next = s[:idx+1]
		} else {
			next = s + "\n" + strconv.Itoa(n+1) + ". "
		}
	}
	if text != nil {
		*text = next
	}
	k.SetText(next)
	a.input.focusDraft = true
	return true
}
