package protocol

import (
	"cmp"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

// Keep the plain summary searchable and retain the ranges of structured
// elements for the native renderer. A malformed element falls back to text.
func displayBody(kind int, raw []byte) (string, []im.Fragment) {
	var rich *pb.Rich
	title, fallback := "", ""
	switch kind {
	case im.SystemMessage:
		return decodeSystemMessage(raw)
	case im.CardMessage:
		var card pb.Card
		if proto.Unmarshal(raw, &card) != nil {
			return "[卡片]", nil
		}
		title = strings.TrimSpace(cmp.Or(card.Header.GetMainTitle(), card.Header.GetTitle()))
		rich, fallback = card.Rich, strings.TrimSpace(card.Summary)
	case 2:
		var post pb.Post
		if proto.Unmarshal(raw, &post) == nil {
			rich = post.Rich
			if rich == nil {
				rich = post.Markdown
			}
			title = strings.TrimSpace(post.Title)
		}
	case 4:
		var text pb.Text
		if proto.Unmarshal(raw, &text) == nil {
			var runs []im.Fragment
			docTitles := decodeDocEntities(kind, raw)
			body := textRunsWithDocs(&text, &runs, docTitles)
			return im.DisplayContent(kind, cmp.Or(body, "[文本]"), runs, "")
		}
	}
	var marks []im.Fragment
	docTitles := decodeDocEntities(kind, raw)
	body := cmp.Or(flattenRunsWithDocs(rich, &marks, docTitles), fallback)
	if kind == im.CardMessage {
		if body == "" || title == body && len(marks) == 0 {
			if title == "" {
				return "[卡片]", nil
			}
			return title, []im.Fragment{{Heading: true, End: len(title)}}
		}
		if title == body {
			title = ""
		}
	} else if body == "" {
		return im.DisplayContent(kind, summary(kind, raw), nil, "")
	}
	if title != "" {
		for i := range marks {
			marks[i].Start += len(title) + 1
			marks[i].End += len(title) + 1
		}
		if kind == im.CardMessage || kind == 2 {
			marks = append([]im.Fragment{{Heading: true, End: len(title)}}, marks...)
		}
		body = title + "\n" + body
	}
	for i := range marks {
		marks[i].End = min(marks[i].End, len(body))
	}
	return im.DisplayContent(kind, body, marks, fallback)
}

// Plain text often carries only a placeholder for emotion elements.
func formatJSONCardDisplay(title, body string) (string, []im.Fragment) {
	if title != "" && body != "" && title != body {
		return title + "\n" + body, []im.Fragment{{Heading: true, Start: 0, End: len(title)}}
	}
	if title != "" {
		return title, []im.Fragment{{Heading: true, Start: 0, End: len(title)}}
	}
	if body != "" {
		return body, nil
	}
	return "[卡片]", nil
}

func textContent(t *pb.Text) string { return textRunsWithDocs(t, nil, nil) }
func textRuns(t *pb.Text, runs *[]im.Fragment) string {
	return textRunsWithDocs(t, runs, nil)
}
func textRunsWithDocs(t *pb.Text, runs *[]im.Fragment, docTitles map[string]string) string {
	for _, node := range t.Rich.GetElements().GetNodes() {
		tag := node.GetTag()
		if tag == 5 || tag == 6 || tag == 10 || tag == 22 || tag == 31 || tag == 36 || tag == 37 {
			if s := flattenRunsWithDocs(t.Rich, runs, docTitles); s != "" {
				return s
			}
			break
		}
	}
	if t.Text != "" {
		return im.MentionText(t.Text)
	}
	return flattenRunsWithDocs(t.Rich, nil, docTitles)
}
