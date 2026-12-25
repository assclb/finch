// Package im handles decoded chat records. It has no transport or UI dependencies.
package im

import (
	"encoding/json"
	"errors"
	"strings"
)

const (
	FileMessage       = 3
	ImageMessage      = 5
	AudioMessage      = 7
	ShareGroupMessage = 9
	StickerMessage    = 10
	CardMessage       = 14
	VideoMessage      = 15
	LocationMessage   = 20
	ShareUserMessage  = 23
	Direct            = 1
	Group             = 2
	TopicGroup        = 3
	SystemMessage     = 6
)

type Chat struct {
	Type    int `json:"type"`
	Mode    int `json:"chatMode"`
	Users   int `json:"userCount"`
	Members int `json:"memberCount"`
}

func (c Chat) IsThread() bool { return c.Type == TopicGroup || c.Mode == 2 || c.Mode == 3 }
func (c Chat) IsSelf() bool   { return c.Type == Direct && (c.Users == 1 || c.Members == 1) }

// Attachment identifies a media object. Local paths and bytes stay out of messages.
type Attachment struct {
	Key        string `json:"key"`
	Name       string `json:"name,omitempty"`
	Size       int64  `json:"size,omitempty"`
	MIME       string `json:"mime,omitempty"`
	Image      bool   `json:"image,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	Duration   int    `json:"duration,omitempty"`   // milliseconds for audio/video
	Transcript string `json:"transcript,omitempty"` // server voice-to-text recognition
}

// ShareCard holds lightweight display metadata for share_user, share_group, and location messages.
type ShareCard struct {
	Kind      string `json:"kind"` // "user", "group", "location"
	ID        string `json:"id,omitempty"`
	Title     string `json:"title,omitempty"`
	Subtitle  string `json:"subtitle,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Lat       string `json:"lat,omitempty"`
	Lng       string `json:"lng,omitempty"`
}

// Fragment identifies a styled or non-text run by its UTF-8 byte range in Content.
type Fragment struct {
	Emotion    string      `json:"emotion,omitempty"`
	Start      int         `json:"start"`
	End        int         `json:"end"`
	Photo      *Attachment `json:"photo,omitempty"`
	Heading    bool        `json:"heading,omitempty"`
	Code       bool        `json:"code,omitempty"`
	Lang       string      `json:"lang,omitempty"`
	InlineCode bool        `json:"inline_code,omitempty"`
	Bold       bool        `json:"bold,omitempty"`
	Italic     bool        `json:"italic,omitempty"`
	Strike     bool        `json:"strike,omitempty"`
	Quote      bool        `json:"quote,omitempty"`
	MentionID  string      `json:"mention_id,omitempty"`
	Href       string      `json:"href,omitempty"`
}

// CardButton describes an interactive action or link button inside a Feishu card.
type CardButton struct {
	ID            string            `json:"id"`
	Label         string            `json:"label"`
	Style         string            `json:"style,omitempty"`
	Disabled      bool              `json:"disabled,omitempty"`
	OpenURL       string            `json:"open_url,omitempty"`
	ActionURL     string            `json:"action_url,omitempty"`
	Method        int32             `json:"method,omitempty"`
	Cmd           int32             `json:"cmd,omitempty"`
	Payload       []byte            `json:"payload,omitempty"`
	Params        map[string]string `json:"params,omitempty"`
	NeedUserID    bool              `json:"need_user_id,omitempty"`
	NeedMessageID bool              `json:"need_msg_id,omitempty"`
	ConfirmTitle  string            `json:"confirm_title,omitempty"`
	ConfirmText   string            `json:"confirm_text,omitempty"`
}

// Message is the local representation of an already decoded IM message record.
// Created is a Unix timestamp in seconds. ID strings must never pass through float64.
type Message struct {
	Record        []RecordLine `json:"record,omitempty"`
	Fragments     []Fragment   `json:"fragments,omitempty"`
	Buttons       []CardButton `json:"buttons,omitempty"`
	Card          *CardDoc     `json:"card,omitempty"`
	Attachment    *Attachment  `json:"attachment,omitempty"`
	Share         *ShareCard   `json:"share,omitempty"`
	ID            string       `json:"msg_id"`
	ChatID        string       `json:"chat_id"`
	ChatType      int          `json:"chat_type"`
	ChatName      string       `json:"chat_name,omitempty"`
	From          string       `json:"from_id,omitempty"`
	SenderName    string       `json:"sender_name,omitempty"`
	Direction     string       `json:"direction,omitempty"`
	Type          int          `json:"msg_type"`
	TypeName      string       `json:"msg_type_name,omitempty"`
	Content       string       `json:"content,omitempty"`
	Updated       int64        `json:"updated,omitempty"`
	Removed       bool         `json:"removed,omitempty"`
	Created       int64        `json:"create_time"`
	Position      int64        `json:"position,omitempty"`
	ThreadOnly    bool         `json:"thread_only,omitempty"`
	ThreadID      string       `json:"thread_id,omitempty"`
	ThreadEnd     int32        `json:"thread_end,omitempty"`
	ThreadReplies int          `json:"thread_replies,omitempty"`
	Root          string       `json:"root_id,omitempty"`
	Parent        string       `json:"parent_id,omitempty"`
	Scope         string       `json:"scope"`
	Anchor        string       `json:"anchor,omitempty"`
	MentionAll    bool         `json:"mention_all,omitempty"`
	Mentioned     bool         `json:"at_me,omitempty"`
	ClientID      string       `json:"cid,omitempty"`
}

// AsRemoved keeps the timeline identity without retaining message payloads.
func (m Message) AsRemoved() Message {
	m.Type, m.TypeName, m.Removed = SystemMessage, "", true
	m.Content, m.Parent = "[消息已撤回]", ""
	m.Record, m.Fragments, m.Buttons, m.Card, m.Attachment, m.Share = nil, nil, nil, nil, nil, nil
	m.MentionAll, m.Mentioned = false, false
	return m
}

// A quote can carry both root_id and thread_id pointing at the quoted
// message. Neither that pair nor a generic reply count establishes a topic.
func (m Message) ResolveScope(threadID string, explicitTopic bool) (string, string) {
	if m.ChatType == Direct {
		return "chat", ""
	}
	hasThread := threadID != "" && threadID != "0"
	separateThread := hasThread && threadID != m.ID && threadID != m.Root
	if !explicitTopic && m.ChatType != TopicGroup && !m.ThreadOnly && m.ThreadReplies <= 0 && !separateThread {
		return "chat", ""
	}
	// A quoted message in a group chat can itself become a topic root: its
	// thread_id equals msg_id while root_id still points to the message it quoted.
	if hasThread && threadID == m.ID {
		if m.Type == SystemMessage {
			return "chat", ""
		}
		return "topic", m.ID
	}
	if m.Root != "" && m.Root != "0" && m.Root != m.ID {
		if hasThread {
			return "topic", threadID
		}
		return "topic", m.Root
	}
	if m.Type == SystemMessage {
		return "chat", ""
	}
	return "topic", m.ID
}

func (m Message) IsTopicReply() bool {
	if m.Scope != "topic" || m.Root == "" || m.Root == "0" || m.Root == m.ID {
		return false
	}
	// A quoted message promoted to its own topic root keeps root_id pointing at
	// the quoted message, while thread_id/anchor equal msg_id.
	if m.ThreadID == m.ID || m.Anchor == m.ID {
		return false
	}
	return true
}

func (m Message) Validate() error {
	switch {
	case strings.TrimSpace(m.ChatID) == "" || strings.TrimSpace(m.ID) == "":
		return errors.New("missing chat_id or msg_id")
	case m.Created < 0 || m.Position < 0:
		return errors.New("negative create_time or position")
	case m.Direction != "in" && m.Direction != "out":
		return errors.New("direction must be in or out")
	case m.Scope == "chat" && m.Anchor == "":
		return nil
	case m.Scope == "topic" && m.Anchor != "" && m.ChatType != Direct:
		return nil
	default:
		return errors.New("inconsistent scope, anchor or chat_type")
	}
}

// Decode accepts JSON projections of decoded records, not binary protocol frames.
// content_data is used only for display, never persisted verbatim.
func Decode(line []byte) (Message, error) {
	var row struct {
		Message
		ChatMode int             `json:"chat_mode"`
		Data     json.RawMessage `json:"content_data"`
	}
	if err := json.Unmarshal(line, &row); err != nil {
		return Message{}, err
	}
	m := row.Message
	if m.Direction == "" {
		m.Direction = "in"
	}
	if m.Scope == "" {
		chat := Chat{Type: m.ChatType, Mode: row.ChatMode}
		m.Scope, m.Anchor = m.ResolveScope(row.ThreadID, chat.IsThread())
	}
	if err := m.Validate(); err != nil {
		return Message{}, err
	}
	m.Content = display(m.Type, m.Content, row.Data)
	return m, nil
}
