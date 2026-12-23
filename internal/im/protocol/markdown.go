package protocol

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

const (
	postMessageType = 2
	tagText         = 1
	tagImg          = 2
	tagPara         = 3
	tagAt           = 5
	tagLink         = 6
	tagDocs         = 22
	tagUL           = 26
	tagOL           = 27
	tagLI           = 28
	tagQuote        = 29
	tagCodeBlock    = 31
	tagCodeBlockV2  = 37
)

var (
	mdFenceRe   = regexp.MustCompile("^```\\s*([\\w+#.-]*)\\s*$")
	mdHeadingRe = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	mdQuoteRe   = regexp.MustCompile(`^>\s?(.*)$`)
	mdULRe      = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	mdOLRe      = regexp.MustCompile(`^\s*(\d{1,9})[.)]\s+(.*)$`)
	mdLinkRe    = regexp.MustCompile(`^\[([^\]\n]+)\]\((https?://[^\s)]+)\)$`)
	mdInlineRe  = regexp.MustCompile("(`[^`\\n]+`|\\*\\*[^\\n]+?\\*\\*|~~[^~\\n]+?~~|\\*[^*\\n]+?\\*|\\[[^\\]\\n]+\\]\\(https?://[^\\s)]+\\)|https?://[^\\s<>\"'\u3000-\u303f\uff00-\uffef\u4e00-\u9fff]+)")
)

// CodeBlockV2Property.Language values (official Feishu tag=37).
var codeV2Langs = map[string]int32{
	"text": 0, "plaintext": 0, "plain_text": 0, "txt": 0,
	"bash": 6, "zsh": 6,
	"cs": 7, "csharp": 7, "c#": 7,
	"cpp": 8, "c++": 8, "cc": 8,
	"c": 9, "cmake": 10, "css": 12,
	"dart": 15, "diff": 17, "dockerfile": 19, "docker": 19,
	"go": 23, "golang": 23, "graphql": 24, "groovy": 25,
	"html": 26, "http": 28, "haskell": 29,
	"json": 30, "java": 31, "js": 32, "javascript": 32,
	"kotlin": 34, "kt": 34, "latex": 35, "lua": 37,
	"makefile": 39, "make": 39, "markdown": 40, "md": 40,
	"nginx": 41, "objc": 42, "objective-c": 42,
	"php": 44, "perl": 45, "powershell": 46, "ps1": 46, "pwsh": 46,
	"properties": 48, "proto": 49, "protobuf": 49,
	"py": 50, "python": 50, "r": 51, "ruby": 52, "rb": 52,
	"rust": 53, "rs": 53, "scss": 55, "sql": 56, "scala": 57,
	"shell": 59, "sh": 59, "swift": 61, "toml": 62, "thrift": 63,
	"ts": 64, "typescript": 64, "xml": 67, "yaml": 68, "yml": 68,
}

var codeV2LangNames = map[int32]string{
	0:  "Plain Text",
	6:  "Bash",
	7:  "C#",
	8:  "C++",
	9:  "C",
	10: "CMake",
	12: "CSS",
	15: "Dart",
	17: "Diff",
	19: "Dockerfile",
	23: "Go",
	24: "GraphQL",
	25: "Groovy",
	26: "HTML",
	28: "HTTP",
	30: "JSON",
	31: "Java",
	32: "JavaScript",
	34: "Kotlin",
	37: "Lua",
	39: "Makefile",
	40: "Markdown",
	41: "Nginx",
	42: "Objective-C",
	44: "PHP",
	45: "Perl",
	46: "PowerShell",
	49: "Protobuf",
	50: "Python",
	52: "Ruby",
	53: "Rust",
	55: "SCSS",
	56: "SQL",
	57: "Scala",
	59: "Shell",
	61: "Swift",
	62: "TOML",
	64: "TypeScript",
	67: "XML",
	68: "YAML",
}

// Legacy CodeBlockProperty.Language names (tag=31).
var codeLangNames = map[int32]string{
	0:  "JavaScript",
	2:  "Bash",
	3:  "C#",
	4:  "C++",
	6:  "HTML",
	7:  "XML",
	8:  "HTTP",
	9:  "JSON",
	10: "Java",
	11: "Makefile",
	12: "Markdown",
	13: "Nginx",
	14: "Objective-C",
	15: "PHP",
	16: "Perl",
	17: "Python",
	18: "Ruby",
	19: "SQL",
	20: "Shell",
	21: "Go",
	22: "SCSS",
	23: "Lua",
	25: "Kotlin",
	31: "Rust",
	33: "Swift",
	36: "YAML",
}

func codeBlockV2TextAndLang(prop []byte) (string, string) {
	b := prop
	var langID int32 = -1
	var lines []string
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return strings.Join(lines, "\n"), codeV2LangNames[langID]
			}
			langID = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			lb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return strings.Join(lines, "\n"), codeV2LangNames[langID]
			}
			b = b[m:]
			var line strings.Builder
			for len(lb) > 0 {
				ln, lt, lsz := protowire.ConsumeTag(lb)
				if lsz < 0 {
					break
				}
				lb = lb[lsz:]
				if ln == 1 && lt == protowire.BytesType {
					cb, cm := protowire.ConsumeBytes(lb)
					if cm < 0 {
						break
					}
					lb = lb[cm:]
					for len(cb) > 0 {
						cn, ct, csz := protowire.ConsumeTag(cb)
						if csz < 0 {
							break
						}
						cb = cb[csz:]
						if cn == 1 && ct == protowire.BytesType {
							s, sm := protowire.ConsumeString(cb)
							if sm < 0 {
								break
							}
							line.WriteString(s)
							cb = cb[sm:]
						} else {
							sm := protowire.ConsumeFieldValue(cn, ct, cb)
							if sm < 0 {
								break
							}
							cb = cb[sm:]
						}
					}
				} else {
					cm := protowire.ConsumeFieldValue(ln, lt, lb)
					if cm < 0 {
						break
					}
					lb = lb[cm:]
				}
			}
			lines = append(lines, line.String())
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return strings.Join(lines, "\n"), codeV2LangNames[langID]
			}
			b = b[m:]
		}
	}
	lang := ""
	if langID > 0 {
		lang = codeV2LangNames[langID]
	}
	return strings.Join(lines, "\n"), lang
}

func encodeCodeBlockV2(langName string, codeLines []string) []byte {
	lang, ok := codeV2Langs[strings.ToLower(strings.TrimSpace(langName))]
	if !ok {
		lang = 0 // PLAIN_TEXT
	}
	lines := dedentCodeLines(codeLines)
	if len(lines) == 0 {
		lines = []string{""}
	}
	var prop []byte
	prop = protowire.AppendTag(prop, 1, protowire.VarintType)
	prop = protowire.AppendVarint(prop, uint64(lang))
	for _, line := range lines {
		var content []byte
		content = protowire.AppendTag(content, 1, protowire.BytesType)
		content = protowire.AppendString(content, line)
		content = protowire.AppendTag(content, 2, protowire.VarintType)
		content = protowire.AppendVarint(content, 0) // ContentType.TEXT

		var lineMsg []byte
		lineMsg = protowire.AppendTag(lineMsg, 1, protowire.BytesType)
		lineMsg = protowire.AppendBytes(lineMsg, content)

		prop = protowire.AppendTag(prop, 2, protowire.BytesType)
		prop = protowire.AppendBytes(prop, lineMsg)
	}
	prop = protowire.AppendTag(prop, 4, protowire.VarintType)
	prop = protowire.AppendVarint(prop, 1) // wordWrap = true
	return prop
}

func dedentCodeLines(lines []string) []string {
	minIndent := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := 0
		for n < len(l) && (l[n] == ' ' || l[n] == '\t') {
			n++
		}
		if minIndent < 0 || n < minIndent {
			minIndent = n
		}
	}
	if minIndent <= 0 {
		return lines
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if len(l) >= minIndent {
			out[i] = l[minIndent:]
		} else {
			out[i] = strings.TrimLeft(l, " \t")
		}
	}
	return out
}

func codeBlockLang(prop []byte) string {
	b := prop
	var id int32 = -1
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ""
			}
			id = int32(v)
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return ""
		}
		b = b[m:]
	}
	if id >= 0 {
		return codeLangNames[id]
	}
	return ""
}

func elementStyles(v *pb.Element) (bold, italic, strike, inlineCode bool) {
	if v == nil {
		return
	}
	if v.Tag == 44 || v.Tag == 45 {
		inlineCode = true
	}
	raw := v.ProtoReflect().GetUnknown()
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if num == 2 && typ == protowire.BytesType {
			entry, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			var k, val string
			for len(entry) > 0 {
				en, et, enLen := protowire.ConsumeTag(entry)
				if enLen < 0 {
					break
				}
				entry = entry[enLen:]
				if et == protowire.BytesType && (en == 1 || en == 2) {
					s, sm := protowire.ConsumeString(entry)
					if sm < 0 {
						break
					}
					if en == 1 {
						k = strings.ToLower(strings.TrimSpace(s))
					} else {
						val = strings.ToLower(strings.TrimSpace(s))
					}
					entry = entry[sm:]
				} else {
					sm := protowire.ConsumeFieldValue(en, et, entry)
					if sm < 0 {
						break
					}
					entry = entry[sm:]
				}
			}
			switch k {
			case "fontweight":
				if val == "bold" || val == "700" || val == "600" {
					bold = true
				}
			case "fontstyle":
				if val == "italic" {
					italic = true
				}
			case "textdecoration":
				if strings.Contains(val, "line-through") {
					strike = true
				}
			case "fontfamily":
				if strings.Contains(val, "mono") || strings.Contains(val, "code") {
					inlineCode = true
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
	return
}

func isMarkdownRule(s string) bool {
	var ch byte
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' {
			continue
		}
		if c != '-' && c != '*' && c != '_' {
			return false
		}
		if ch == 0 {
			ch = c
		} else if c != ch {
			return false
		}
		n++
	}
	return n >= 3
}

// HasMarkdownFence reports whether text contains a fenced code block (``` ... ```).
func HasMarkdownFence(text string) bool {
	if !strings.Contains(text, "```") {
		return false
	}
	fences := 0
	for _, line := range strings.Split(text, "\n") {
		if mdFenceRe.MatchString(strings.TrimSpace(line)) {
			fences++
			if fences >= 2 {
				return true
			}
		}
	}
	return false
}

// HasUnclosedFence reports whether text ends inside an unclosed ``` code fence.
func HasUnclosedFence(text string) bool {
	if !strings.Contains(text, "```") {
		return false
	}
	fences := 0
	for _, line := range strings.Split(text, "\n") {
		if mdFenceRe.MatchString(strings.TrimSpace(line)) {
			fences++
		}
	}
	return fences%2 == 1
}

// PreviewMarkdown encodes Markdown through the same Post/RichText pipeline used
// on send, returning the exact display text and fragments for optimistic echo
// and live composer preview.
func PreviewMarkdown(title, text string) (string, []im.Fragment) {
	return PreviewDraft(Draft{Title: title, Text: text, Markdown: true})
}

// PreviewDraft encodes a rich or mixed image+text draft through the exact same
// Post/RichText pipeline used on send.
func PreviewDraft(d Draft) (string, []im.Fragment) {
	richBytes, _, err := encodeMarkdownRich(d)
	if err != nil {
		title := strings.TrimSpace(d.Title)
		if title != "" {
			return title, []im.Fragment{{Heading: true, End: len(title)}}
		}
		return strings.TrimSpace(d.Text), nil
	}
	var rich pb.Rich
	if proto.Unmarshal(richBytes, &rich) != nil {
		return strings.TrimSpace(d.Text), nil
	}
	postBytes, err := proto.Marshal(&pb.Post{Title: strings.TrimSpace(d.Title), Rich: &rich})
	if err != nil {
		return strings.TrimSpace(d.Text), nil
	}
	return displayBody(postMessageType, postBytes)
}

type mdStyle struct{ name, value string }

var (
	styleBold       = mdStyle{"fontWeight", "bold"}
	styleItalic     = mdStyle{"fontStyle", "italic"}
	styleStrike     = mdStyle{"textDecoration", "line-through"}
	styleInlineCode = mdStyle{"fontFamily", "monospace"}
)

type mdElement struct {
	id       string
	tag      int32
	styles   []mdStyle
	prop     []byte
	children []string
}

type mdBuilder struct {
	seq       int
	elements  []mdElement
	atIDs     []string
	imageIDs  []string
	anchorIDs []string
	inner     strings.Builder
	mentions  []im.Mention
	notify    []int64
	seenUID   map[int64]bool
}

func (b *mdBuilder) addNode(tag int32, prop []byte, children []string, styles []mdStyle) string {
	b.seq++
	id := strconv.Itoa(b.seq)
	b.elements = append(b.elements, mdElement{
		id: id, tag: tag, styles: append([]mdStyle(nil), styles...), prop: prop, children: children,
	})
	return id
}

func (b *mdBuilder) addText(s string, styles []mdStyle) string {
	b.inner.WriteString(s)
	var prop []byte
	prop = protowire.AppendTag(prop, 1, protowire.BytesType)
	prop = protowire.AppendString(prop, s)
	return b.addNode(tagText, prop, nil, styles)
}

func (b *mdBuilder) addAt(userID, label string) (string, error) {
	b.inner.WriteString(label)
	var prop []byte
	prop = protowire.AppendTag(prop, 1, protowire.BytesType)
	prop = protowire.AppendString(prop, userID)
	prop = protowire.AppendTag(prop, 2, protowire.BytesType)
	prop = protowire.AppendString(prop, label)
	id := b.addNode(tagAt, prop, nil, nil)
	b.atIDs = append(b.atIDs, id)
	if userID != "all" {
		uid, err := strconv.ParseInt(userID, 10, 64)
		if err != nil || uid < 1 {
			return "", errors.New("invalid mention ID")
		}
		if !b.seenUID[uid] {
			b.seenUID[uid] = true
			b.notify = append(b.notify, uid)
		}
	}
	return id, nil
}

func (b *mdBuilder) addLink(href, label string, custom bool, styles []mdStyle) string {
	b.inner.WriteString(label)
	var prop []byte
	prop = protowire.AppendTag(prop, 1, protowire.BytesType)
	prop = protowire.AppendString(prop, href)
	prop = protowire.AppendTag(prop, 2, protowire.BytesType)
	prop = protowire.AppendString(prop, label)
	prop = protowire.AppendTag(prop, 3, protowire.BytesType)
	prop = protowire.AppendString(prop, label)
	if custom {
		prop = protowire.AppendTag(prop, 9, protowire.VarintType)
		prop = protowire.AppendVarint(prop, 1)
		prop = protowire.AppendTag(prop, 10, protowire.VarintType)
		prop = protowire.AppendVarint(prop, 3) // CUSTOM_EDIT
	}
	id := b.addNode(tagLink, prop, nil, styles)
	b.anchorIDs = append(b.anchorIDs, id)
	return id
}

func (b *mdBuilder) endBlock() {
	s := b.inner.String()
	if len(s) > 0 && s[len(s)-1] != '\n' {
		b.inner.WriteByte('\n')
	}
}

func trimURLTail(u string) string {
	for len(u) > 0 {
		c := u[len(u)-1]
		if strings.IndexByte(".,;:!?'\"", c) >= 0 {
			u = u[:len(u)-1]
			continue
		}
		if c == ')' && strings.Count(u, ")") > strings.Count(u, "(") {
			u = u[:len(u)-1]
			continue
		}
		if c == ']' && strings.Count(u, "]") > strings.Count(u, "[") {
			u = u[:len(u)-1]
			continue
		}
		break
	}
	return u
}

func (b *mdBuilder) addInline(line string, base []mdStyle) ([]string, error) {
	var ids []string
	addPlain := func(s string, styles []mdStyle) error {
		if s == "" {
			return nil
		}
		spans, err := im.SplitMentions(s, b.mentions)
		if err != nil {
			return err
		}
		for _, sp := range spans {
			if sp.UserID != "" {
				id, err := b.addAt(sp.UserID, sp.Text)
				if err != nil {
					return err
				}
				ids = append(ids, id)
			} else if sp.Text != "" {
				ids = append(ids, b.addText(sp.Text, styles))
			}
		}
		return nil
	}

	pos := 0
	for _, loc := range mdInlineRe.FindAllStringIndex(line, -1) {
		if loc[0] > pos {
			if err := addPlain(line[pos:loc[0]], base); err != nil {
				return nil, err
			}
		}
		tok := line[loc[0]:loc[1]]
		switch {
		case strings.HasPrefix(tok, "`") && strings.HasSuffix(tok, "`") && len(tok) > 2:
			if err := addPlain(tok[1:len(tok)-1], append(append([]mdStyle(nil), base...), styleInlineCode)); err != nil {
				return nil, err
			}
		case strings.HasPrefix(tok, "~~") && strings.HasSuffix(tok, "~~") && len(tok) > 4:
			inner := tok[2 : len(tok)-2]
			if strings.TrimSpace(inner) == inner {
				sub, err := b.addInline(inner, append(append([]mdStyle(nil), base...), styleStrike))
				if err != nil {
					return nil, err
				}
				ids = append(ids, sub...)
			} else if err := addPlain(tok, base); err != nil {
				return nil, err
			}
		case strings.HasPrefix(tok, "**") && strings.HasSuffix(tok, "**") && len(tok) > 4:
			inner := tok[2 : len(tok)-2]
			if strings.TrimSpace(inner) == inner {
				sub, err := b.addInline(inner, append(append([]mdStyle(nil), base...), styleBold))
				if err != nil {
					return nil, err
				}
				ids = append(ids, sub...)
			} else if err := addPlain(tok, base); err != nil {
				return nil, err
			}
		case strings.HasPrefix(tok, "*") && strings.HasSuffix(tok, "*") && len(tok) > 2:
			inner := tok[1 : len(tok)-1]
			if strings.TrimSpace(inner) == inner {
				sub, err := b.addInline(inner, append(append([]mdStyle(nil), base...), styleItalic))
				if err != nil {
					return nil, err
				}
				ids = append(ids, sub...)
			} else if err := addPlain(tok, base); err != nil {
				return nil, err
			}
		case strings.HasPrefix(tok, "["):
			if m := mdLinkRe.FindStringSubmatch(tok); m != nil {
				ids = append(ids, b.addLink(m[2], m[1], true, base))
			} else if err := addPlain(tok, base); err != nil {
				return nil, err
			}
		default:
			u := trimURLTail(tok)
			if u != "" {
				ids = append(ids, b.addLink(u, u, false, base))
			}
			if tail := tok[len(u):]; tail != "" {
				if err := addPlain(tail, base); err != nil {
					return nil, err
				}
			}
		}
		pos = loc[1]
	}
	if pos < len(line) {
		if err := addPlain(line[pos:], base); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func (b *mdBuilder) addPlainLine(line string) ([]string, error) {
	spans, err := im.SplitMentions(line, b.mentions)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, sp := range spans {
		if sp.UserID != "" {
			id, err := b.addAt(sp.UserID, sp.Text)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		} else if sp.Text != "" {
			ids = append(ids, b.addText(sp.Text, nil))
		}
	}
	return ids, nil
}

func encodeMarkdownRich(d Draft) ([]byte, []int64, error) {
	b := &mdBuilder{mentions: d.Mentions, seenUID: map[int64]bool{}}
	lines := strings.Split(strings.ReplaceAll(d.Text, "\r\n", "\n"), "\n")
	var blocks []string

	if !d.Markdown && len(d.Images) > 0 {
		if strings.TrimSpace(d.Text) != "" {
			for _, raw := range lines {
				if raw == "" {
					blocks = append(blocks, b.addNode(tagPara, nil, []string{b.addText("", nil)}, nil))
					b.endBlock()
					continue
				}
				children, err := b.addPlainLine(raw)
				if err != nil {
					return nil, nil, err
				}
				if len(children) > 0 {
					blocks = append(blocks, b.addNode(tagPara, nil, children, nil))
					b.endBlock()
				}
			}
		}
	} else {
		for i := 0; i < len(lines); {
		raw := lines[i]
		trimmed := strings.TrimSpace(raw)
		if m := mdFenceRe.FindStringSubmatch(trimmed); m != nil {
			var body []string
			i++
			for i < len(lines) && !mdFenceRe.MatchString(strings.TrimSpace(lines[i])) {
				body = append(body, lines[i])
				i++
			}
			if i < len(lines) {
				i++
			}
			clean := dedentCodeLines(body)
			code := strings.Join(clean, "\n")
			b.inner.WriteString(code)
			prop := encodeCodeBlockV2(m[1], clean)
			blocks = append(blocks, b.addNode(tagCodeBlockV2, prop, nil, nil))
			b.endBlock()
			continue
		}
		if trimmed == "" || isMarkdownRule(trimmed) {
			i++
			continue
		}
		if m := mdHeadingRe.FindStringSubmatch(trimmed); m != nil {
			children, err := b.addInline(m[1], []mdStyle{styleBold})
			if err != nil {
				return nil, nil, err
			}
			blocks = append(blocks, b.addNode(tagPara, nil, children, nil))
			b.endBlock()
			i++
			continue
		}
		if mdQuoteRe.MatchString(trimmed) {
			var paras []string
			for i < len(lines) {
				m := mdQuoteRe.FindStringSubmatch(strings.TrimSpace(lines[i]))
				if m == nil {
					break
				}
				if strings.TrimSpace(m[1]) != "" {
					children, err := b.addInline(m[1], nil)
					if err != nil {
						return nil, nil, err
					}
					paras = append(paras, b.addNode(tagPara, nil, children, nil))
					b.endBlock()
				}
				i++
			}
			if len(paras) > 0 {
				blocks = append(blocks, b.addNode(tagQuote, nil, paras, nil))
			}
			continue
		}
		if ul, ol := mdULRe.FindStringSubmatch(raw), mdOLRe.FindStringSubmatch(raw); ul != nil || ol != nil {
			isOL := ol != nil
			start := int32(1)
			if isOL {
				if n, err := strconv.Atoi(ol[1]); err == nil && n > 0 {
					start = int32(n)
				}
			}
			var items []string
			for i < len(lines) {
				var content string
				if isOL {
					m := mdOLRe.FindStringSubmatch(lines[i])
					if m == nil {
						break
					}
					content = m[2]
				} else {
					m := mdULRe.FindStringSubmatch(lines[i])
					if m == nil {
						break
					}
					content = m[1]
				}
				children, err := b.addInline(content, nil)
				if err != nil {
					return nil, nil, err
				}
				items = append(items, b.addNode(tagLI, nil, children, nil))
				b.endBlock()
				i++
			}
			var prop []byte
			prop = protowire.AppendTag(prop, 1, protowire.VarintType)
			prop = protowire.AppendVarint(prop, 0)
			if isOL {
				prop = protowire.AppendTag(prop, 2, protowire.VarintType)
				prop = protowire.AppendVarint(prop, uint64(start))
				blocks = append(blocks, b.addNode(tagOL, prop, items, nil))
			} else {
				blocks = append(blocks, b.addNode(tagUL, prop, items, nil))
			}
			continue
		}
		children, err := b.addInline(trimmed, nil)
		if err != nil {
			return nil, nil, err
		}
		i++
		for i < len(lines) {
			nxt := lines[i]
			s := strings.TrimSpace(nxt)
			if s == "" || mdFenceRe.MatchString(s) || mdHeadingRe.MatchString(s) || mdQuoteRe.MatchString(s) || mdULRe.MatchString(nxt) || mdOLRe.MatchString(nxt) || isMarkdownRule(s) {
				break
			}
			children = append(children, b.addText("\n", nil))
			more, err := b.addInline(s, nil)
			if err != nil {
				return nil, nil, err
			}
			children = append(children, more...)
			i++
		}
		blocks = append(blocks, b.addNode(tagPara, nil, children, nil))
		b.endBlock()
	}
	}

	for _, img := range d.Images {
		if strings.TrimSpace(img.Key) == "" {
			return nil, nil, errors.New("empty image key")
		}
		var prop []byte
		prop = protowire.AppendTag(prop, 2, protowire.BytesType)
		prop = protowire.AppendString(prop, img.Key)
		prop = protowire.AppendTag(prop, 4, protowire.BytesType)
		prop = protowire.AppendString(prop, img.Key)
		if img.Width > 0 {
			prop = protowire.AppendTag(prop, 7, protowire.VarintType)
			prop = protowire.AppendVarint(prop, uint64(img.Width))
		}
		if img.Height > 0 {
			prop = protowire.AppendTag(prop, 8, protowire.VarintType)
			prop = protowire.AppendVarint(prop, uint64(img.Height))
		}
		prop = protowire.AppendTag(prop, 12, protowire.VarintType)
		prop = protowire.AppendVarint(prop, 1) // imgCanPreview = true
		if img.Size > 0 {
			prop = protowire.AppendTag(prop, 21, protowire.VarintType)
			prop = protowire.AppendVarint(prop, uint64(img.Size))
		}
		imgID := b.addNode(tagImg, prop, nil, nil)
		b.imageIDs = append(b.imageIDs, imgID)
		blocks = append(blocks, b.addNode(tagPara, nil, []string{imgID}, nil))
		b.inner.WriteString("[图片]")
		b.endBlock()
	}

	if len(blocks) == 0 {
		return nil, nil, errors.New("empty message")
	}
	rootID := b.addNode(tagDocs, nil, blocks, nil)
	inner := strings.TrimSpace(b.inner.String())
	if inner == "" {
		inner = " "
	}

	// Build RichTextElements: dictionary(1), styleRefs(2), styles(3)
	styleIdx := map[mdStyle]int32{}
	var styleList []mdStyle
	styleRefs := map[string][]int32{}
	var elemsBytes []byte
	for _, el := range b.elements {
		var eb []byte
		eb = protowire.AppendTag(eb, 1, protowire.VarintType)
		eb = protowire.AppendVarint(eb, uint64(el.tag))
		for _, st := range el.styles {
			var kv []byte
			kv = protowire.AppendTag(kv, 1, protowire.BytesType)
			kv = protowire.AppendString(kv, st.name)
			kv = protowire.AppendTag(kv, 2, protowire.BytesType)
			kv = protowire.AppendString(kv, st.value)
			eb = protowire.AppendTag(eb, 2, protowire.BytesType)
			eb = protowire.AppendBytes(eb, kv)

			idx, ok := styleIdx[st]
			if !ok {
				idx = int32(len(styleList))
				styleIdx[st] = idx
				styleList = append(styleList, st)
			}
			styleRefs[st.name] = append(styleRefs[st.name], idx)
		}
		// Always emit property (even empty bytes) for container elements as required by Feishu gateway.
		eb = protowire.AppendTag(eb, 3, protowire.BytesType)
		eb = protowire.AppendBytes(eb, el.prop)
		for _, child := range el.children {
			eb = protowire.AppendTag(eb, 4, protowire.BytesType)
			eb = protowire.AppendString(eb, child)
		}

		var entry []byte
		entry = protowire.AppendTag(entry, 1, protowire.BytesType)
		entry = protowire.AppendString(entry, el.id)
		entry = protowire.AppendTag(entry, 2, protowire.BytesType)
		entry = protowire.AppendBytes(entry, eb)
		elemsBytes = protowire.AppendTag(elemsBytes, 1, protowire.BytesType)
		elemsBytes = protowire.AppendBytes(elemsBytes, entry)
	}
	for name, ids := range styleRefs {
		var refVal []byte
		for _, id := range ids {
			refVal = protowire.AppendTag(refVal, 1, protowire.VarintType)
			refVal = protowire.AppendVarint(refVal, uint64(id))
		}
		var entry []byte
		entry = protowire.AppendTag(entry, 1, protowire.BytesType)
		entry = protowire.AppendString(entry, name)
		entry = protowire.AppendTag(entry, 2, protowire.BytesType)
		entry = protowire.AppendBytes(entry, refVal)
		elemsBytes = protowire.AppendTag(elemsBytes, 2, protowire.BytesType)
		elemsBytes = protowire.AppendBytes(elemsBytes, entry)
	}
	for _, st := range styleList {
		var sb []byte
		sb = protowire.AppendTag(sb, 1, protowire.BytesType)
		sb = protowire.AppendString(sb, st.name)
		sb = protowire.AppendTag(sb, 2, protowire.BytesType)
		sb = protowire.AppendString(sb, st.value)
		elemsBytes = protowire.AppendTag(elemsBytes, 3, protowire.BytesType)
		elemsBytes = protowire.AppendBytes(elemsBytes, sb)
	}

	// Build RichText: elementIds(1), innerText(2), elements(3), imageIds(5), atIds(6), version(13)=2
	var richBytes []byte
	richBytes = protowire.AppendTag(richBytes, 1, protowire.BytesType)
	richBytes = protowire.AppendString(richBytes, rootID)
	richBytes = protowire.AppendTag(richBytes, 2, protowire.BytesType)
	richBytes = protowire.AppendString(richBytes, inner)
	richBytes = protowire.AppendTag(richBytes, 3, protowire.BytesType)
	richBytes = protowire.AppendBytes(richBytes, elemsBytes)
	for _, id := range b.imageIDs {
		richBytes = protowire.AppendTag(richBytes, 5, protowire.BytesType)
		richBytes = protowire.AppendString(richBytes, id)
	}
	for _, id := range b.atIDs {
		richBytes = protowire.AppendTag(richBytes, 6, protowire.BytesType)
		richBytes = protowire.AppendString(richBytes, id)
	}
	for _, id := range b.anchorIDs {
		richBytes = protowire.AppendTag(richBytes, 7, protowire.BytesType)
		richBytes = protowire.AppendString(richBytes, id)
	}
	richBytes = protowire.AppendTag(richBytes, 13, protowire.VarintType)
	richBytes = protowire.AppendVarint(richBytes, 2) // RichText version 2 enables CODE_BLOCK_V2 (tag=37)
	return richBytes, b.notify, nil
}

func (c *Client) postMarkdown(ctx context.Context, chat Chat, d Draft) (string, error) {
	richBytes, notifyUsers, err := encodeMarkdownRich(d)
	if err != nil {
		return "", err
	}
	var content []byte
	if title := strings.TrimSpace(d.Title); title != "" {
		content = protowire.AppendTag(content, 3, protowire.BytesType)
		content = protowire.AppendString(content, title)
	}
	content = protowire.AppendTag(content, 14, protowire.BytesType)
	content = protowire.AppendBytes(content, richBytes)

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, postMessageType)
	req = protowire.AppendTag(req, 2, protowire.BytesType)
	req = protowire.AppendBytes(req, content)
	req = protowire.AppendTag(req, 3, protowire.BytesType)
	req = protowire.AppendString(req, chat.ID)
	if d.Parent != "" {
		root := d.Root
		if root == "" {
			root = d.Parent
		}
		req = protowire.AppendTag(req, 4, protowire.BytesType)
		req = protowire.AppendString(req, root)
		req = protowire.AppendTag(req, 5, protowire.BytesType)
		req = protowire.AppendString(req, d.Parent)
		if d.InThread && !chat.Thread && chat.Type == im.Group {
			req = protowire.AppendTag(req, 12, protowire.VarintType)
			req = protowire.AppendVarint(req, 1)
			if d.SyncToChat {
				req = protowire.AppendTag(req, 17, protowire.VarintType)
				req = protowire.AppendVarint(req, 1)
			}
		}
	}
	req = protowire.AppendTag(req, 6, protowire.BytesType)
	req = protowire.AppendString(req, d.Key)
	req = protowire.AppendTag(req, 7, protowire.VarintType)
	req = protowire.AppendVarint(req, 1) // isNotified
	req = protowire.AppendTag(req, 9, protowire.VarintType)
	req = protowire.AppendVarint(req, 1) // version
	for _, uid := range notifyUsers {
		req = protowire.AppendTag(req, 14, protowire.VarintType)
		req = protowire.AppendVarint(req, uint64(uid))
	}

	raw, isAck, err := c.callRaw(ctx, PutMessage, req, true)
	if err != nil {
		return "", err
	}
	var resp pb.Receipt
	if err := decode.Unmarshal(raw, &resp); err != nil {
		return "", err
	}
	checkReq := &pb.Send{Chat: chat.ID, Cid: d.Key}
	m := resp.Message
	if !matchesReceipt(checkReq, m, c.user.ID) || (isAck && m.Cid != d.Key) {
		return "", ErrPacket
	}
	if m.Id == "-1" {
		return "", ErrSendRejected
	}
	if !validID(m.Id) {
		return "", ErrPacket
	}
	return m.Id, nil
}

// Keep proto import used cleanly even when only protowire is needed in helpers.
var _ = proto.Marshal
