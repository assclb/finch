package desktop

import (
	"cmp"
	"strings"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

type cardThemeColors struct {
	bg     ui.Color
	fg     ui.Color
	subFg  ui.Color
	accent ui.Color
	tinted bool
}

func cardHeaderTheme(name string, dark bool, pal *palette) cardThemeColors {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "red", "carmine":
		if dark {
			return cardThemeColors{bg: ui.Hex("#c93f3b"), fg: white, subFg: ui.RGBA(1, 1, 1, .84), accent: ui.Hex("#ef534f"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#ef4b46"), fg: white, subFg: ui.RGBA(1, 1, 1, .88), accent: ui.Hex("#ef4b46"), tinted: true}
	case "orange":
		if dark {
			return cardThemeColors{bg: ui.Hex("#c96b16"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#f58220"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#f07c19"), fg: white, subFg: ui.RGBA(1, 1, 1, .88), accent: ui.Hex("#f07c19"), tinted: true}
	case "yellow":
		if dark {
			return cardThemeColors{bg: ui.Hex("#b5850b"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#e0a800"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#dfa000"), fg: white, subFg: ui.RGBA(1, 1, 1, .9), accent: ui.Hex("#dfa000"), tinted: true}
	case "green", "lime":
		if dark {
			return cardThemeColors{bg: ui.Hex("#28891f"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#34b328"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#2ea121"), fg: white, subFg: ui.RGBA(1, 1, 1, .88), accent: ui.Hex("#2ea121"), tinted: true}
	case "turquoise":
		if dark {
			return cardThemeColors{bg: ui.Hex("#12877a"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#18a899"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#169c8e"), fg: white, subFg: ui.RGBA(1, 1, 1, .88), accent: ui.Hex("#169c8e"), tinted: true}
	case "wathet":
		if dark {
			return cardThemeColors{bg: ui.Hex("#147bb0"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#249ad6"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#1892d1"), fg: white, subFg: ui.RGBA(1, 1, 1, .88), accent: ui.Hex("#1892d1"), tinted: true}
	case "blue":
		if dark {
			return cardThemeColors{bg: ui.Hex("#285cc7"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#4382ff"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#3370ff"), fg: white, subFg: ui.RGBA(1, 1, 1, .88), accent: ui.Hex("#3370ff"), tinted: true}
	case "indigo":
		if dark {
			return cardThemeColors{bg: ui.Hex("#3f4bc4"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#5c6bf5"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#4e5cf6"), fg: white, subFg: ui.RGBA(1, 1, 1, .88), accent: ui.Hex("#4e5cf6"), tinted: true}
	case "purple", "violet":
		if dark {
			return cardThemeColors{bg: ui.Hex("#6b3bc4"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#8e5df5"), tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#7a42f4"), fg: white, subFg: ui.RGBA(1, 1, 1, .88), accent: ui.Hex("#7a42f4"), tinted: true}
	case "grey", "gray":
		if dark {
			return cardThemeColors{bg: ui.Hex("#3c4048"), fg: pal.ink, subFg: pal.muted, accent: pal.muted, tinted: true}
		}
		return cardThemeColors{bg: ui.Hex("#5e6573"), fg: white, subFg: ui.RGBA(1, 1, 1, .85), accent: ui.Hex("#646a73"), tinted: true}
	default:
		return cardThemeColors{bg: pal.sidebar, fg: pal.ink, subFg: pal.muted, accent: pal.blue, tinted: false}
	}
}

func cardTagPalette(color string, dark bool, pal *palette) (bg, fg ui.Color) {
	switch strings.ToLower(strings.TrimSpace(color)) {
	case "green", "lime":
		if dark {
			return ui.Hex("#1d3b24"), ui.Hex("#75e088")
		}
		return ui.Hex("#e3f7e6"), ui.Hex("#1f7a2e")
	case "blue":
		if dark {
			return ui.Hex("#1c3259"), ui.Hex("#7db2ff")
		}
		return ui.Hex("#e3edff"), ui.Hex("#245bdb")
	case "wathet", "turquoise":
		if dark {
			return ui.Hex("#193847"), ui.Hex("#6bd3f5")
		}
		return ui.Hex("#e0f4fc"), ui.Hex("#0d7490")
	case "orange", "yellow":
		if dark {
			return ui.Hex("#422d14"), ui.Hex("#ffb35c")
		}
		return ui.Hex("#fff0db"), ui.Hex("#c25b06")
	case "red", "carmine":
		if dark {
			return ui.Hex("#471f22"), ui.Hex("#ff8580")
		}
		return ui.Hex("#fde8e7"), ui.Hex("#c92a25")
	case "purple", "violet", "indigo":
		if dark {
			return ui.Hex("#32224d"), ui.Hex("#c49eff")
		}
		return ui.Hex("#efe8ff"), ui.Hex("#6532cc")
	default:
		if dark {
			return ui.Hex("#323438"), pal.muted
		}
		return ui.Hex("#eef0f4"), pal.muted
	}
}

func cardRunTextColor(color string, dark bool, pal *palette) (ui.Color, bool) {
	switch strings.ToLower(strings.TrimSpace(color)) {
	case "grey", "gray", "neutral":
		return pal.muted, true
	case "red", "carmine":
		if dark {
			return ui.Hex("#ff8077"), true
		}
		return ui.Hex("#d83931"), true
	case "green", "lime":
		if dark {
			return ui.Hex("#66d479"), true
		}
		return ui.Hex("#228636"), true
	case "blue", "indigo":
		return pal.blue, true
	case "orange", "yellow":
		if dark {
			return ui.Hex("#ffaa4c"), true
		}
		return ui.Hex("#c96306"), true
	case "purple", "violet":
		if dark {
			return ui.Hex("#c094ff"), true
		}
		return ui.Hex("#6e38d4"), true
	case "turquoise", "wathet":
		if dark {
			return ui.Hex("#67d2eb"), true
		}
		return ui.Hex("#0c7c99"), true
	default:
		return pal.ink, false
	}
}

func (a *App) renderCard(c *ui.Context, m im.Message, bg ui.Color, width float32) {
	pal := colors(c)
	doc := m.Card
	if doc == nil {
		// Fallback for legacy cards without a structured CardDoc.
		cardW := min(width, 380)
		ui.Column(c).Width(cardW).Gap(10).Padding(14).Background(pal.canvas).Border(1, pal.rule).Radius(12).Clip().ContextMenu(a.menuFor(c, m)).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				symbol(c, "rectangle.on.rectangle", 14, pal.blue)
				ui.Text(c, "消息卡片").FontSize(12).FontWeight(550).TextColor(pal.blue)
			})
			a.bodyRuns(c, m, bg, cardW-28, true)
			a.cardButtons(c, m)
		})
		return
	}

	maxW := float32(460)
	if doc.HasTable() {
		maxW = 560
	}
	cardW := min(width, maxW)
	if cardW < 240 {
		cardW = width
	}
	dark := c.Theme().Dark
	hasHeader := doc.Title != "" || doc.Subtitle != "" || len(doc.HeaderTags) > 0
	hdr := cardHeaderTheme(doc.Template, dark, pal)

	// Trim trailing HR if there are no visible buttons below it.
	btns := visibleCardButtons(m.Buttons)
	blocks := doc.Blocks
	for len(blocks) > 0 && blocks[len(blocks)-1].Kind == "hr" && len(btns) == 0 {
		blocks = blocks[:len(blocks)-1]
	}

	ui.Column(c).Width(cardW).Background(pal.canvas).Border(1, pal.rule).Radius(12).Clip().ContextMenu(a.menuFor(c, m)).Children(func() {
		if hasHeader {
			ui.Column(c).FillWidth().Gap(5).Padding(11, 14).Background(hdr.bg).Children(func() {
				if doc.Title != "" {
					ui.Text(c, doc.Title).FontSize(14.5 + float32(a.prefs.Font)).FontWeight(650).LineHeight(1.32).Selectable().TextColor(hdr.fg).MaxWidth(cardW - 28).ContextMenu(a.menuFor(c, m))
				}
				if doc.Subtitle != "" {
					ui.Text(c, doc.Subtitle).FontSize(12 + float32(a.prefs.Font)).LineHeight(1.35).Selectable().TextColor(hdr.subFg).MaxWidth(cardW - 28).ContextMenu(a.menuFor(c, m))
				}
				if len(doc.HeaderTags) > 0 {
					ui.Row(c).Wrap().Gap(6).Children(func() {
						for _, tg := range doc.HeaderTags {
							a.renderCardTag(c, tg, hdr.tinted, dark, pal)
						}
					})
				}
			})
			if !hdr.tinted {
				ui.Box(c).FillWidth().Height(1).Background(pal.rule)
			}
		}

		if len(blocks) > 0 || len(btns) > 0 || a.cardAction.msgRef == ref(m) {
			innerW := max(cardW-28, 120)
			ui.Column(c).FillWidth().Gap(9).Padding(12, 14).Children(func() {
				if !hasHeader {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						symbol(c, "rectangle.on.rectangle", 13, pal.blue)
						ui.Text(c, "消息卡片").FontSize(12).FontWeight(550).TextColor(pal.blue)
					})
				}
				a.renderCardBlocks(c, m, bg, blocks, innerW, dark, pal, 0)
				a.cardButtons(c, m)
			})
		}
	})
}

func (a *App) renderCardTag(c *ui.Context, tg im.CardTag, onColoredHeader, dark bool, pal *palette) {
	var tagBg, tagFg ui.Color
	if onColoredHeader {
		tagBg = ui.RGBA(1, 1, 1, .22)
		tagFg = white
		if tg.Color != "" && tg.Color != "default" {
			tagBg, tagFg = cardTagPalette(tg.Color, false, pal)
		}
	} else {
		tagBg, tagFg = cardTagPalette(tg.Color, dark, pal)
	}
	ui.Box(c).Padding(2, 7).Radius(5).Background(tagBg).Children(func() {
		ui.Text(c, tg.Text).FontSize(11.5 + float32(a.prefs.Font)*0.5).FontWeight(550).TextColor(tagFg).MaxLines(1)
	})
}

func (a *App) renderCardBlocks(c *ui.Context, m im.Message, bg ui.Color, blocks []im.CardBlock, width float32, dark bool, pal *palette, depth int) {
	if depth > 6 {
		return
	}
	imgIdx := 0
	for i, blk := range blocks {
		switch blk.Kind {
		case "hr":
			ui.Box(c).FillWidth().Height(1).Background(pal.rule)

		case "columns":
			if len(blk.Columns) == 0 {
				continue
			}
			totalW := 0
			for _, col := range blk.Columns {
				totalW += max(col.Weight, 1)
			}
			gap := float32(12)
			avail := max(width-gap*float32(len(blk.Columns)-1), 60)
			ui.Row(c).FillWidth().Gap(gap).AlignItems(ui.Start).Children(func() {
				for _, col := range blk.Columns {
					w := max(col.Weight, 1)
					colW := avail * float32(w) / float32(totalW)
					ui.Column(c).Grow(float32(w)).MinWidth(0).Gap(4).Children(func() {
						a.renderCardBlocks(c, m, bg, col.Blocks, colW, dark, pal, depth+1)
					})
				}
			})

		case "text":
			a.renderCardRuns(c, m, blk.Runs, width, 13.5+float32(a.prefs.Font), pal.ink, dark, pal)

		case "note":
			a.renderCardRuns(c, m, blk.Runs, width, 12+float32(a.prefs.Font), pal.muted, dark, pal)

		case "callout":
			accent := cardHeaderTheme(blk.Color, dark, pal).accent
			if blk.Color == "" || blk.Color == "grey" || blk.Color == "gray" {
				accent = pal.rule
			}
			ui.Row(c).FillWidth().Gap(8).Padding(8, 10).Radius(8).Background(pal.sidebar).Children(func() {
				ui.Box(c).Width(3).MinHeight(16).Radius(2).Background(accent)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					a.renderCardRuns(c, m, blk.Runs, max(width-31, 80), 13+float32(a.prefs.Font), pal.ink, dark, pal)
				})
			})

		case "table":
			a.renderCardTable(c, m, blk, width, dark, pal)

		case "code":
			a.codeBlock(c, m, width, blk.Code, blk.Lang, true)

		case "image":
			if blk.Image != nil {
				imgIdx++
				inline := m
				inline.Attachment = blk.Image
				inline.Content = cmp.Or(blk.Alt, "卡片图片 "+number(imgIdx))
				a.messageAsset(c.Key("card-img-"+number(depth*100+i)), inline, bg)
			}
		}
	}
}

func (a *App) renderCardRuns(c *ui.Context, m im.Message, runs []im.CardRun, width, font float32, defaultColor ui.Color, dark bool, pal *palette) {
	if len(runs) == 0 {
		return
	}
	host := ui.RichText(c).Selectable().ContextMenu(a.menuFor(c, m)).FontSize(font).LineHeight(1.48).TextColor(defaultColor).MaxWidth(width)
	var mentionPopAnchor ui.Element
	var mentionPopKey string
	host.Children(func() {
		for idx, run := range runs {
			if run.Newline {
				ui.Text(c, "\n")
				continue
			}
			if run.TagColor != "" {
				tagBg, tagFg := cardTagPalette(run.TagColor, dark, pal)
				ui.RichText(c, ui.Span{
					Text:       run.Text,
					Background: tagBg,
					Color:      tagFg,
					Size:       max(font-1.5, 11),
					Weight:     550,
					Radius:     4,
					PaddingX:   5,
					PaddingY:   1,
				})
				continue
			}
			if run.Href != "" && safeLink(run.Href) {
				lbl := cmp.Or(run.Text, run.Href)
				lnk := ui.Link(c, lbl, run.Href).TextColor(pal.blue).Tooltip(run.Href).ContextMenu(a.menuFor(c, m))
				if run.Bold {
					lnk.FontWeight(650)
				}
				if run.Italic {
					lnk.Italic()
				}
				continue
			}
			if run.MentionID != "" {
				el, key := a.mentionSpan(c, m, run.Text, run.MentionID, 1000+idx)
				if key != "" && a.profileCard.anchorKey == key {
					mentionPopAnchor, mentionPopKey = el, key
				}
				continue
			}
			text := im.MentionText(run.Text)
			if text == "" {
				continue
			}
			col, hasCol := cardRunTextColor(run.Color, dark, pal)
			styled := run.Bold || run.Italic || run.Strike || run.InlineCode || hasCol
			if !styled && strings.Contains(text, "http") {
				a.renderAutoLinks(c, m, text, pal)
				continue
			}
			if !styled {
				ui.Text(c, text)
				continue
			}
			sp := ui.Span{Text: text}
			if hasCol {
				sp.Color = col
			}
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
				sp.Background = pal.sidebar
				sp.Radius = 4
				sp.PaddingX = 4
				sp.PaddingY = 1
			}
			ui.RichText(c, sp)
		}
	})
	if mentionPopKey != "" {
		a.attachProfilePopover(c, mentionPopAnchor, mentionPopKey)
	}
}

func (a *App) renderAutoLinks(c *ui.Context, m im.Message, s string, pal *palette) {
	pos := 0
	for _, pair := range linkText.FindAllStringIndex(s, 8) {
		target := strings.TrimRight(s[pair[0]:pair[1]], ").,;!?")
		if !safeLink(target) {
			continue
		}
		if pair[0] > pos {
			ui.Text(c, s[pos:pair[0]])
		}
		ui.Link(c, target, target).TextColor(pal.blue).Tooltip(target).ContextMenu(a.menuFor(c, m))
		pos = pair[0] + len(target)
	}
	if pos < len(s) {
		ui.Text(c, s[pos:])
	}
}

func (a *App) renderCardTable(c *ui.Context, m im.Message, blk im.CardBlock, width float32, dark bool, pal *palette) {
	cols := len(blk.Headers)
	if cols == 0 {
		return
	}
	// Estimate relative column weights from content length so long description columns get more width.
	weights := make([]float32, cols)
	totalW := float32(0)
	for i := 0; i < cols; i++ {
		maxLen := len([]rune(blk.Headers[i]))
		isTagOnly := len(blk.Rows) > 0
		for _, row := range blk.Rows {
			if i >= len(row) {
				continue
			}
			cell := row[i]
			if len(cell.Runs) > 0 {
				isTagOnly = false
				if n := len([]rune(im.CardRunsText(cell.Runs))); n > maxLen {
					maxLen = n
				}
			}
			for _, tg := range cell.Tags {
				if n := len([]rune(tg.Text)) + 2; n > maxLen {
					maxLen = n
				}
			}
		}
		w := float32(1)
		switch {
		case isTagOnly:
			w = 1.0
		case maxLen >= 28:
			w = 2.4
		case maxLen >= 14:
			w = 1.6
		}
		weights[i] = w
		totalW += w
	}

	gap := float32(8)
	avail := max(width-20-gap*float32(cols-1), 80)
	hdrFont := 12 + float32(a.prefs.Font)*0.5
	cellFont := 12.5 + float32(a.prefs.Font)*0.75

	ui.Column(c).FillWidth().Radius(8).Border(1, pal.rule).Clip().Children(func() {
		ui.Row(c).FillWidth().Gap(gap).Padding(7, 10).Background(pal.sidebar).AlignItems(ui.Center).Children(func() {
			for i, h := range blk.Headers {
				colW := avail * weights[i] / totalW
				ui.Column(c).Grow(weights[i]).MinWidth(0).Children(func() {
					ui.Text(c, h).FontSize(hdrFont).FontWeight(600).TextColor(pal.muted).MaxWidth(colW)
				})
			}
		})
		for _, row := range blk.Rows {
			ui.Box(c).FillWidth().Height(1).Background(pal.rule)
			ui.Row(c).FillWidth().Gap(gap).Padding(7, 10).AlignItems(ui.Start).Children(func() {
				for i := 0; i < cols; i++ {
					colW := avail * weights[i] / totalW
					var cell im.CardCell
					if i < len(row) {
						cell = row[i]
					}
					ui.Column(c).Grow(weights[i]).MinWidth(0).Gap(4).Children(func() {
						if len(cell.Tags) > 0 {
							ui.Row(c).Wrap().Gap(4).Children(func() {
								for _, tg := range cell.Tags {
									a.renderCardTag(c, tg, false, dark, pal)
								}
							})
						}
						if len(cell.Runs) > 0 {
							a.renderCardRuns(c, m, cell.Runs, colW, cellFont, pal.ink, dark, pal)
						}
					})
				}
			})
		}
	})
}
