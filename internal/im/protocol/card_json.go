package protocol

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"

	"finch/internal/im"
	"google.golang.org/protobuf/encoding/protowire"
)

const (
	maxCardBlocks    = 80
	maxCardTableRows = 40
	maxCardTableCols = 8
)

var (
	cardMDTokenRe = regexp.MustCompile(`(\[[^\]\n]+\]\(https?://[^\s)]+\)|\*\*[^*\n]+\*\*|~~[^~\n]+~~|` + "`[^`\n]+`" + `|<font\s+color=['"]?([a-zA-Z0-9_-]+)['"]?\s*>([^<]*)</font>|<at\s+id=['"]?([^'">\s]+)['"]?\s*>([^<]*)</at>)`)
)

type cardHeaderMeta struct {
	title    string
	subtitle string
	template string
}

// decodeCardHeaderMeta extracts title and color template from Card.Header (field 8).
func decodeCardHeaderMeta(raw []byte) cardHeaderMeta {
	var title, mainTitle, subtitle, tmpl string
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if typ == protowire.BytesType {
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			switch num {
			case 1:
				title = strings.TrimSpace(s)
			case 5:
				tmpl = strings.ToLower(strings.TrimSpace(s))
			case 10:
				mainTitle = strings.TrimSpace(s)
			case 11:
				subtitle = strings.TrimSpace(s)
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			break
		}
		raw = raw[m:]
	}
	return cardHeaderMeta{
		title:    cmp.Or(mainTitle, title),
		subtitle: subtitle,
		template: tmpl,
	}
}

// decodeCardResources extracts imageID -> Attachment (field 1) and
// userID -> display name (field 2) mappings from Card field 21 (CardResource).
func decodeCardResources(raw []byte) (map[string]*im.Attachment, map[string]string) {
	var images map[string]*im.Attachment
	var users map[string]string
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if (num == 1 || num == 2) && typ == protowire.BytesType {
			entry, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			var id string
			var valBytes []byte
			for len(entry) > 0 {
				en, et, el := protowire.ConsumeTag(entry)
				if el < 0 {
					break
				}
				entry = entry[el:]
				if en == 1 && et == protowire.BytesType {
					s, sm := protowire.ConsumeString(entry)
					if sm < 0 {
						break
					}
					id = s
					entry = entry[sm:]
				} else if en == 2 && et == protowire.BytesType {
					b, sm := protowire.ConsumeBytes(entry)
					if sm < 0 {
						break
					}
					valBytes = b
					entry = entry[sm:]
				} else {
					sm := protowire.ConsumeFieldValue(en, et, entry)
					if sm < 0 {
						break
					}
					entry = entry[sm:]
				}
			}
			if id == "" || len(valBytes) == 0 {
				continue
			}
			if num == 1 {
				if att := decodeCardImageEntry(valBytes); att != nil {
					if images == nil {
						images = map[string]*im.Attachment{}
					}
					images[id] = att
				}
			} else if num == 2 {
				if name := decodeCardUserEntry(valBytes); name != "" {
					if users == nil {
						users = map[string]string{}
					}
					users[id] = name
				}
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			break
		}
		raw = raw[m:]
	}
	return images, users
}

func decodeCardUserEntry(raw []byte) string {
	var name string
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if num == 2 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				break
			}
			name = strings.TrimSpace(s)
			raw = raw[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			break
		}
		raw = raw[m:]
	}
	return name
}

func decodeCardImageEntry(raw []byte) *im.Attachment {
	var key string
	var w, h int
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		switch {
		case (num == 2 || num == 4 || num == 5 || num == 6) && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return nil
			}
			if key == "" && strings.HasPrefix(s, "img_") {
				key = s
			}
			raw = raw[m:]
		case num == 7 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				return nil
			}
			w = int(v)
			raw = raw[m:]
		case num == 8 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				return nil
			}
			h = int(v)
			raw = raw[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return nil
			}
			raw = raw[m:]
		}
	}
	if key == "" {
		return nil
	}
	return &im.Attachment{Key: key, Image: true, Width: w, Height: h}
}

type jsonCardParser struct {
	images  map[string]*im.Attachment
	users   map[string]string
	buttons []im.CardButton
	count   int
}

func parseJSONCardDoc(raw string, hdrMeta cardHeaderMeta, images map[string]*im.Attachment, users map[string]string) (*im.CardDoc, []im.CardButton) {
	var doc map[string]any
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return nil, nil
	}
	p := &jsonCardParser{images: images, users: users}
	card := &im.CardDoc{
		Title:    hdrMeta.title,
		Subtitle: hdrMeta.subtitle,
		Template: hdrMeta.template,
	}

	if header, ok := doc["header"].(map[string]any); ok {
		hp := nodeProps(header)
		if t := strings.ToLower(strings.TrimSpace(strField(hp, "template"))); t != "" {
			card.Template = t
		}
		if titleObj, ok := hp["title"].(map[string]any); ok {
			if s := cleanCardText(extractPlainText(titleObj)); s != "" {
				card.Title = s
			}
		}
		if subObj, ok := hp["subtitle"].(map[string]any); ok {
			if s := cleanCardText(extractPlainText(subObj)); s != "" {
				card.Subtitle = s
			}
		}
		for _, key := range []string{"textTagList", "text_tag_list"} {
			if tags, ok := hp[key].([]any); ok {
				for _, item := range tags {
					if tg := parseCardTag(item); tg.Text != "" {
						card.HeaderTags = append(card.HeaderTags, tg)
					}
				}
			}
		}
	}

	// Prefer Schema 2.0 newBody when present (avoids the compatibility downgrade placeholder in body).
	var rootEls []any
	if nb, ok := doc["newBody"].(map[string]any); ok {
		rootEls = sliceField(nodeProps(nb), "elements")
	}
	if len(rootEls) == 0 {
		if body, ok := doc["body"].(map[string]any); ok {
			rootEls = sliceField(nodeProps(body), "elements")
		}
	}
	if len(rootEls) == 0 {
		rootEls = sliceField(doc, "elements")
	}

	card.Blocks = p.parseBlocks(rootEls, 0)
	if card.Title == "" && len(card.Blocks) == 0 && len(p.buttons) == 0 {
		return nil, nil
	}
	return card, p.buttons
}

func nodeProps(m map[string]any) map[string]any {
	if prop, ok := m["property"].(map[string]any); ok {
		return prop
	}
	return m
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func sliceField(m map[string]any, keys ...string) []any {
	for _, k := range keys {
		if s, ok := m[k].([]any); ok && len(s) > 0 {
			return s
		}
	}
	return nil
}

func intField(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

func boolField(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if b, ok := m[k].(bool); ok {
			return b
		}
	}
	return false
}

func extractPlainText(node any) string {
	m, ok := node.(map[string]any)
	if !ok {
		return ""
	}
	prop := nodeProps(m)
	if s := strField(prop, "content", "text"); s != "" {
		return s
	}
	if sub, ok := prop["text"].(map[string]any); ok {
		if s := extractPlainText(sub); s != "" {
			return s
		}
	}
	if els := sliceField(prop, "elements"); len(els) > 0 {
		var sb strings.Builder
		for _, item := range els {
			sb.WriteString(extractPlainText(item))
		}
		if s := strings.TrimSpace(sb.String()); s != "" {
			return s
		}
	}
	return ""
}

func parseCardTag(node any) im.CardTag {
	m, ok := node.(map[string]any)
	if !ok {
		return im.CardTag{}
	}
	prop := nodeProps(m)
	text := cleanCardText(extractPlainText(prop["text"]))
	if text == "" {
		text = cleanCardText(strField(prop, "content", "text"))
	}
	color := strings.ToLower(strings.TrimSpace(strField(prop, "color")))
	return im.CardTag{Text: text, Color: color}
}

func (p *jsonCardParser) parseBlocks(nodes []any, depth int) []im.CardBlock {
	if depth > 12 || len(nodes) == 0 || p.count >= maxCardBlocks {
		return nil
	}
	var out []im.CardBlock
	for _, item := range nodes {
		if p.count >= maxCardBlocks {
			break
		}
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		blocks := p.parseElement(m, depth+1)
		out = append(out, blocks...)
	}
	return out
}

func (p *jsonCardParser) parseElement(m map[string]any, depth int) []im.CardBlock {
	if depth > 14 || p.count >= maxCardBlocks {
		return nil
	}
	tag := strings.ToLower(strings.TrimSpace(strField(m, "tag")))
	prop := nodeProps(m)

	switch tag {
	case "hr":
		p.count++
		return []im.CardBlock{{Kind: "hr"}}

	case "column_set":
		colsRaw := sliceField(prop, "columns")
		var cols []im.CardColumn
		for _, cItem := range colsRaw {
			cm, ok := cItem.(map[string]any)
			if !ok {
				continue
			}
			cp := nodeProps(cm)
			blocks := p.parseBlocks(sliceField(cp, "elements"), depth+1)
			if len(blocks) == 0 {
				continue
			}
			w := intField(cp, "weight")
			if w <= 0 {
				w = 1
			}
			cols = append(cols, im.CardColumn{Weight: w, Blocks: blocks})
		}
		if len(cols) == 0 {
			return nil
		}
		if len(cols) == 1 {
			return cols[0].Blocks
		}
		if len(cols) > 4 {
			cols = cols[:4]
		}
		p.count++
		return []im.CardBlock{{Kind: "columns", Columns: cols}}

	case "column", "body", "form", "interactive_container":
		return p.parseBlocks(sliceField(prop, "elements"), depth+1)

	case "div":
		var out []im.CardBlock
		if txtObj, ok := prop["text"].(map[string]any); ok {
			out = append(out, p.parseElement(txtObj, depth+1)...)
		}
		if fields := sliceField(prop, "fields"); len(fields) > 0 {
			out = append(out, p.parseDivFields(fields, depth+1)...)
		}
		if extra, ok := prop["extra"].(map[string]any); ok {
			out = append(out, p.parseElement(extra, depth+1)...)
		}
		return out

	case "markdown", "markdown_v1":
		els := sliceField(prop, "elements")
		if len(els) == 0 {
			if fb, ok := m["fallback"].(map[string]any); ok {
				els = sliceField(nodeProps(fb), "elements")
			}
		}
		align := strings.ToLower(strings.TrimSpace(strField(prop, "textAlign", "text_align")))
		if len(els) > 0 {
			return p.parseInlineContainer(els, align, depth+1)
		}
		if content := strField(prop, "content"); content != "" {
			runs := parseRawMarkdownRuns(content)
			if len(runs) > 0 {
				p.count++
				return []im.CardBlock{{Kind: "text", Align: align, Runs: runs}}
			}
		}
		return nil

	case "plain_text", "lark_md":
		if els := sliceField(prop, "elements"); len(els) > 0 {
			return p.parseInlineContainer(els, strField(prop, "textAlign", "text_align"), depth+1)
		}
		if content := strField(prop, "content"); content != "" {
			var runs []im.CardRun
			if tag == "lark_md" {
				runs = parseRawMarkdownRuns(content)
			} else {
				r := buildPlainTextRun(prop, content)
				if r.Text != "" {
					runs = []im.CardRun{r}
				}
			}
			if len(runs) > 0 {
				p.count++
				return []im.CardBlock{{Kind: "text", Runs: runs}}
			}
		}
		return nil

	case "table":
		if tbl, ok := p.parseTable(prop, depth+1); ok {
			p.count++
			return []im.CardBlock{tbl}
		}
		return nil

	case "note":
		els := sliceField(prop, "elements")
		blocks := p.parseInlineContainer(els, "left", depth+1)
		var runs []im.CardRun
		for i, b := range blocks {
			if i > 0 && len(runs) > 0 {
				runs = append(runs, im.CardRun{Text: "  "})
			}
			runs = append(runs, b.Runs...)
		}
		if len(runs) > 0 {
			p.count++
			return []im.CardBlock{{Kind: "note", Runs: runs}}
		}
		return nil

	case "callout", "collapsible_panel":
		var out []im.CardBlock
		if hdr, ok := prop["header"].(map[string]any); ok {
			hp := nodeProps(hdr)
			if titleObj, ok := hp["title"].(map[string]any); ok {
				if title := cleanCardText(extractPlainText(titleObj)); title != "" {
					p.count++
					out = append(out, im.CardBlock{
						Kind: "text",
						Runs: []im.CardRun{{Text: title, Bold: true}},
					})
				}
			}
		}
		inner := p.parseBlocks(sliceField(prop, "elements"), depth+1)
		if tag == "callout" && len(inner) == 1 && inner[0].Kind == "text" {
			inner[0].Kind = "callout"
			inner[0].Color = strings.ToLower(strField(prop, "borderColor", "backgroundColor"))
			return inner
		}
		return append(out, inner...)

	case "img":
		imgID := strField(prop, "imageID", "img_key", "image_key")
		alt := cleanCardText(extractPlainText(prop["alt"]))
		var att *im.Attachment
		if imgID != "" && p.images != nil {
			att = p.images[imgID]
		}
		if att == nil && strings.HasPrefix(imgID, "img_") {
			att = &im.Attachment{Key: imgID, Image: true}
		}
		if att != nil {
			// Skip stock Feishu downgrade banner (1728x576) if somehow reached.
			if att.Width == 1728 && att.Height == 576 && alt == "" {
				return nil
			}
			p.count++
			return []im.CardBlock{{Kind: "image", Image: att, Alt: alt}}
		}
		return nil

	case "action":
		for _, aItem := range sliceField(prop, "actions") {
			if am, ok := aItem.(map[string]any); ok {
				p.parseElement(am, depth+1)
			}
		}
		return nil

	case "button":
		if len(p.buttons) < maxCardButtons {
			if btn := parseJSONButton(m, len(p.buttons)); btn.Label != "" {
				p.buttons = append(p.buttons, btn)
			}
		}
		return nil

	default:
		var out []im.CardBlock
		if els := sliceField(prop, "elements"); len(els) > 0 {
			out = append(out, p.parseBlocks(els, depth+1)...)
		}
		if acts := sliceField(prop, "actions"); len(acts) > 0 {
			out = append(out, p.parseBlocks(acts, depth+1)...)
		}
		return out
	}
}

func (p *jsonCardParser) parseDivFields(fields []any, depth int) []im.CardBlock {
	var out []im.CardBlock
	var shortPair []im.CardColumn
	flushPair := func() {
		if len(shortPair) == 0 {
			return
		}
		if len(shortPair) == 1 {
			out = append(out, shortPair[0].Blocks...)
		} else {
			p.count++
			out = append(out, im.CardBlock{Kind: "columns", Columns: shortPair})
		}
		shortPair = nil
	}
	for _, fItem := range fields {
		fm, ok := fItem.(map[string]any)
		if !ok {
			continue
		}
		fp := nodeProps(fm)
		txtObj, ok := fp["text"].(map[string]any)
		if !ok {
			continue
		}
		blocks := p.parseElement(txtObj, depth+1)
		if len(blocks) == 0 {
			continue
		}
		if boolField(fp, "isShort", "is_short") {
			shortPair = append(shortPair, im.CardColumn{Weight: 1, Blocks: blocks})
			if len(shortPair) == 2 {
				flushPair()
			}
		} else {
			flushPair()
			out = append(out, blocks...)
		}
	}
	flushPair()
	return out
}

func (p *jsonCardParser) parseInlineContainer(els []any, align string, depth int) []im.CardBlock {
	if depth > 16 || len(els) == 0 {
		return nil
	}
	var out []im.CardBlock
	var runs []im.CardRun
	flush := func() {
		trimmed := trimCardRuns(runs)
		if len(trimmed) > 0 {
			p.count++
			out = append(out, im.CardBlock{Kind: "text", Align: align, Runs: trimmed})
		}
		runs = nil
	}

	var walkInline func(items []any, d int)
	walkInline = func(items []any, d int) {
		if d > 16 {
			return
		}
		for _, item := range items {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			tag := strings.ToLower(strings.TrimSpace(strField(m, "tag")))
			prop := nodeProps(m)
			switch tag {
			case "plain_text":
				if content := strField(prop, "content"); content != "" {
					if r := buildPlainTextRun(prop, content); r.Text != "" {
						runs = append(runs, r)
					}
				}
			case "br":
				runs = append(runs, im.CardRun{Newline: true})
			case "link":
				href := extractCardLinkURL(prop)
				label := cleanCardText(strField(prop, "content", "text"))
				if label == "" {
					label = href
				}
				if label != "" {
					r := buildPlainTextRun(prop, label)
					r.Href = href
					runs = append(runs, r)
				}
			case "at", "person":
				uid := strField(prop, "userID", "userId", "user_id")
				name := cleanCardText(strField(prop, "content", "userName", "name"))
				if name == "" && uid != "" && p.users != nil {
					name = cleanCardText(p.users[uid])
				}
				if name != "" {
					runs = append(runs, im.CardRun{Text: name, MentionID: uid})
				}
			case "text_tag":
				if tg := parseCardTag(m); tg.Text != "" {
					runs = append(runs, im.CardRun{Text: tg.Text, TagColor: cmp.Or(tg.Color, "blue")})
				}
			case "hr":
				flush()
				p.count++
				out = append(out, im.CardBlock{Kind: "hr"})
			case "list":
				ordered := strings.EqualFold(strField(prop, "orderType", "type"), "ol") || boolField(prop, "ordered")
				for i, li := range sliceField(prop, "items") {
					lm, ok := li.(map[string]any)
					if !ok {
						continue
					}
					if len(runs) > 0 && !runs[len(runs)-1].Newline {
						runs = append(runs, im.CardRun{Newline: true})
					}
					prefix := "• "
					if ordered {
						prefix = fmt.Sprintf("%d. ", i+1)
					}
					runs = append(runs, im.CardRun{Text: prefix})
					walkInline(sliceField(nodeProps(lm), "elements"), d+1)
				}
			case "heading":
				flush()
				var hRuns []im.CardRun
				prev := runs
				runs = nil
				walkInline(sliceField(prop, "elements"), d+1)
				for i := range runs {
					runs[i].Bold = true
				}
				hRuns = trimCardRuns(runs)
				runs = prev
				if len(hRuns) > 0 {
					p.count++
					out = append(out, im.CardBlock{Kind: "text", Align: align, Runs: hRuns})
				}
			case "code_block":
				flush()
				code := strField(prop, "content", "code")
				if code == "" {
					var sb strings.Builder
					for _, sub := range sliceField(prop, "elements") {
						sb.WriteString(extractPlainText(sub))
					}
					code = sb.String()
				}
				if strings.TrimSpace(code) != "" {
					p.count++
					out = append(out, im.CardBlock{Kind: "code", Code: strings.TrimSuffix(code, "\n"), Lang: strField(prop, "language", "lang")})
				}
			case "blockquote", "quote":
				flush()
				qBlocks := p.parseInlineContainer(sliceField(prop, "elements"), align, d+1)
				for i := range qBlocks {
					if qBlocks[i].Kind == "text" {
						qBlocks[i].Kind = "callout"
						qBlocks[i].Color = "grey"
					}
				}
				out = append(out, qBlocks...)
			case "img":
				flush()
				out = append(out, p.parseElement(m, d+1)...)
			case "button":
				p.parseElement(m, d+1)
			default:
				if sub := sliceField(prop, "elements"); len(sub) > 0 {
					walkInline(sub, d+1)
				} else if content := strField(prop, "content"); content != "" {
					runs = append(runs, buildPlainTextRun(prop, content))
				}
			}
		}
	}

	walkInline(els, depth)
	flush()
	return out
}

func (p *jsonCardParser) parseTable(prop map[string]any, depth int) (im.CardBlock, bool) {
	colsRaw := sliceField(prop, "columns")
	if len(colsRaw) == 0 {
		return im.CardBlock{}, false
	}
	type colSpec struct {
		name     string
		title    string
		dataType string
	}
	var cols []colSpec
	for _, cItem := range colsRaw {
		if len(cols) >= maxCardTableCols {
			break
		}
		cm, ok := cItem.(map[string]any)
		if !ok {
			continue
		}
		name := strField(cm, "name")
		title := cleanCardText(cmp.Or(strField(cm, "displayName", "display_name"), name))
		if name == "" {
			continue
		}
		cols = append(cols, colSpec{
			name:     name,
			title:    title,
			dataType: strings.ToLower(strField(cm, "dataType", "data_type")),
		})
	}
	if len(cols) == 0 {
		return im.CardBlock{}, false
	}

	headers := make([]string, len(cols))
	for i, c := range cols {
		headers[i] = c.title
	}

	var rows [][]im.CardCell
	for _, rItem := range sliceField(prop, "rows") {
		if len(rows) >= maxCardTableRows {
			break
		}
		rm, ok := rItem.(map[string]any)
		if !ok {
			continue
		}
		row := make([]im.CardCell, len(cols))
		for i, c := range cols {
			row[i] = p.parseTableCell(rm[c.name], c.dataType, depth+1)
		}
		rows = append(rows, row)
	}
	return im.CardBlock{Kind: "table", Headers: headers, Rows: rows}, true
}

func (p *jsonCardParser) parseTableCell(raw any, dataType string, depth int) im.CardCell {
	if raw == nil {
		return im.CardCell{}
	}
	if m, ok := raw.(map[string]any); ok {
		if inner, hasData := m["data"]; hasData {
			raw = inner
		}
	}
	switch v := raw.(type) {
	case []any:
		var tags []im.CardTag
		for _, item := range v {
			if tg := parseCardTag(item); tg.Text != "" {
				tags = append(tags, tg)
			}
		}
		if len(tags) > 0 {
			return im.CardCell{Tags: tags}
		}
	case map[string]any:
		blocks := p.parseElement(v, depth+1)
		var runs []im.CardRun
		for i, b := range blocks {
			if i > 0 && len(runs) > 0 {
				runs = append(runs, im.CardRun{Newline: true})
			}
			runs = append(runs, b.Runs...)
		}
		if len(runs) > 0 {
			return im.CardCell{Runs: trimCardRuns(runs)}
		}
	case string:
		if dataType == "lark_md" || dataType == "markdown" {
			return im.CardCell{Runs: parseRawMarkdownRuns(v)}
		}
		if s := cleanCardText(v); s != "" {
			return im.CardCell{Runs: []im.CardRun{{Text: s}}}
		}
	case float64:
		if v == float64(int64(v)) {
			return im.CardCell{Runs: []im.CardRun{{Text: fmt.Sprintf("%d", int64(v))}}}
		}
		return im.CardCell{Runs: []im.CardRun{{Text: fmt.Sprintf("%g", v)}}}
	}
	return im.CardCell{}
}

func buildPlainTextRun(prop map[string]any, content string) im.CardRun {
	r := im.CardRun{Text: cleanCardText(content)}
	if ts, ok := prop["textStyle"].(map[string]any); ok {
		r.Color = strings.ToLower(strings.TrimSpace(strField(ts, "color")))
		if attrs, ok := ts["attributes"].([]any); ok {
			for _, a := range attrs {
				switch strings.ToLower(fmt.Sprint(a)) {
				case "bold":
					r.Bold = true
				case "italic":
					r.Italic = true
				case "strikethrough", "line_through":
					r.Strike = true
				case "code", "inline_code":
					r.InlineCode = true
				}
			}
		}
	}
	return r
}

func extractCardLinkURL(prop map[string]any) string {
	if uObj, ok := prop["url"].(map[string]any); ok {
		return safeHTTPURL(cmp.Or(
			strField(uObj, "pcURL", "pc_url"),
			strField(uObj, "url", "default_url"),
			strField(uObj, "iosURL", "androidURL"),
		))
	}
	return safeHTTPURL(strField(prop, "url", "href"))
}

func parseRawMarkdownRuns(raw string) []im.CardRun {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	var runs []im.CardRun
	for i, line := range lines {
		if i > 0 {
			runs = append(runs, im.CardRun{Newline: true})
		}
		if line == "" {
			continue
		}
		pos := 0
		for _, m := range cardMDTokenRe.FindAllStringSubmatchIndex(line, -1) {
			if m[0] > pos {
				if s := cleanCardText(line[pos:m[0]]); s != "" {
					runs = append(runs, im.CardRun{Text: s})
				}
			}
			tok := line[m[0]:m[1]]
			switch {
			case strings.HasPrefix(tok, "["):
				if mid := strings.Index(tok, "]("); mid > 1 {
					label := cleanCardText(tok[1:mid])
					href := safeHTTPURL(tok[mid+2 : len(tok)-1])
					runs = append(runs, im.CardRun{Text: cmp.Or(label, href), Href: href})
				}
			case strings.HasPrefix(tok, "**") && strings.HasSuffix(tok, "**"):
				if s := cleanCardText(tok[2 : len(tok)-2]); s != "" {
					runs = append(runs, im.CardRun{Text: s, Bold: true})
				}
			case strings.HasPrefix(tok, "~~") && strings.HasSuffix(tok, "~~"):
				if s := cleanCardText(tok[2 : len(tok)-2]); s != "" {
					runs = append(runs, im.CardRun{Text: s, Strike: true})
				}
			case strings.HasPrefix(tok, "`") && strings.HasSuffix(tok, "`"):
				if s := tok[1 : len(tok)-1]; s != "" {
					runs = append(runs, im.CardRun{Text: s, InlineCode: true})
				}
			case strings.HasPrefix(tok, "<font"):
				col := strings.ToLower(strings.TrimSpace(line[m[4]:m[5]]))
				txt := cleanCardText(line[m[6]:m[7]])
				if txt != "" {
					runs = append(runs, im.CardRun{Text: txt, Color: col})
				}
			case strings.HasPrefix(tok, "<at"):
				uid := line[m[8]:m[9]]
				name := cleanCardText(line[m[10]:m[11]])
				if name != "" && !strings.HasPrefix(name, "@") {
					name = "@" + name
				}
				if name != "" {
					runs = append(runs, im.CardRun{Text: name, MentionID: uid})
				}
			}
			pos = m[1]
		}
		if pos < len(line) {
			if s := cleanCardText(line[pos:]); s != "" {
				runs = append(runs, im.CardRun{Text: s})
			}
		}
	}
	return trimCardRuns(runs)
}

func trimCardRuns(runs []im.CardRun) []im.CardRun {
	start := 0
	for start < len(runs) && runs[start].Newline {
		start++
	}
	end := len(runs)
	for end > start && runs[end-1].Newline {
		end--
	}
	if start >= end {
		return nil
	}
	return runs[start:end]
}

// cleanCardText unescapes HTML entities such as &nbsp;, &amp;, &lt;, &gt;
// and converts non-breaking spaces to ordinary spaces so text wraps cleanly.
func cleanCardText(s string) string {
	if s == "" {
		return ""
	}
	if strings.ContainsRune(s, '&') {
		s = html.UnescapeString(s)
	}
	if strings.ContainsRune(s, '\u00a0') {
		s = strings.ReplaceAll(s, "\u00a0", " ")
	}
	return s
}
