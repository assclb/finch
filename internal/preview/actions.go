package preview

import (
	"context"
	"crypto/rand"
	"slices"

	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

func MarkRead(chat protocol.Chat, pos int32, ids []string) error {
	peer := localPeer(protocol.PutReadMessages, func(raw []byte) (proto.Message, error) {
		var req pb.ReadRequest
		if proto.Unmarshal(raw, &req) != nil || req.Chat != chat.ID || len(req.Ids) == 0 {
			return nil, protocol.ErrPacket
		}
		return &pb.ReadReceipt{Position: req.Position}, nil
	})
	return peer.MarkRead(context.Background(), chat, pos, ids)
}

func React(chat protocol.Chat, id, emoji string, remove bool) error {
	cmd := int32(protocol.PutReaction)
	if remove {
		cmd = protocol.DeleteReaction
	}
	peer := localPeer(cmd, func(raw []byte) (proto.Message, error) {
		var r pb.Reaction
		if proto.Unmarshal(raw, &r) != nil || r.Id != id || r.Emoji != emoji {
			return nil, protocol.ErrPacket
		}
		return &pb.ReactionReceipt{}, nil
	})
	return peer.React(context.Background(), chat, id, emoji, remove)
}

func Forward(target protocol.Chat, ids []string, merge bool) ([]string, error) {
	dest := target.ID
	cmd := int32(protocol.PutTransmit)
	if merge {
		cmd = protocol.PutMerge
	}
	peer := localPeer(cmd, func(raw []byte) (proto.Message, error) {
		msgs := map[string]*pb.Message{dest: {Id: rand.Text(), Chat: dest}}
		if merge {
			var r pb.Merge
			if proto.Unmarshal(raw, &r) != nil || !slices.Equal(r.Ids, ids) || !slices.Equal(r.Chats, []string{dest}) {
				return nil, protocol.ErrPacket
			}
			return &pb.MergeReceipt{Messages: msgs}, nil
		}
		var r pb.Transmit
		if proto.Unmarshal(raw, &r) != nil || !slices.Contains(ids, r.Id) || !slices.Equal(r.Chats, []string{dest}) {
			return nil, protocol.ErrPacket
		}
		return &pb.TransmitReceipt{Messages: msgs}, nil
	})
	return peer.Forward(context.Background(), target, ids, merge)
}
