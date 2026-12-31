package protocol

import (
	"cmp"
	"context"
	"crypto/rand"
	"strings"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

const (
	PutReaction     = 25
	DeleteReaction  = 26
	PutReadMessages = 40
	PutTransmit     = 51
	PutMerge        = 1201
)

func (c *Client) writable(chat Chat) error {
	if c.user.ID == "" || chat.ID == "" || chat.SelfID != c.user.ID {
		return ErrAccount
	}
	if !c.user.CanSend {
		return ErrReadOnly
	}
	return nil
}

func validID(id string) bool {
	return strings.TrimSpace(id) != "" && id != "0" && !strings.HasPrefix(id, "-")
}

func (c *Client) MarkRead(ctx context.Context, chat Chat, position int32, ids []string) error {
	_, err := c.ReadThrough(ctx, chat, position, ids)
	return err
}

// ReadThrough returns the server's remaining unread count.
func (c *Client) ReadThrough(ctx context.Context, chat Chat, position int32, ids []string) (int, error) {
	if err := c.writable(chat); err != nil {
		return 0, err
	}
	if position < 0 || position == 0 && len(ids) == 0 {
		return 0, ErrPacket
	}
	for _, id := range ids {
		if !validID(id) {
			return 0, ErrPacket
		}
	}
	rawReq, err := proto.Marshal(&pb.ReadRequest{Chat: chat.ID, Position: position, Ids: ids})
	if err != nil {
		return 0, err
	}
	// Feishu Web Gateway acknowledges PutReadMessages (cmd=40) with ackCommand (1)
	// carrying the serialized PutReadMessagesResponse payload.
	payload, _, err := c.callRaw(ctx, PutReadMessages, rawReq, true)
	if err != nil {
		return 0, err
	}
	var r pb.ReadReceipt
	if len(payload) > 0 && decode.Unmarshal(payload, &r) != nil {
		return 0, ErrPacket
	}
	if r.Unread < 0 || r.Position < 0 || (r.Position != 0 && r.Position < position) {
		return 0, ErrPacket
	}
	return int(r.Unread), nil
}

func (c *Client) React(ctx context.Context, chat Chat, id, emoji string, remove bool) error {
	if err := c.writable(chat); err != nil {
		return err
	}
	if !validID(id) || strings.TrimSpace(emoji) == "" {
		return ErrPacket
	}
	cmd := int32(PutReaction)
	if remove {
		cmd = DeleteReaction
	}
	err := c.call(ctx, cmd, &pb.Reaction{Id: id, Emoji: emoji}, &pb.ReactionReceipt{})
	if err != errReactionAck {
		return err
	}
	return c.confirmReaction(ctx, chat, id, emoji, remove)
}

// Forward returns the confirmed prefix on a partial failure. A merge must
// contain messages from one source chat, checked by the caller.
func (c *Client) Forward(ctx context.Context, to Chat, ids []string, merge bool) ([]string, error) {
	n := len(ids)
	if merge {
		n = 1
	}
	keys := make([]string, n)
	for i := range keys {
		keys[i] = rand.Text()
	}
	return c.ForwardWithKeys(ctx, to, ids, merge, keys)
}

// ForwardWithKeys uses one client ID per outgoing message. When retrying,
// pass only the unconfirmed suffix with its original IDs.
func (c *Client) ForwardWithKeys(ctx context.Context, to Chat, ids []string, merge bool, keys []string) ([]string, error) {
	if err := c.writable(to); err != nil {
		return nil, err
	}
	if len(ids) == 0 || merge && len(keys) != 1 || !merge && len(keys) != len(ids) {
		return nil, ErrPacket
	}
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		if strings.TrimSpace(k) == "" || seen[k] {
			return nil, ErrPacket
		}
		seen[k] = true
	}

	for _, id := range ids {
		if !validID(id) {
			return nil, ErrPacket
		}
	}
	target := to.ID
	chats := []string{target}
	if merge {
		key := keys[0]
		req := &pb.Merge{Ids: ids, Chats: chats, Cids: map[string]string{target: key}, Kind: 1, Locale: "zh_CN"}
		rawReq, err := proto.Marshal(req)
		if err != nil {
			return nil, err
		}
		// Feishu Web Gateway acknowledges PutMerge (cmd=1201) with ackCommand (1)
		// carrying the serialized MergeForwardMessagesResponse payload.
		payload, _, err := c.callRaw(ctx, PutMerge, rawReq, true)
		if err != nil {
			return nil, err
		}
		var r pb.MergeReceipt
		if len(payload) == 0 || decode.Unmarshal(payload, &r) != nil {
			return nil, ErrPacket
		}
		if _, failed := r.Failures[target]; failed {
			return nil, ErrPacket
		}
		if _, failed := r.Failures[key]; failed {
			return nil, ErrPacket
		}
		id, err := forwardID(target, key, r.Messages, r.Threads)
		if err != nil {
			return nil, err
		}
		return []string{id}, nil
	}
	var sent []string
	for i, src := range ids {
		key := keys[i]
		req := &pb.Transmit{Chats: chats, Id: src, Cids: map[string]string{target: key}}
		rawReq, err := proto.Marshal(req)
		if err != nil {
			return sent, err
		}
		// Feishu Web Gateway acknowledges PutTransmit (cmd=51) with ackCommand (1)
		// carrying the serialized TransmitResponse payload.
		payload, _, err := c.callRaw(ctx, PutTransmit, rawReq, true)
		if err != nil {
			return sent, err
		}
		var r pb.TransmitReceipt
		if len(payload) == 0 || decode.Unmarshal(payload, &r) != nil {
			return sent, ErrPacket
		}
		id, err := forwardID(target, key, r.Messages, r.Threads)
		if err != nil {
			return sent, err
		}
		sent = append(sent, id)
	}
	return sent, nil
}

func messageChatID(m *pb.Message) string {
	if m == nil {
		return ""
	}
	return cmp.Or(m.Chat, m.Channel)
}

func forwardID(target, key string, messages map[string]*pb.Message, threads map[string]*pb.ThreadReceipt) (string, error) {
	m := messages[target]
	if m == nil {
		// Real gateway responses may key messages by new message_id or client CID
		// rather than chat_id. Match by target chat/channel or client CID safely,
		// or accept the sole unambiguous valid receipt when chat/cid are omitted.
		var single *pb.Message
		for _, cand := range messages {
			if cand == nil {
				continue
			}
			chatID := messageChatID(cand)
			if chatID != "" && chatID != target {
				continue
			}
			if cand.Cid != "" && cand.Cid != key {
				continue
			}
			if chatID == target || cand.Cid == key {
				m = cand
				break
			}
			if len(messages) == 1 && validID(cand.Id) {
				single = cand
			}
		}
		if m == nil {
			m = single
		}
	}
	if m == nil {
		for _, t := range threads {
			if t.GetFailed() || t.GetMessage() == nil || t.Chat != "" && t.Chat != target || t.Cid != "" && t.Cid != key {
				continue
			}
			msgChat := messageChatID(t.Message)
			if t.Chat == target || msgChat == target || t.Cid == key || t.Message.Cid == key {
				m = t.Message
				break
			}
		}
	}
	if m == nil {
		return "", ErrPacket
	}
	msgChat := messageChatID(m)
	if !validID(m.Id) || msgChat != "" && msgChat != target || m.Cid != "" && m.Cid != key {
		return "", ErrPacket
	}
	return m.Id, nil
}
