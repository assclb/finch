package protocol

import (
	"context"
	"strconv"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
)

const (
	pullByID              = 8
	batchForward          = 134
	pushReference         = 6000
	pullPackets           = 12001
	localizePushTimeout   = 3 * time.Second
	localizePushBatchSize = 20
)

var localizeStaleRetryDelay = 250 * time.Millisecond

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
		var out, pushed []im.Message
		for _, id := range keys.Ids {
			packet := batch.Packets[id]
			if packet == nil {
				return nil, ErrPacket
			}
			if packet.Command == 0 {
				packet.Command = packetField11Cmd(packet.ProtoReflect().GetUnknown())
			}
			rows, err := decodeRows(packet)
			if err != nil {
				return nil, err
			}
			if packet.Command == batchForward {
				out = append(out, rows...)
			} else {
				pushed = append(pushed, rows...)
			}
		}
		if len(pushed) > 0 {
			c.localizePushedMessages(ctx, pushed)
			out = append(out, pushed...)
		}
		sortMessages(out)
		return out, nil
	case batchForward:
		return c.forwarded(ctx, p.Payload)
	default:
		rows, err := decodeRows(p)
		if err != nil {
			return nil, err
		}
		c.localizePushedMessages(ctx, rows)
		return rows, nil
	}
}

func needsPushLocalization(m im.Message) bool {
	if m.Removed || !validID(m.ID) {
		return false
	}
	return m.Type == im.CardMessage || m.Type == im.SystemMessage
}

// localizePushedMessages re-fetches pushed card and system messages through
// the locale-aware HTTP gateway (pullByID). Frontier WebSocket broadcasts do
// not carry per-connection locale, so bot i18n cards can arrive in English even
// for zh_CN sessions. Any failure falls back silently to the original push rows.
func (c *Client) localizePushedMessages(ctx context.Context, rows []im.Message) {
	if c.exchange == nil || c.user.ID == "" || len(rows) == 0 {
		return
	}
	var ids []string
	seen := make(map[string]bool)
	for _, m := range rows {
		if needsPushLocalization(m) && !seen[m.ID] {
			seen[m.ID] = true
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, localizePushTimeout)
	defer cancel()
	stale := c.fetchAndApplyLocalized(reqCtx, rows, ids)
	if len(stale) == 0 {
		return
	}
	timer := time.NewTimer(localizeStaleRetryDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
		c.fetchAndApplyLocalized(reqCtx, rows, stale)
	case <-reqCtx.Done():
	}
}

func (c *Client) fetchAndApplyLocalized(ctx context.Context, rows []im.Message, ids []string) []string {
	var stale []string
	staleSeen := make(map[string]bool)
	for start := 0; start < len(ids); start += localizePushBatchSize {
		end := min(start+localizePushBatchSize, len(ids))
		var batch pb.MessageBatch
		if err := c.call(ctx, pullByID, &pb.MessageKeys{Ids: ids[start:end]}, &batch); err != nil {
			continue
		}
		for i := range rows {
			orig := rows[i]
			if !needsPushLocalization(orig) {
				continue
			}
			v := batch.Messages[orig.ID]
			if v == nil || v.GetId() != orig.ID {
				continue
			}
			localized, err := message(v, Chat{SelfID: c.user.ID})
			if err != nil {
				continue
			}
			if orig.ChatID != "" && localized.ChatID != "" && localized.ChatID != orig.ChatID {
				continue
			}
			if orig.Updated > 0 && localized.Updated < orig.Updated {
				if !staleSeen[orig.ID] {
					staleSeen[orig.ID] = true
					stale = append(stale, orig.ID)
				}
				continue
			}
			// Merge localized presentation fields into orig while preserving
			// push-delivered routing and thread metadata if pullByID omitted them.
			merged := orig
			merged.Content = localized.Content
			merged.Fragments = localized.Fragments
			merged.Buttons = localized.Buttons
			merged.Card = localized.Card
			if localized.Updated > merged.Updated {
				merged.Updated = localized.Updated
			}
			if localized.Removed {
				merged = merged.AsRemoved()
			}
			if merged.Position == 0 && localized.Position > 0 {
				merged.Position = localized.Position
			}
			merged.Mentioned = merged.Mentioned || localized.Mentioned
			rows[i] = merged
		}
	}
	return stale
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
	hasLast := false
	if last != "" && (len(seen) == 0 || seen[last]) {
		if err := appendMessage(batch.Last); err != nil {
			return nil, err
		}
		hasLast = true
	}
	if hasLast && needsPushLocalization(out[0]) {
		c.localizePushedMessages(ctx, out[:1])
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
