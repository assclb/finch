package protocol

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"strings"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// Edit updates an existing outgoing message via messages.EditMessageRequest (cmd=900010).
func (c *Client) Edit(ctx context.Context, chat Chat, m im.Message, text string) (im.Message, error) {
	return c.EditDraft(ctx, chat, m, Draft{Text: text})
}

// EditDraft updates an existing outgoing plain-text (type=4) or rich post (type=2)
// message while preserving mentions, custom emotions, and markdown formatting.
func (c *Client) EditDraft(ctx context.Context, chat Chat, m im.Message, d Draft) (im.Message, error) {
	if err := c.writable(chat); err != nil {
		return im.Message{}, err
	}
	if m.Direction != "out" || m.From != c.user.ID || m.Removed || m.Attachment != nil || (m.Type != 4 && m.Type != 2) || m.ChatID != chat.ID {
		return im.Message{}, ErrAccount
	}
	for _, f := range m.Fragments {
		if f.Photo != nil {
			return im.Message{}, ErrAccount
		}
	}
	msgID, err := strconv.ParseInt(m.ID, 10, 64)
	if err != nil || msgID <= 0 {
		return im.Message{}, errors.New("invalid edit target")
	}
	trimmed := strings.TrimSpace(d.Text)
	title := strings.TrimSpace(d.Title)
	if trimmed == "" && title == "" {
		return im.Message{}, errors.New("empty message")
	}
	d.Text = trimmed
	d.Title = title

	msgType := uint64(4)
	var richBytes []byte
	if m.Type == 2 || d.Markdown || title != "" || HasMarkdownFence(trimmed) {
		msgType = postMessageType
		richBytes, _, err = encodeMarkdownRich(d)
		if err != nil {
			return im.Message{}, err
		}
	} else {
		var rich *pb.Rich
		rich, _, err = encodeTextRich(d)
		if err != nil {
			return im.Message{}, err
		}
		richBytes, err = proto.Marshal(rich)
		if err != nil {
			return im.Message{}, err
		}
	}
	// EditMessageRequest.Content { RichText richText = 1; string title = 2; }
	var content []byte
	content = protowire.AppendTag(content, 1, protowire.BytesType)
	content = protowire.AppendBytes(content, richBytes)
	if msgType == postMessageType && title != "" {
		content = protowire.AppendTag(content, 2, protowire.BytesType)
		content = protowire.AppendString(content, title)
	}

	// EditMessageRequest { int64 msgId = 1; string cid = 2; Message.Type type = 3; Content content = 4; }
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(msgID))
	req = protowire.AppendTag(req, 2, protowire.BytesType)
	req = protowire.AppendString(req, rand.Text())
	req = protowire.AppendTag(req, 3, protowire.VarintType)
	req = protowire.AppendVarint(req, msgType)
	req = protowire.AppendTag(req, 4, protowire.BytesType)
	req = protowire.AppendBytes(req, content)

	raw, _, err := c.callRaw(ctx, EditMessage, req, true)
	if err != nil {
		return im.Message{}, err
	}
	if len(raw) > 0 {
		var resp pb.Receipt
		if decode.Unmarshal(raw, &resp) == nil && resp.Message != nil && validID(resp.Message.Id) {
			updated, decErr := message(resp.Message, chat)
			if decErr == nil && updated.ID == m.ID {
				return updated, nil
			}
		}
	}
	if msgType == postMessageType {
		m.Type = postMessageType
		m.Content, m.Fragments = PreviewMarkdown(title, trimmed)
	} else {
		m.Type = 4
		m.Content = trimmed
		m.Fragments = nil
	}
	m.Updated = max(time.Now().Unix(), m.Updated+1, m.Created+1)
	return m, nil
}
