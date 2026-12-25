package protocol

import (
	"cmp"
	"context"
	"maps"
	"strconv"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
)

const PullChats = 64

// Follow im.feed_chats: expand the first page of each distinct top-level
// box only. The outer cursor continues to refer to the inbox.
func (c *Client) expandBoxes(ctx context.Context, page *pb.Feed) error {
	boxes := map[int64]bool{}
	for _, card := range page.Cards {
		if card.GetType() != 5 || card.Hidden || card.Status == 3 {
			continue
		}
		id, e := strconv.ParseInt(card.Id, 10, 64)
		if e != nil || id <= 0 || boxes[id] {
			continue
		}
		if len(boxes) >= 40 {
			return ErrPacket
		}
		boxes[id] = true
		var inner pb.Feed
		if e = c.call(ctx, PullFeed, &pb.FeedRequest{Type: 1, Pull: 1, Count: 100, Folder: id}, &inner); e != nil {
			return e
		}
		if page.Chats == nil {
			page.Chats = map[string]*pb.Conversation{}
		}
		if page.Messages == nil {
			page.Messages = map[string]*pb.Message{}
		}
		for k, v := range inner.Chats {
			if page.Chats[k] == nil {
				page.Chats[k] = v
			}
		}
		maps.Copy(page.Messages, inner.Messages)
		page.Cards = append(page.Cards, inner.Cards...)
	}
	return nil
}

// LastPositions reads up to 20 conversations per batch request.
func (c *Client) LastPositions(ctx context.Context, ids []string) (map[string]int32, error) {
	out := map[string]int32{}
	for len(ids) > 0 {
		n := min(20, len(ids))
		var batch pb.ChatBatch
		if err := c.call(ctx, PullChats, &pb.ChatIDs{Ids: ids[:n]}, &batch); err != nil {
			return nil, err
		}
		for _, id := range ids[:n] {
			if ch := batch.Chats[id]; ch != nil && (ch.Id == "" || ch.Id == id) && ch.Position >= 0 {
				out[id] = ch.Position
			}
		}
		ids = ids[n:]
	}
	return out, nil
}

// ChatByID fetches metadata for a single conversation via PullChats (cmd=64).
func (c *Client) ChatByID(ctx context.Context, id string) (Chat, error) {
	if !validID(id) {
		return Chat{}, ErrAccount
	}
	var batch pb.ChatBatch
	if err := c.call(ctx, PullChats, &pb.ChatIDs{Ids: []string{id}}, &batch); err != nil {
		return Chat{}, err
	}
	v := batch.Chats[id]
	if v == nil || (v.Id != "" && v.Id != id) {
		return Chat{}, ErrPacket
	}
	muted, mutedKnown := conversationMuted(v)
	return Chat{
		Owner: v.Owner, Description: v.Description, Announcement: v.Announcement.GetContent(),
		AvatarURL: avatarURL(v.MiniAvatar, v.Avatar), ID: id, Name: cmp.Or(v.Name, id),
		SelfID: c.user.ID, PeerID: conversationPeerID(v, c.user.ID), Type: int(v.Type),
		Members: int(v.Members), Users: int(v.Users),
		Unread: int(v.Unread), Position: v.Position,
		HasMessages: v.Latest != "" || v.Position > 0 || v.Unread > 0,
		Thread: v.Type == 3 || v.Mode == 2 || v.Mode == 3,
		Muted: muted, MutedKnown: mutedKnown,
		External: conversationCrossTenant(v),
	}, nil
}

// MessageByID fetches one message by ID via pullByID (cmd=8).
func (c *Client) MessageByID(ctx context.Context, id string) (im.Message, error) {
	if !validID(id) {
		return im.Message{}, ErrAccount
	}
	var batch pb.MessageBatch
	if err := c.call(ctx, pullByID, &pb.MessageKeys{Ids: []string{id}}, &batch); err != nil {
		return im.Message{}, err
	}
	v := batch.Messages[id]
	if v == nil || v.GetId() != id {
		return im.Message{}, ErrPacket
	}
	return message(v, Chat{SelfID: c.user.ID})
}
