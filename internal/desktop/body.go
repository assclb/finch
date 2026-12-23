package desktop

import (
	"slices"
	"strings"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func (a *App) body(c *ui.Context, m im.Message, bg ui.Color, width float32) {
	if m.Type == im.TranscriptMessage {
		a.recordCard(c, m, width)
		return
	}
	if m.Type == im.CardMessage {
		a.renderCard(c, m, bg, width)
		return
	}
	if m.Share != nil {
		a.shareCardView(c, m, width)
		return
	}
	if m.Type == im.AudioMessage && m.Attachment != nil {
		a.voiceBubble(c, m, bg, width)
		return
	}
	if !a.topicRoot(m) && needsUnifiedBubble(m) {
		inner := max(width-26, 120)
		ui.Column(c).MaxWidth(width).Gap(8).Padding(10, 13).Radius(10).Background(bg).ContextMenu(a.menuFor(c, m)).Children(func() {
			a.bodyRuns(c, m, bg, inner, true)
		})
		return
	}
	a.bodyRuns(c, m, bg, width, a.topicRoot(m))
}

func needsUnifiedBubble(m im.Message) bool {
	hasCode, hasRich, hasPhoto := false, false, false
	for _, r := range m.Fragments {
		if r.Code {
			hasCode = true
		}
		if r.Heading || r.Quote || r.Bold || r.Italic || r.Strike || r.InlineCode {
			hasRich = true
		}
		if r.Photo != nil {
			hasPhoto = true
		}
	}
	if hasCode || hasRich {
		return true
	}
	if hasPhoto && strings.TrimSpace(m.Content) != "" && strings.TrimSpace(m.Content) != "[图片]" {
		return true
	}
	if m.Type == 2 && strings.Contains(m.Content, "```") {
		return true
	}
	return false
}

func isInlineFragment(r im.Fragment) bool {
	return !r.Code && !r.Heading && !r.Quote && r.Photo == nil && r.Emotion == "" &&
		(r.Href != "" || r.MentionID != "" || r.Bold || r.Italic || r.Strike || r.InlineCode)
}

func (a *App) bodyRuns(c *ui.Context, m im.Message, bg ui.Color, width float32, inBubble bool) {
	pal := colors(c)
	if !inBubble && len(m.Fragments) > 0 && a.emojiLine(c, m, bg, width) {
		return
	}
	frags := m.Fragments
	if inferred := a.inferredMentionFragments(m); len(inferred) > 0 {
		if len(frags) == 0 {
			frags = inferred
		} else {
			merged := make([]im.Fragment, 0, len(frags)+len(inferred))
			merged = append(merged, frags...)
			for _, inf := range inferred {
				overlap := false
				for _, ex := range frags {
					if inf.Start < ex.End && inf.End > ex.Start {
						overlap = true
						break
					}
				}
				if !overlap {
					merged = append(merged, inf)
				}
			}
			slices.SortFunc(merged, func(x, y im.Fragment) int {
				if x.Start != y.Start {
					return x.Start - y.Start
				}
				return y.End - x.End
			})
			frags = merged
		}
	}
	at, index := 0, 0
	var inlines []im.Fragment
	flush := func(end int) {
		if end > at {
			a.paragraphs(c, m, bg, width, at, end, inlines, inBubble)
		}
		inlines = nil
	}
	lastBlock := 0
	for i := 0; i < len(frags); i++ {
		run := frags[i]
		if run.Start < lastBlock || run.End <= run.Start || run.End > len(m.Content) {
			continue
		}
		if isInlineFragment(run) {
			inlines = append(inlines, run)
			continue
		}
		lastBlock = run.End
		flush(run.Start)
		part := m.Content[run.Start:run.End]
		switch {
		case run.Code:
			a.codeBlock(c, m, width, strings.TrimSuffix(part, "\n"), run.Lang, inBubble)
		case run.Emotion != "":
			a.drawEmoji(c, run.Emotion, 22)
		case run.Heading:
			ui.Text(c, strings.TrimSpace(part)).FontSize(16.5 + float32(a.prefs.Font)).FontWeight(650).MaxWidth(width).Selectable().TextColor(pal.ink).ContextMenu(a.menuFor(c, m))
		case run.Quote:
			var qInlines []im.Fragment
			for i+1 < len(frags) && isInlineFragment(frags[i+1]) && frags[i+1].Start >= run.Start && frags[i+1].End <= run.End {
				i++
				qInlines = append(qInlines, frags[i])
			}
			a.quoteBlock(c, m, bg, width, run.Start, run.End, qInlines)
		case run.Photo != nil:
			index++
			inline := m
			inline.Attachment = run.Photo
			inline.Content = "内嵌图片 " + number(index)
			if !a.messageAsset(c.Key(run.Start), inline, bg) {
				a.paragraphs(c, m, bg, width, run.Start, run.End, nil, inBubble)
			}
		default:
			a.paragraphs(c, m, bg, width, run.Start, run.End, nil, inBubble)
		}
		at = run.End
	}
	flush(len(m.Content))
}
