package protocol

import (
	"context"
	"strconv"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
)

const (
	pullByID      = 8
	batchForward  = 134
	pushReference = 6000
	pullPackets   = 12001
)

// Receive resolves direct pushes, grouped packet references and forwarded
// batches. All IDs originate in the current stream. Reject incomplete replies.
func (c *Client) Receive(ctx context.Context, raw []byte) ([]im.Message, error) {
	return c.receive(ctx, raw, nil, nil)
}
func (c *Client) receive(ctx context.Context, raw []byte, changed func([]string) error, readers func(string, string) error) ([]im.Message, error) {
	p, err := parseFrame(raw)
	if err != nil || p == nil {
		return nil, err
	}
	return c.receivePacket(ctx, p, changed, readers)
}

func (c *Client) receivePacket(ctx context.Context, p *pb.Packet, changed func([]string) error, readers func(string, string) error) ([]im.Message, error) {
	decodeRows := func(packet *pb.Packet) ([]im.Message, error) {
		if packet.Command == batchForward {
			return c.forwarded(ctx, packet.Payload)
		}
		if packet.Command == PushReaderCounts && readers != nil && packet.Status == 0 && packet.PayloadType == 1 {
			var notice pb.ReaderNotice
			if decode.Unmarshal(packet.Payload, &notice) == nil {
				for _, pair := range notice.Pairs {
					if validID(pair.GetChat()) && validID(pair.GetId()) {
						if err := readers(pair.Chat, pair.Id); err != nil {
							return nil, err
						}
					}
				}
			}
			return nil, nil
		}
		if packet.Command == PushReactions && changed != nil && packet.Status == 0 && packet.PayloadType == 1 {
			var push pb.ReactionPush
			if decode.Unmarshal(packet.Payload, &push) == nil {
				var ids []string
				for _, row := range push.Messages {
					if validID(row.GetId()) {
						ids = append(ids, row.Id)
					}
				}
				if len(ids) > 0 {
					return nil, changed(ids)
				}
			}
			return nil, nil
		}
		return pushRows(packet, c.user.ID)
	}
	switch p.Command {
	case pushReference:
		var keys pb.PacketKeys
		seen := map[string]bool{}
		add := func(id string) {
			if id != "" && !seen[id] {
				keys.Ids = append(keys.Ids, id)
				seen[id] = true
			}
		}
		add(p.PushId)
		for _, n := range p.MorePushIds {
			if n > 0 {
				add(strconv.FormatInt(n, 10))
			}
		}
		if len(keys.Ids) == 0 {
			return nil, ErrPacket
		}
		var batch pb.PacketBatch
		if err := c.call(ctx, pullPackets, &keys, &batch); err != nil {
			return nil, err
		}
		var out []im.Message
		for _, id := range keys.Ids {
			packet := batch.Packets[id]
			if packet == nil {
				return nil, ErrPacket
			}
			rows, err := decodeRows(packet)
			if err != nil {
				return nil, err
			}
			out = append(out, rows...)
		}
		sortMessages(out)
		return out, nil
	case batchForward:
		return c.forwarded(ctx, p.Payload)
	default:
		return decodeRows(p)
	}
}

func (c *Client) forwarded(ctx context.Context, payload []byte) ([]im.Message, error) {
	var batch pb.ForwardBatch
	if decode.Unmarshal(payload, &batch) != nil {
		return nil, ErrPacket
	}
	last := batch.Last.GetId()
	var keys pb.MessageKeys
	seen := map[string]bool{}
	for _, n := range batch.Ids {
		if n <= 0 {
			continue
		}
		id := strconv.FormatInt(n, 10)
		if seen[id] {
			continue
		}
		seen[id] = true
		if id != last {
			keys.Ids = append(keys.Ids, id)
		}
	}
	var out []im.Message
	appendMessage := func(m *pb.Message) error {
		row, err := message(m, Chat{SelfID: c.user.ID})
		if err != nil {
			return err
		}
		out = append(out, row)
		return nil
	}
	if last != "" && (len(seen) == 0 || seen[last]) {
		if err := appendMessage(batch.Last); err != nil {
			return nil, err
		}
	}
	if len(keys.Ids) > 0 {
		var result pb.MessageBatch
		if err := c.call(ctx, pullByID, &keys, &result); err != nil {
			return nil, err
		}
		for _, id := range keys.Ids {
			v := result.Messages[id]
			if v.GetId() != id {
				return nil, ErrPacket
			}
			if err := appendMessage(v); err != nil {
				return nil, err
			}
		}
	}
	sortMessages(out)
	return out, nil
}
