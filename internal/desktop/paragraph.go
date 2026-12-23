package desktop

import (
	"net/url"
	"regexp"
	"strings"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

var linkText = regexp.MustCompile("https?://[^\\s<>，。！？、（）\\x60]+")
var templateLink = regexp.MustCompile(`\[[^\]\n]+\]\(https?://[^\s)]+\)`)
var language = regexp.MustCompile(`^[a-zA-Z0-9_.+#-]{1,24}$`)

func safeLink(target string) bool {
	u, err := url.Parse(target)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

// Older cached posts can have literal Markdown examples without a code run.
// Keep repeated link templates verbatim without changing the stored message.
func literalTemplate(m im.Message) bool {
	if m.Type != 2 || len(m.Fragments) != 0 || !strings.Contains(m.Content, "](") || strings.Contains(m.Content, "```") {
		return false
	}
	var label string
	for line := range strings.SplitSeq(m.Content, "\n") {
		if match := templateLink.FindString(line); match != "" {
			key, _, _ := strings.Cut(match, "](")
			if label == key {
				return true
			}
			label = key
		}
	}
	return false
}

func (a *App) paragraphs(c *ui.Context, m im.Message, bg ui.Color, width float32, start, end int, inlines []im.Fragment, inBubble bool) {
	// Fences pasted into a plain chat message are part of the source. Keep
	// prose and examples in one selectable text node, including the fences.
	if m.Type == 4 && len(m.Fragments) == 0 {
		before, rest, found := strings.Cut(m.Content, "```")
		_, after, closed := strings.Cut(rest, "```")
		if found && (strings.TrimSpace(before) != "" || strings.TrimSpace(after) != "" || !closed) {
			a.paragraph(c, m, bg, width, start, end, inlines, inBubble)
			return
		}
	}
	if literalTemplate(m) {
		a.codeBlock(c, m, width, m.Content, "", inBubble)
		return
	}
	for start < end {
		before, after, ok := strings.Cut(m.Content[start:end], "```")
		code, tail, closed := strings.Cut(after, "```")
		if !ok || !closed {
			a.paragraph(c, m, bg, width, start, end, inlines, inBubble)
			return
		}
		a.paragraph(c, m, bg, width, start, start+len(before), inlines, inBubble)
		lang := ""
		if head, body, newline := strings.Cut(code, "\n"); newline && (head == "" || language.MatchString(strings.TrimSpace(head))) {
			lang, code = strings.TrimSpace(head), body
		}
		a.codeBlock(c, m, width, strings.TrimSuffix(code, "\n"), lang, inBubble)
		start = end - len(tail)
	}
}

func (a *App) quoteBlock(c *ui.Context, m im.Message, bg ui.Color, width float32, start, end int, inlines []im.Fragment) {
	pal := colors(c)
	ui.Row(c).Gap(8).MaxWidth(width).Children(func() {
		ui.Box(c).Width(3).MinHeight(18).Radius(2).Background(pal.blue)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			a.paragraph(c, m, bg, max(width-14, 80), start, end, inlines, true)
		})
	})
}

func formatPostBullets(s string, isPost bool) string {
	if !isPost || !strings.Contains(s, "- ") {
		return s
	}
	lines := strings.Split(s, "\n")
	changed := false
	for i, line := range lines {
		if strings.HasPrefix(line, "- ") {
			lines[i] = "• " + line[2:]
			changed = true
		}
	}
	if !changed {
		return s
	}
	return strings.Join(lines, "\n")
}

func (a *App) paragraph(c *ui.Context, m im.Message, bg ui.Color, width float32, start, end int, inlines []im.Fragment, inBubble bool) {
	raw := m.Content[start:end]
	text := strings.Trim(raw, "\n")
	if text == "" {
		return
	}
	start += len(raw) - len(strings.TrimLeft(raw, "\n"))
	end = start + len(text)
	pal := colors(c)
	font := float32(15 + a.prefs.Font)
	codeBg := pal.sidebar
	if inBubble {
		codeBg = pal.canvas
	}
	hasRunInRange := false
	for _, run := range inlines {
		if run.Start >= start && run.End <= end && run.End > run.Start {
			hasRunInRange = true
			break
		}
	}
	bubble := func(s string) ui.Element {
		el := ui.Text(c, s).Selectable().ContextMenu(a.menuFor(c, m)).FontSize(font).LineHeight(1.42).TextColor(pal.ink).MaxWidth(width)
		if !inBubble && !a.topicRoot(m) && m.Type != im.CardMessage {
			el.Padding(8, 13).Radius(10).Background(bg)
		}
		return el
	}
	if !hasRunInRange && !strings.Contains(text, "http") {
		bubble(formatPostBullets(im.MentionText(text), m.Type == 2))
		return
	}
	// Inline children share one line layout, selection and bubble, including punctuation.
	host := ui.RichText(c).Selectable().ContextMenu(a.menuFor(c, m)).FontSize(font).LineHeight(1.42).TextColor(pal.ink).MaxWidth(width)
	if !inBubble && !a.topicRoot(m) && m.Type != im.CardMessage {
		host.Padding(8, 13).Radius(10).Background(bg)
	}
	var mentionPopAnchor ui.Element
	var mentionPopKey string
	host.Children(func() {
		plain := func(s string) {
			if s != "" {
				ui.Text(c, formatPostBullets(im.MentionText(s), m.Type == 2))
			}
		}
		anchor := func(label, target string) {
			ui.Link(c, label, target).TextColor(pal.blue).Tooltip(target).ContextMenu(a.menuFor(c, m))
		}
		auto := func(s string) {
			pos := 0
			for _, pair := range linkText.FindAllStringIndex(s, 12) {
				target := strings.TrimRight(s[pair[0]:pair[1]], ").,;!?")
				if !safeLink(target) {
					continue
				}
				plain(s[pos:pair[0]])
				anchor(target, target)
				pos = pair[0] + len(target)
			}
			plain(s[pos:])
		}
		cur := start
		for idx, run := range inlines {
			if run.Start < cur || run.End > end || run.End <= run.Start {
				continue
			}
			if run.Start > cur {
				auto(m.Content[cur:run.Start])
			}
			part := m.Content[run.Start:run.End]
			switch {
			case run.MentionID != "":
				el, key := a.mentionSpan(c, m, part, run.MentionID, idx)
				if key != "" && a.profileCard.anchorKey == key {
					mentionPopAnchor, mentionPopKey = el, key
				}
			case run.Href != "" && safeLink(run.Href):
				lbl := strings.TrimSuffix(part, "("+run.Href+")")
				lnk := ui.Link(c, lbl, run.Href).TextColor(pal.blue).Tooltip(run.Href).ContextMenu(a.menuFor(c, m))
				if run.Bold {
					lnk.FontWeight(650)
				}
				if run.Italic {
					lnk.Italic()
				}
			case run.InlineCode || run.Bold || run.Italic || run.Strike:
				sp := ui.Span{Text: im.MentionText(part)}
				if run.Bold {
					sp.Weight = 650
				}
				if run.Italic {
					sp.Italic = true
				}
				if run.Strike {
					sp.Strikethrough = true
				}
				if run.InlineCode {
					sp.Font = "Menlo"
					sp.Size = max(font-1.5, 11)
					sp.Background = codeBg
					sp.Radius = 4
					sp.PaddingX = 4
					sp.PaddingY = 1
				}
				ui.RichText(c, sp)
			default:
				plain(part)
			}
			cur = run.End
		}
		rest := m.Content[cur:end]
		for {
			before, after, open := strings.Cut(rest, "```")
			auto(before)
			if !open {
				break
			}
			code, tail, closed := strings.Cut(after, "```")
			if !closed {
				ui.Text(c, "```"+after)
				break
			}
			ui.Text(c, "```"+code+"```")
			rest = tail
		}
	})
	if mentionPopKey != "" {
		a.attachProfilePopover(c, mentionPopAnchor, mentionPopKey)
	}
}

func (a *App) mentionSpan(c *ui.Context, m im.Message, part, userID string, idx int) (ui.Element, string) {
	pal := colors(c)
	dark := pal.canvas == graphite.canvas
	label := im.MentionText(part)
	cleanName := strings.TrimSpace(strings.TrimPrefix(label, "@"))
	selfID := ""
	if a.live != nil {
		selfID = a.live.account.ID
	}
	clickable := a.live != nil && userID != "" && userID != "all"
	anchorKey := ""
	if clickable {
		anchorKey = "at-" + m.ID + "-" + number(idx) + "-" + userID
	}

	sp := ui.Span{Text: label, Color: pal.blue, Weight: 550}
	tip := ""
	if clickable {
		tip = "查看 " + cleanName + " 的个人资料"
	}
	// Own outgoing message mentioning a specific teammate: show read/unread badge.
	if m.Direction == "out" && userID != "" && userID != "all" && userID != selfID {
		if known, read := a.mentionReadState(m, userID); known {
			if read {
				bg, fg := ui.Hex("#dcfce7"), ui.Hex("#15803d")
				if dark {
					bg, fg = ui.Hex("#1b4332"), ui.Hex("#6ee7b7")
				}
				sp = ui.Span{Text: label + " ✓", Color: fg, Weight: 550, Background: bg, Radius: 5, PaddingX: 5, PaddingY: 1}
				tip = label + " 已读 · 点击查看资料"
			} else {
				bg, fg := ui.Hex("#eef4ff"), pal.blue
				if dark {
					bg, fg = ui.Hex("#1e3a5f"), ui.Hex("#93c5fd")
				}
				sp = ui.Span{Text: label + " ○", Color: fg, Weight: 550, Background: bg, Radius: 5, PaddingX: 5, PaddingY: 1}
				tip = label + " 未读 · 点击查看资料"
			}
		}
	} else if userID == "all" || (selfID != "" && userID == selfID) {
		sp = ui.Span{Text: label, Color: pal.blue, Weight: 600, Background: pal.selected, Radius: 5, PaddingX: 4, PaddingY: 1}
	}

	el := ui.RichText(c.Key("sp-"+anchorKey), sp)
	if tip != "" {
		el.Tooltip(tip)
	}
	if clickable {
		el.Cursor(ui.CursorPointer).Label("查看提及 " + cleanName)
		if el.Clicked() {
			a.toggleProfilePopover(anchorKey, userID, cleanName, a.members.people[userID].AvatarURL)
		}
	}
	return el, anchorKey
}

func (a *App) codeBlock(c *ui.Context, m im.Message, width float32, code, lang string, inBubble bool) {
	if code == "" {
		return
	}
	if lang == "" {
		lang = "代码"
	}
	pal := colors(c)
	cardBg := pal.sidebar
	if inBubble {
		cardBg = pal.canvas
	}
	boxW := min(width, 460)
	if !inBubble {
		boxW = width
	}
	ui.Column(c).MinWidth(min(boxW, 240)).MaxWidth(boxW).Gap(7).Background(cardBg).Radius(8).Border(1, pal.rule).Padding(8, 11, 10).Clip().ContextMenu(a.menuFor(c, m)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			symbol(c, "chevron.left.forwardslash.chevron.right", 12, pal.muted)
			ui.Text(c, lang).TextColor(pal.muted).FontSize(12).FontWeight(550)
			ui.Spacer(c)
			b := ui.ButtonBase(c).Label("复制代码").Tooltip("复制代码").Padding(3, 5).Radius(5).Gap(4).AlignItems(ui.Center)
			if b.Hovered() {
				b.Background(pal.hover)
			}
			b.Children(func() {
				symbol(c, "doc.on.doc", 12, pal.muted)
				ui.Text(c, "复制代码").FontSize(12).TextColor(pal.muted)
			})
			if b.Clicked() {
				c.Services().WriteClipboard(code)
			}
		})
		spans := highlightCodeSpans(code, lang, c.Theme().Dark, pal.ink)
		ui.RichText(c, spans...).Selectable().Font("Menlo").FontSize(13.5 + float32(a.prefs.Font)).LineHeight(1.5).MaxWidth(max(boxW-24, 120)).TextColor(pal.ink).ContextMenu(a.menuFor(c, m))
	})
}
