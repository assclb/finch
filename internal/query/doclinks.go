package query

import (
	"regexp"
	"strings"

	"finch/internal/im"
)

// DocLink is a normalized Feishu/Lark cloud document or wiki reference
// extracted from a chat message.
type DocLink struct {
	URL   string `json:"url"`
	Type  string `json:"type"`
	Token string `json:"token"`
}

var feishuDocURLPattern = regexp.MustCompile(`https?://[a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*\.(?:feishu\.cn|larkoffice\.com|larksuite\.com)/(?:drive/folder|docx|doc|wiki|sheets|sheet|base|bitable|file|slides|mindnotes|board)/[A-Za-z0-9_-]{6,}(?:[^\s"'<>)\]}，。；！？、]*)`)

// ExtractDocLinks finds all unique Feishu/Lark document and wiki links inside
// a message's plain text, rich-text hyperlinks, interactive card blocks,
// buttons, and forwarded chat records.
func ExtractDocLinks(m im.Message) []DocLink {
	if m.Removed {
		return nil
	}
	var out []DocLink
	seen := map[string]bool{}
	addRaw := func(raw string) {
		if raw == "" {
			return
		}
		for _, match := range feishuDocURLPattern.FindAllString(raw, -1) {
			link, key, ok := parseDocLink(match)
			if !ok || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, link)
		}
	}
	var walkMsg func(im.Message, int)
	var walkCard func([]im.CardBlock)
	walkCard = func(blocks []im.CardBlock) {
		for _, b := range blocks {
			for _, run := range b.Runs {
				addRaw(run.Href)
				addRaw(run.Text)
			}
			for _, col := range b.Columns {
				walkCard(col.Blocks)
			}
			for _, row := range b.Rows {
				for _, cell := range row {
					for _, run := range cell.Runs {
						addRaw(run.Href)
						addRaw(run.Text)
					}
				}
			}
			if b.Code != "" {
				addRaw(b.Code)
			}
		}
	}
	walkMsg = func(msg im.Message, depth int) {
		if depth > 4 || msg.Removed {
			return
		}
		addRaw(msg.Content)
		for _, f := range msg.Fragments {
			addRaw(f.Href)
		}
		for _, btn := range msg.Buttons {
			addRaw(btn.OpenURL)
		}
		if msg.Card != nil {
			addRaw(msg.Card.Title)
			addRaw(msg.Card.Subtitle)
			walkCard(msg.Card.Blocks)
		}
		for _, rec := range msg.Record {
			for _, f := range rec.Fragments {
				addRaw(f.Href)
			}
			if rec.Nested != nil {
				walkMsg(*rec.Nested, depth+1)
			}
		}
	}
	walkMsg(m, 0)
	return out
}

func parseDocLink(raw string) (DocLink, string, bool) {
	cleaned := strings.TrimRight(strings.TrimSpace(raw), ".,;:!?)】》」』'\"`")
	if idx := strings.IndexByte(cleaned, '#'); idx >= 0 {
		cleaned = cleaned[:idx]
	}
	base, rawQuery, _ := strings.Cut(cleaned, "?")
	schemeEnd := strings.Index(base, "://")
	if schemeEnd < 0 {
		return DocLink{}, "", false
	}
	rest := base[schemeEnd+3:]
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return DocLink{}, "", false
	}
	pathStr := strings.Trim(rest[slash+1:], "/")
	parts := strings.Split(pathStr, "/")
	if len(parts) < 2 {
		return DocLink{}, "", false
	}
	var kind, token string
	if parts[0] == "drive" && len(parts) >= 3 && parts[1] == "folder" {
		kind, token = "folder", parts[2]
	} else {
		kind, token = normalizeDocKind(parts[0]), parts[1]
	}
	if kind == "" || len(token) < 6 {
		return DocLink{}, "", false
	}
	// Strip noisy share tracking params for stable deduplication while keeping
	// meaningful sub-target selectors such as sheet/table/view.
	keyParts := []string{kind, token}
	var kept []string
	if rawQuery != "" {
		for _, pair := range strings.Split(rawQuery, "&") {
			if pair == "" {
				continue
			}
			k, v, _ := strings.Cut(pair, "=")
			if k == "from" || k == "fromScene" || k == "open_in_browser" {
				continue
			}
			kept = append(kept, pair)
			if (k == "table" || k == "view" || k == "sheet") && v != "" {
				keyParts = append(keyParts, k+"="+v)
			}
		}
	}
	cleanURL := base
	if len(kept) > 0 {
		cleanURL += "?" + strings.Join(kept, "&")
	}
	return DocLink{URL: cleanURL, Type: kind, Token: token}, strings.Join(keyParts, ":"), true
}

func normalizeDocKind(seg string) string {
	switch strings.ToLower(seg) {
	case "docx":
		return "docx"
	case "doc":
		return "doc"
	case "wiki":
		return "wiki"
	case "sheet", "sheets":
		return "sheets"
	case "base", "bitable":
		return "base"
	case "file":
		return "file"
	case "slides":
		return "slides"
	case "mindnotes":
		return "mindnote"
	case "board":
		return "board"
	default:
		return ""
	}
}
