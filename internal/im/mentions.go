package im

import (
	"errors"
	"regexp"
	"sort"
	"strings"
)

type Mention struct{ Name, UserID string }
type Span struct{ Text, UserID string }

// SplitMentions preserves the original text. Only explicit candidates selected
// in the composer may become mentions. Ambiguous candidates require a new selection.
func SplitMentions(text string, selected []Mention) ([]Span, error) {
	ids := make(map[string]string, len(selected))
	var names []string
	for _, m := range selected {
		if m.Name == "" || m.UserID == "" {
			return nil, errors.New("empty mention name or user ID")
		}
		if id, ok := ids[m.Name]; ok {
			if id != m.UserID {
				return nil, errors.New("ambiguous mention name")
			}
			continue
		}
		ids[m.Name] = m.UserID
		names = append(names, m.Name)
	}
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	var result []Span
	start := 0
	for pos := 0; pos < len(text); {
		i := strings.IndexByte(text[pos:], '@')
		if i < 0 {
			break
		}
		at := pos + i
		pos = at + 1
		for _, name := range names {
			if !strings.HasPrefix(text[pos:], name) {
				continue
			}
			if at > start {
				result = append(result, Span{Text: text[start:at]})
			}
			pos += len(name)
			result = append(result, Span{Text: text[at:pos], UserID: ids[name]})
			start = pos
			break
		}
	}
	if start < len(text) {
		result = append(result, Span{Text: text[start:]})
	}
	return result, nil
}

// MentionText decodes complete Feishu mentions without interpreting other markup.
// A matched label may already contain its leading @.
func MentionText(s string) string {
	if !strings.Contains(s, "<at ") {
		return s
	}
	if !strings.Contains(s, "```") {
		return mentionTag.ReplaceAllString(s, "@${1}")
	}
	blocks := strings.Split(s, "```")
	for i := 0; i < len(blocks); i += 2 {
		blocks[i] = mentionTag.ReplaceAllString(blocks[i], "@${1}")
	}
	return strings.Join(blocks, "```")
}

var mentionTag = regexp.MustCompile(`<at +user_id *= *(?:"[a-zA-Z0-9_-]+"|'[a-zA-Z0-9_-]+') *> *@?([^@<>\r\n][^<>\r\n]*)</at>`)
