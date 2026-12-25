package protocol

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
)

func message(v *pb.Message, chat Chat) (im.Message, error) {
	if v == nil {
		return im.Message{}, ErrPacket
	}
	id := cmp.Or(v.Chat, v.Channel, chat.ID)
	if chat.ID != "" && chat.ID != id {
		return im.Message{}, ErrPacket
	}
	m := im.Message{ID: v.Id, ChatID: id, ChatName: chat.Name, ChatType: cmp.Or(int(v.ChatType), chat.Type),
		From: v.Sender, SenderName: v.Sender, Direction: "in", Type: int(v.Kind), Created: v.Created, Updated: v.Updated,
		Position: int64(v.Position), Parent: v.Parent, Root: v.Root, ThreadID: v.Thread, ThreadReplies: int(v.ThreadReplyCount), ClientID: v.Cid}
	if v.Sender != "" && v.Sender == chat.SelfID {
		m.Direction = "out"
		m.SenderName = "我"
	}
	if v.Removed || v.Erased || v.Status == 2 {
		m = m.AsRemoved()
	} else if m.Type == im.TranscriptMessage {
		record := decodeTranscript(v.Body)
		m.Content, m.Record = record.Content, record.Record
	} else {
		m.Content, m.Fragments = displayBody(m.Type, v.Body)
		if m.Type == im.CardMessage {
			extra := decodeCardExtras(v.Body)
			m.Buttons = extra.buttons
			if extra.card != nil && (len(extra.card.Blocks) > 0 || extra.card.Title != "") {
				m.Card = extra.card
				if plain := extra.card.PlainText(); plain != "" {
					m.Content = plain
					if extra.card.Title != "" && strings.HasPrefix(plain, extra.card.Title) {
						m.Fragments = []im.Fragment{{Heading: true, Start: 0, End: len(extra.card.Title)}}
					} else {
						m.Fragments = nil
					}
				}
			} else if m.Content == "[卡片]" && (extra.title != "" || extra.body != "") {
				m.Content, m.Fragments = formatJSONCardDisplay(extra.title, extra.body)
			}
		}
		m.Attachment = attachment(m.Type, v.Body)
		switch m.Type {
		case im.ShareGroupMessage:
			text, card := decodeShareGroup(v.Body)
			m.Content, m.Share = text, card
		case im.ShareUserMessage:
			text, card := decodeShareUser(v.Body)
			m.Content, m.Share = text, card
		case im.LocationMessage:
			text, card := decodeLocation(v.Body)
			m.Content, m.Share = text, card
		case im.AudioMessage:
			if m.Attachment != nil {
				m.Content = formatVoiceSummary(m.Attachment.Duration, m.Attachment.Transcript)
			}
		}
	}
	// A thread-only reply has no chat position. Normalize the wire sentinel
	// before Validate, without accepting negative positions on ordinary messages.
	if v.Position == -3 && m.ChatType != im.Direct && m.Root != "" && m.Root != "0" && m.Root != m.ID && m.ThreadID != "" && m.ThreadID != "0" {
		m.Position, m.ThreadOnly = 0, true
	}
	m.Scope, m.Anchor = m.ResolveScope(v.Thread, chat.Thread || v.ThreadMessageType == 1 || v.ThreadMessageType == 2)
	return m, m.Validate()
}

func attachment(kind int, data []byte) *im.Attachment {
	switch kind {
	case im.StickerMessage:
		var body pb.StickerContent
		if decode.Unmarshal(data, &body) == nil {
			if key := cmp.Or(body.Key, body.Image.GetKey()); key != "" {
				return &im.Attachment{Key: key, Image: true, Width: int(body.Width), Height: int(body.Height), Name: "表情包"}
			}
		}
	case im.ImageMessage:
		var body pb.ImageBody
		if decode.Unmarshal(data, &body) != nil || body.OriginSize > 1<<63-1 {
			return nil
		}
		original := body.Image.GetOriginal()
		key := cmp.Or(body.ImageV2.GetImageKey(), body.Image.GetImageKey(), body.Image.GetKey(), original.GetKey())
		if key != "" {
			return &im.Attachment{Image: true, Key: key, Size: int64(body.OriginSize), Width: int(original.GetWidth()), Height: int(original.GetHeight())}
		}
	case 7:
		var voice pb.Voice
		if decode.Unmarshal(data, &voice) == nil && voice.Key != "" && voice.Size >= 0 {
			dur, transcript := decodeAudioExtra(data)
			if dur == 0 {
				dur = int(voice.Duration)
			}
			return &im.Attachment{
				Key:        voice.Key,
				Name:       "语音.opus",
				MIME:       "audio/opus",
				Size:       voice.Size,
				Duration:   dur,
				Transcript: transcript,
			}
		}
	case im.FileMessage, 15:
		var f pb.Attachment
		if decode.Unmarshal(data, &f) == nil && f.Key != "" && f.Size >= 0 {
			att := &im.Attachment{Key: f.Key, Name: f.Name, MIME: f.Mime, Size: f.Size}
			if kind == 15 {
				att.Duration = decodeVideoDuration(data)
			}
			return att
		}
	}
	return nil
}

func summary(kind int, data []byte) string {
	switch kind {
	case 2:
		var post pb.Post
		if decode.Unmarshal(data, &post) == nil {
			body := cmp.Or(flatten(post.Rich), flatten(post.Markdown), im.MentionText(post.Text))
			if text := strings.TrimSpace(post.Title + "\n" + body); text != "" {
				return text
			}
		}
		return "[富文本]"
	case 4:
		var t pb.Text
		if decode.Unmarshal(data, &t) == nil {
			return cmp.Or(textContent(&t), "[文本]")
		}
		return "[文本]"
	case 3, 15:
		label := "[文件]"
		if kind == 15 {
			label = "[视频]"
		}
		var f pb.Attachment
		if decode.Unmarshal(data, &f) == nil && f.Name != "" {
			return label + " " + f.Name
		}
		return label
	case im.TranscriptMessage:
		return decodeTranscript(data).Content
	case im.SystemMessage:
		text, _ := decodeSystemMessage(data)
		return text
	case im.ShareGroupMessage:
		text, _ := decodeShareGroup(data)
		return text
	case im.ShareUserMessage:
		text, _ := decodeShareUser(data)
		return text
	case im.LocationMessage:
		text, _ := decodeLocation(data)
		return text
	case im.AudioMessage:
		dur, tr := decodeAudioExtra(data)
		return formatVoiceSummary(dur, tr)
	case im.CardMessage:
		text, _ := displayBody(kind, data)
		return text
	default:
		return im.Placeholder(kind)
	}
}

// Flatten old lists and new paragraph trees. Never expand the same node
// twice, even when its ID appears both as a root and as a child.
func flatten(r *pb.Rich) string { return flattenRunsWithDocs(r, nil, nil) }
func flattenRuns(r *pb.Rich, runs *[]im.Fragment) string {
	return flattenRunsWithDocs(r, runs, nil)
}
func flattenRunsWithDocs(r *pb.Rich, runs *[]im.Fragment, docTitles map[string]string) string {
	if r == nil {
		return ""
	}
	nodes := r.Elements.GetNodes()
	if len(nodes) == 0 {
		return im.MentionText(r.Plain)
	}
	var out strings.Builder
	seen := make(map[string]bool)
	newline := func() {
		if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
			out.WriteByte('\n')
		}
	}
	var walk func(string, int, bool, int)
	walk = func(id string, depth int, ordered bool, index int) {
		v := nodes[id]
		if v == nil || seen[id] || depth > 64 {
			return
		}
		seen[id] = true
		// Interactive card button nodes (tag=11) are rendered as real buttons
		// via decodeCardExtras; skip them here so labels do not duplicate in body text.
		if v.Tag == 11 {
			return
		}
		block := v.Tag == 3 || v.Tag == 14 || v.Tag >= 23 && v.Tag <= 29 || v.Tag == 31 || v.Tag == 37
		if block {
			newline()
		}
		if v.Tag == 28 {
			if ordered {
				fmt.Fprintf(&out, "%d. ", index+1)
			} else {
				out.WriteString("• ")
			}
		}
		if len(v.Children) > 0 {
			// A code container owns its entire range, including any child URLs.
			start, n := out.Len(), 0
			quoteIdx := -1
			if runs != nil {
				n = len(*runs)
				if v.Tag == 29 {
					quoteIdx = len(*runs)
					*runs = append(*runs, im.Fragment{Start: start, Quote: true})
				}
			}
			for i, child := range v.Children {
				walk(child, depth+1, v.Tag == 27, i)
			}
			if (v.Tag == 31 || v.Tag == 37) && runs != nil && out.Len() > start {
				lang := codeBlockLang(v.Property)
				if v.Tag == 37 {
					_, lang = codeBlockV2TextAndLang(v.Property)
				}
				*runs = append((*runs)[:n], im.Fragment{Start: start, End: out.Len(), Code: true, Lang: lang})
			} else if quoteIdx >= 0 && runs != nil {
				if out.Len() > start {
					(*runs)[quoteIdx].End = out.Len()
				} else {
					*runs = append((*runs)[:quoteIdx], (*runs)[quoteIdx+1:]...)
				}
			}
		} else {
			start := out.Len()
			out.WriteString(leafWithDocs(id, v, docTitles))
			if runs != nil && out.Len() > start {
				mark := im.Fragment{Start: start, End: out.Len()}
				mark.Bold, mark.Italic, mark.Strike, mark.InlineCode = elementStyles(v)
				switch v.Tag {
				case 10:
					var emotion pb.Emotion
					if decode.Unmarshal(v.Property, &emotion) == nil && len(emotion.Key) <= 128 {
						mark.Emotion = emotion.Key
					}
				case 31:
					mark.Code = true
					mark.Lang = codeBlockLang(v.Property)
				case 37:
					mark.Code = true
					_, mark.Lang = codeBlockV2TextAndLang(v.Property)
				case 5:
					var at pb.Mention
					if decode.Unmarshal(v.Property, &at) == nil && at.User != "" {
						mark.MentionID = at.User
					}
				case 6:
					var link pb.Link
					if decode.Unmarshal(v.Property, &link) == nil {
						mark.Href = link.Href
					}
				case 2:
					var photo pb.InlinePhoto
					if decode.Unmarshal(v.Property, &photo) == nil {
						if key := cmp.Or(photo.Image.GetImageKey(), photo.Original); key != "" {
							mark.Photo = &im.Attachment{Key: key, Image: true, Width: int(photo.Width), Height: int(photo.Height)}
						}
					}
				}
				if mark.Emotion != "" || mark.Code || mark.Href != "" || mark.Photo != nil || mark.MentionID != "" || mark.Bold || mark.Italic || mark.Strike || mark.InlineCode {
					*runs = append(*runs, mark)
				}
			}
		}
		if block {
			newline()
		}
	}
	roots := r.Roots
	if len(roots) == 0 {
		for id := range nodes {
			roots = append(roots, id)
		}
		slices.SortFunc(roots, func(a, b string) int {
			x, e := strconv.ParseUint(a, 10, 64)
			y, f := strconv.ParseUint(b, 10, 64)
			if e == nil && f == nil && x != y {
				return cmp.Compare(x, y)
			}
			if e == nil && f != nil {
				return -1
			}
			if e != nil && f == nil {
				return 1
			}
			return cmp.Compare(a, b)
		})
	}
	for i, id := range roots {
		walk(id, 0, false, i)
	}
	return cmp.Or(strings.TrimSuffix(out.String(), "\n"), im.MentionText(r.Plain))
}

func leaf(v *pb.Element) string { return leafWithDocs("", v, nil) }

func leafWithDocs(id string, v *pb.Element, docTitles map[string]string) string {
	switch v.Tag {
	case 1, 3, 7, 8, 9, 17, 23, 24, 25, 44, 45, 46:
		var t pb.TextValue
		if decode.Unmarshal(v.Property, &t) == nil {
			return im.MentionText(t.Text)
		}
	case 2:
		return "[图片]"
	case 5:
		var at pb.Mention
		if decode.Unmarshal(v.Property, &at) == nil {
			return cmp.Or(im.MentionText(at.Label), "[@]")
		}
	case 6:
		var a pb.Link
		if decode.Unmarshal(v.Property, &a) == nil {
			label := strings.TrimSpace(a.Text)
			if docTitle := docTitles[id]; docTitle != "" && (label == "" || label == a.Href || strings.HasPrefix(label, "http")) {
				label = docTitle
			}
			if label != "" && label != a.Href {
				return label + "(" + a.Href + ")"
			}
			return a.Href
		}
	case 10:
		var emotion pb.Emotion
		if decode.Unmarshal(v.Property, &emotion) == nil {
			return im.Emoji(emotion.Key)
		}
		return "[表情]"
	case 18:
		return "[视频]"
	case 22:
		if docTitle := docTitles[id]; docTitle != "" {
			return "[文档] " + docTitle
		}
		return "[文档]"
	case 31:
		var c pb.Code
		if decode.Unmarshal(v.Property, &c) == nil {
			return c.Text
		}
	case 36:
		if s := decodeMentionProp(v.Property); s != "" {
			return s
		}
	case 37:
		text, _ := codeBlockV2TextAndLang(v.Property)
		return text
	}
	return ""
}
