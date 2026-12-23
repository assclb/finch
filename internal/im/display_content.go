package im

import (
	"html"
	"strings"
)

// DisplayContent also handles older cached bodies. Never rewrite an indexed
// text run: offsets are UTF-8 bytes, and a code sample can itself contain HTML.
func DisplayContent(kind int, text string, runs []Fragment, summary string) (string, []Fragment) {
	switch kind {
	case 4, 2:
		if len(runs) == 0 && strings.HasPrefix(text, "<p>") && strings.HasSuffix(text, "</p>") {
			text = paragraphs(text)
		}
	case CardMessage:
		return cardContent(text, runs, summary)
	}
	return text, runs
}

// Accept a complete sequence of paragraphs only. Do not interpret arbitrary
// HTML or replace tags inside inline/fenced code.
func paragraphs(text string) string {
	if strings.Contains(text, "`") {
		return text
	}
	var out strings.Builder
	for rest := text; rest != ""; {
		body, ok := strings.CutPrefix(rest, "<p>")
		if !ok {
			return text
		}
		part, tail, closed := strings.Cut(body, "</p>")
		if !closed {
			return text
		}
		part = strings.ReplaceAll(part, "<br>", "\n")
		part = strings.ReplaceAll(part, "<br/>", "\n")
		part = strings.ReplaceAll(part, "<br />", "\n")
		if strings.ContainsAny(part, "<>") {
			return text
		}
		out.WriteString(html.UnescapeString(part))
		rest = strings.TrimLeft(tail, " \t\r\n")
		if rest != "" {
			out.WriteByte('\n')
		}
	}
	// A literal example such as &lt;p&gt;...&lt;/p&gt; must not turn into
	// another wrapper on the next cache read.
	if strings.TrimSpace(out.String()) == "" || strings.HasPrefix(out.String(), "<p>") {
		return text
	}
	return out.String()
}

const (
	cardUpgrade   = "Upgrade to the latest app version to view the content"
	cardUpgradeZH = "请升级至最新版本客户端，以查看内容"
)

func cardContent(text string, runs []Fragment, summary string) (string, []Fragment) {
	upgrade := ""
	switch {
	case strings.HasSuffix(text, cardUpgrade):
		upgrade = cardUpgrade
	case strings.HasSuffix(text, cardUpgradeZH):
		upgrade = cardUpgradeZH
	default:
		return text, runs
	}
	start, keep := 0, 0
	if len(runs) > 0 && runs[0].Heading && runs[0].Start == 0 && runs[0].End > 0 && runs[0].End < len(text) {
		start, keep = runs[0].End, 1
	}
	body := strings.TrimSpace(text[start:])
	// The compatibility card has one banner and a stock notice. A regular
	// card containing the same sentence alongside real content stays intact.
	if body == "[图片]\n"+upgrade && len(runs) == keep+1 {
		f := runs[keep]
		if f.Photo == nil || f.Photo.Width != 1728 || f.Photo.Height != 576 ||
			f.Start < start || f.End <= f.Start || f.End > len(text) || text[f.Start:f.End] != "[图片]" {
			return text, runs
		}
	} else if body != upgrade || len(runs) != keep {
		return text, runs
	}
	summary = strings.TrimSpace(summary)
	if summary == "" || summary == text[:start] || strings.Contains(summary, cardUpgrade) || strings.Contains(summary, cardUpgradeZH) || summary == "[图片]" || summary == "[卡片]" {
		summary = "请在飞书中查看完整卡片"
	}
	if start == 0 {
		return summary, nil
	}
	return text[:start] + "\n" + summary, runs[:keep:keep]
}
