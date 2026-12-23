package protocol

import (
	"context"
	"finch/internal/im"
	"finch/internal/im/protocol/pb"
)

// TopicReplies reads the latest bounded slice (up to 50 replies) of an
// explicitly opened thread. Thread positions are a separate sequence and cannot
// advance the main chat cursor.
func (c *Client) TopicReplies(ctx context.Context, chat Chat, root im.Message) ([]im.Message, error) {
	end := 49
	if root.ThreadReplies > 0 {
		end = root.ThreadReplies - 1
	}
	if root.ThreadEnd > 0 {
		end = int(root.ThreadEnd)
	}
	rows, _, err := c.TopicRepliesBefore(ctx, chat, root, end)
	return rows, err
}

// TopicRepliesBefore reads up to 50 thread replies ending at inclusive thread
// position end, and returns the next older inclusive end position (-1 when the
// start of the thread has been reached).
func (c *Client) TopicRepliesBefore(ctx context.Context, chat Chat, root im.Message, end int) ([]im.Message, int, error) {
	if chat.SelfID != c.user.ID || chat.ID == "" || root.ChatID != chat.ID {
		return nil, -1, ErrAccount
	}
	if root.Removed || root.Scope != "topic" || root.ThreadID == "" || root.ThreadID == "0" || root.ID == "" || root.IsTopicReply() {
		return nil, -1, ErrPacket
	}
	if end < 0 {
		return nil, -1, nil
	}
	req := &pb.TopicRequest{Chat: chat.ID, Thread: root.ThreadID, OnlyVisible: true, ChannelType: 1}
	start := max(0, end-49)
	for pos := end; pos >= start; pos-- {
		req.Positions = append(req.Positions, int32(pos))
	}
	var page pb.TopicResponse
	if err := c.call(ctx, PullTopic, req, &page); err != nil {
		return nil, -1, err
	}
	if page.Chat != "" && page.Chat != chat.ID || page.Thread != "" && page.Thread != root.ThreadID {
		return nil, -1, ErrPacket
	}
	rows := make([]im.Message, 0, len(page.Messages))
	for pos, v := range page.Messages {
		if v == nil || int(pos) < start || int(pos) > end {
			return nil, -1, ErrPacket
		}
		if v.Id == root.ID {
			continue
		}
		if v.Thread == "" && page.Thread == root.ThreadID {
			v.Thread = page.Thread
		}
		if v.Thread == root.ThreadID && (v.Root == "" || v.Root == "0" || v.Root == root.ThreadID) {
			v.Root = root.ID
		}
		if v.Root != root.ID || v.Thread != "" && v.Thread != root.ThreadID {
			return nil, -1, ErrPacket
		}
		m, err := threadReply(v, chat)
		if err != nil {
			return nil, -1, err
		}
		rows = append(rows, m)
	}
	nextEnd := start - 1
	if len(rows) == 0 {
		nextEnd = -1
	}
	return rows, nextEnd, nil
}

// Only called after the topic response has been matched to its root.
func threadReply(v *pb.Message, chat Chat) (im.Message, error) {
	chat.Thread = true
	m, err := message(v, chat)
	if err != nil || !m.IsTopicReply() {
		return im.Message{}, ErrPacket
	}
	m.Position, m.ThreadOnly = 0, true
	return m, nil
}
