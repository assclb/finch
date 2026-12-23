package im

import "strings"

// CardDoc is a compact structured representation of a Feishu interactive card
// (both Schema 1.0 and Schema 2.0). Stored optionally on Message.Card so
// non-card messages incur zero memory overhead.
type CardDoc struct {
	Title      string      `json:"title,omitempty"`
	Subtitle   string      `json:"subtitle,omitempty"`
	Template   string      `json:"template,omitempty"`
	HeaderTags []CardTag   `json:"header_tags,omitempty"`
	Blocks     []CardBlock `json:"blocks,omitempty"`
}

// CardTag represents a colored pill badge in a card header, text, or table option cell.
type CardTag struct {
	Text  string `json:"text"`
	Color string `json:"color,omitempty"`
}

// CardBlock is one visual block inside a CardDoc.
// Kind is one of: "text", "hr", "columns", "table", "note", "callout", "code", "image".
type CardBlock struct {
	Kind    string       `json:"kind"`
	Runs    []CardRun    `json:"runs,omitempty"`
	Align   string       `json:"align,omitempty"`
	Color   string       `json:"color,omitempty"`
	Columns []CardColumn `json:"columns,omitempty"`
	Headers []string     `json:"headers,omitempty"`
	Rows    [][]CardCell `json:"rows,omitempty"`
	Image   *Attachment  `json:"image,omitempty"`
	Alt     string       `json:"alt,omitempty"`
	Code    string       `json:"code,omitempty"`
	Lang    string       `json:"lang,omitempty"`
}

// CardColumn is one column inside a "columns" block.
type CardColumn struct {
	Weight int         `json:"weight,omitempty"`
	Blocks []CardBlock `json:"blocks,omitempty"`
}

// CardCell holds one cell inside a "table" block.
type CardCell struct {
	Runs []CardRun `json:"runs,omitempty"`
	Tags []CardTag `json:"tags,omitempty"`
}

// CardRun is one inline text, link, badge, mention, or line break inside a card block.
type CardRun struct {
	Text       string `json:"text,omitempty"`
	Href       string `json:"href,omitempty"`
	Bold       bool   `json:"bold,omitempty"`
	Italic     bool   `json:"italic,omitempty"`
	Strike     bool   `json:"strike,omitempty"`
	InlineCode bool   `json:"code,omitempty"`
	Color      string `json:"color,omitempty"`
	TagColor   string `json:"tag_color,omitempty"`
	MentionID  string `json:"mention_id,omitempty"`
	Newline    bool   `json:"br,omitempty"`
}

// HasTable reports whether the card contains at least one table block (which benefits
// from a slightly wider card container).
func (d *CardDoc) HasTable() bool {
	if d == nil {
		return false
	}
	var walk func([]CardBlock) bool
	walk = func(blocks []CardBlock) bool {
		for _, b := range blocks {
			if b.Kind == "table" && len(b.Headers) > 0 {
				return true
			}
			for _, col := range b.Columns {
				if walk(col.Blocks) {
					return true
				}
			}
		}
		return false
	}
	return walk(d.Blocks)
}

// PlainText builds a clean, searchable plain-text summary of the card.
func (d *CardDoc) PlainText() string {
	if d == nil {
		return ""
	}
	var lines []string
	if t := strings.TrimSpace(d.Title); t != "" {
		lines = append(lines, t)
	}
	if s := strings.TrimSpace(d.Subtitle); s != "" {
		lines = append(lines, s)
	}
	var walk func([]CardBlock)
	walk = func(blocks []CardBlock) {
		for _, b := range blocks {
			switch b.Kind {
			case "text", "note", "callout":
				if s := strings.TrimSpace(CardRunsText(b.Runs)); s != "" {
					lines = append(lines, s)
				}
			case "columns":
				for _, col := range b.Columns {
					walk(col.Blocks)
				}
			case "table":
				if len(b.Headers) > 0 {
					lines = append(lines, strings.Join(b.Headers, " | "))
				}
				for _, row := range b.Rows {
					cells := make([]string, 0, len(row))
					for _, cell := range row {
						if len(cell.Tags) > 0 {
							ts := make([]string, 0, len(cell.Tags))
							for _, tg := range cell.Tags {
								if tg.Text != "" {
									ts = append(ts, tg.Text)
								}
							}
							cells = append(cells, strings.Join(ts, ", "))
						} else {
							cells = append(cells, strings.TrimSpace(strings.ReplaceAll(CardRunsText(cell.Runs), "\n", " ")))
						}
					}
					if rowText := strings.TrimSpace(strings.Join(cells, " | ")); rowText != "" {
						lines = append(lines, rowText)
					}
				}
			case "code":
				if s := strings.TrimSpace(b.Code); s != "" {
					lines = append(lines, s)
				}
			case "image":
				if b.Alt != "" {
					lines = append(lines, "[图片] "+b.Alt)
				} else {
					lines = append(lines, "[图片]")
				}
			}
		}
	}
	walk(d.Blocks)
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// CardRunsText joins CardRuns into readable plain text.
func CardRunsText(runs []CardRun) string {
	var b strings.Builder
	for _, r := range runs {
		if r.Newline {
			b.WriteByte('\n')
			continue
		}
		if r.Text != "" {
			b.WriteString(r.Text)
		} else if r.Href != "" {
			b.WriteString(r.Href)
		}
	}
	return b.String()
}

// IsInternalCardActionAPI reports whether a URL is a Feishu internal card
// callback endpoint (such as actionv2) rather than a human-browsable page.
func IsInternalCardActionAPI(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(u, "/lark/card/api/") ||
		strings.Contains(u, "/open-apis/card/api/") ||
		strings.Contains(u, "/open-apis/api/v2/message/action") ||
		strings.Contains(u, "/open-apis/message/v3/action") ||
		strings.Contains(u, "/lark-vote/vote")
}
