package im

import (
	"regexp"
	"strings"
)

var genericURLPattern = regexp.MustCompile(`https?://[^\s"'<>)\]}，。；！？、]+`)

// ExtractLinks collects unique http(s) URLs from message buttons, card blocks,
// rich-text fragments, and plain text in deterministic order (buttons first).
func ExtractLinks(m Message) []string {
	if m.Removed {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimRight(strings.TrimSpace(raw), ".,;:!?)】》」』'\"`")
		if raw == "" || !(strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")) {
			return
		}
		if seen[raw] || len(out) >= 16 {
			return
		}
		seen[raw] = true
		out = append(out, raw)
	}
	addText := func(text string) {
		if text == "" || !strings.Contains(text, "http") {
			return
		}
		for _, u := range genericURLPattern.FindAllString(text, 16) {
			add(u)
		}
	}
	var walkCard func([]CardBlock)
	walkCard = func(blocks []CardBlock) {
		for _, b := range blocks {
			for _, run := range b.Runs {
				add(run.Href)
				addText(run.Text)
			}
			for _, col := range b.Columns {
				walkCard(col.Blocks)
			}
			for _, row := range b.Rows {
				for _, cell := range row {
					for _, run := range cell.Runs {
						add(run.Href)
						addText(run.Text)
					}
				}
			}
		}
	}
	for _, btn := range m.Buttons {
		add(btn.OpenURL)
	}
	for _, f := range m.Fragments {
		add(f.Href)
	}
	if m.Card != nil {
		walkCard(m.Card.Blocks)
	}
	addText(m.Content)
	return out
}
