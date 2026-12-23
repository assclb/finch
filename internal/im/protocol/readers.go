package protocol

import (
	"context"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
)

const (
	PullReaderStates = 12
	PushReaderCounts = 41
)

// ReaderState reports recipients of one sent message. Lists may be partial
// or omitted by the service. Never derive counts from the current group size.
type ReaderState struct {
	Read, Unread       int
	Readers, Unreaders []string
}

// ReaderStates is a lookup only. It does not move the caller's read position.
func (c *Client) ReaderStates(ctx context.Context, chat Chat, ids []string, users bool) (map[string]ReaderState, error) {
	if chat.SelfID != c.user.ID || !validID(chat.ID) {
		return nil, ErrAccount
	}
	if len(ids) == 0 || len(ids) > 50 || users && len(ids) != 1 {
		return nil, ErrPacket
	}
	req := &pb.ReadTargets{Users: users}
	for _, id := range ids {
		if !validID(id) {
			return nil, ErrPacket
		}
		req.Pairs = append(req.Pairs, &pb.ReadTargets_Pair{Chat: chat.ID, Id: id})
	}
	var resp pb.ReaderStates
	if err := c.call(ctx, PullReaderStates, req, &resp); err != nil {
		return nil, err
	}
	result := make(map[string]ReaderState, len(ids))
	for _, id := range ids {
		v := resp.States[id]
		if v == nil || v.Read == nil || v.Unread == nil || v.GetRead() < 0 || v.GetUnread() < 0 {
			continue
		}
		// This lookup only covers our outgoing messages. Both direct and group
		// counts include the sender in the read bucket, even without user IDs.
		state := ReaderState{Read: max(0, int(v.GetRead())-1), Unread: int(v.GetUnread())}
		if users {
			seen := map[string]bool{chat.SelfID: true}
			collect := func(ids []string) []string {
				var list []string
				for _, uid := range ids {
					if validID(uid) && !seen[uid] {
						seen[uid] = true
						list = append(list, uid)
					}
				}
				return list
			}
			state.Readers = collect(v.Readers)
			state.Unreaders = collect(v.Unreaders)
		}
		if state.Read+state.Unread == 0 || len(state.Readers) > state.Read || len(state.Unreaders) > state.Unread {
			continue
		}
		result[id] = state
	}
	return result, nil
}

// MentionTarget requests filtered read/unread status for specific mentioned
// users on one outgoing message without pulling the full group reader list.
type MentionTarget struct {
	MessageID string
	UserIDs   []string
}

// MentionReadStates queries cmd=12 with Pair.filterUserIds + enableFilter=true.
func (c *Client) MentionReadStates(ctx context.Context, chat Chat, targets []MentionTarget) (map[string]ReaderState, error) {
	if chat.SelfID != c.user.ID || !validID(chat.ID) {
		return nil, ErrAccount
	}
	if len(targets) == 0 || len(targets) > 30 {
		return nil, ErrPacket
	}
	var req []byte
	validTargets := 0
	for _, t := range targets {
		if !validID(t.MessageID) || len(t.UserIDs) == 0 {
			continue
		}
		var pair []byte
		pair = protowire.AppendTag(pair, 1, protowire.BytesType)
		pair = protowire.AppendString(pair, chat.ID)
		pair = protowire.AppendTag(pair, 2, protowire.BytesType)
		pair = protowire.AppendString(pair, t.MessageID)
		uidCount := 0
		for _, uid := range t.UserIDs {
			if validID(uid) && uid != chat.SelfID {
				pair = protowire.AppendTag(pair, 3, protowire.BytesType)
				pair = protowire.AppendString(pair, uid)
				uidCount++
			}
		}
		if uidCount == 0 {
			continue
		}
		pair = protowire.AppendTag(pair, 4, protowire.VarintType)
		pair = protowire.AppendVarint(pair, 1) // enableFilter=true
		req = protowire.AppendTag(req, 1, protowire.BytesType)
		req = protowire.AppendBytes(req, pair)
		validTargets++
	}
	if validTargets == 0 {
		return nil, nil
	}
	req = protowire.AppendTag(req, 2, protowire.VarintType)
	req = protowire.AppendVarint(req, 1) // needUsers=true

	raw, _, err := c.callRaw(ctx, PullReaderStates, req, true)
	if err != nil {
		return nil, err
	}
	var resp pb.ReaderStates
	if err := decode.Unmarshal(raw, &resp); err != nil {
		return nil, ErrPacket
	}
	out := make(map[string]ReaderState, len(targets))
	for _, t := range targets {
		v := resp.States[t.MessageID]
		if v == nil {
			continue
		}
		out[t.MessageID] = ReaderState{
			Read:      max(0, int(v.GetRead())-1),
			Unread:    int(v.GetUnread()),
			Readers:   v.Readers,
			Unreaders: v.Unreaders,
		}
	}
	return out, nil
}
