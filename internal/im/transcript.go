package im

import "strings"

const TranscriptMessage = 11

// RecordLine indexes one item in searchable Content, including multiline
// text, while preserving sender IDs, inline rich fragments and attachments
// so merged chat records render names, avatars and media cleanly.
type RecordLine struct {
	Start, Body, End int
	Created          int64
	SenderID         string      `json:"sender_id,omitempty"`
	Type             int         `json:"type,omitempty"`
	Attachment       *Attachment `json:"attachment,omitempty"`
	Fragments        []Fragment  `json:"fragments,omitempty"`
	Share            *ShareCard  `json:"share,omitempty"`
	Nested           *Message    `json:"nested,omitempty"`
}

func Transcript(name string, rows []Message, more bool) Message {
	m := Message{Type: TranscriptMessage}
	var b strings.Builder
	b.WriteString(strings.TrimSpace("[聊天记录] " + strings.Join(strings.Fields(name), " ")))
	for _, row := range rows {
		b.WriteByte('\n')
		mark := RecordLine{Start: b.Len(), Created: row.Created, SenderID: row.From, Type: row.Type}
		if sender := strings.TrimSpace(row.SenderName); sender != "" {
			b.WriteString(sender)
			b.WriteString("  ")
		}
		mark.Body = b.Len()
		switch {
		case row.Removed:
			b.WriteString("[消息已撤回]")
		case row.Type == TranscriptMessage:
			header, _, _ := strings.Cut(row.Content, "\n")
			header = strings.TrimSpace(header)
			if header == "" {
				header = "[聊天记录]"
			}
			b.WriteString(header)
			if len(row.Record) > 0 {
				nested := row
				mark.Nested = &nested
			}
		default:
			b.WriteString(row.Content)
			mark.Attachment = row.Attachment
			mark.Fragments = row.Fragments
			mark.Share = row.Share
		}
		mark.End = b.Len()
		m.Record = append(m.Record, mark)
	}
	if more {
		b.WriteString("\n…")
	}
	m.Content = b.String()
	return m
}

func (r RecordLine) Split(text string) (sender, body string) {
	if r.Start < 0 || r.Body < r.Start || r.End < r.Body || r.End > len(text) {
		return "", ""
	}
	return strings.TrimSpace(text[r.Start:r.Body]), text[r.Body:r.End]
}
