package protocol

import (
	"context"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestEditDraftPostAndMentions(t *testing.T) {
	var seenType uint64
	var seenTitle string
	var seenRich []byte
	ex := func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		if pkt.Command != EditMessage {
			t.Fatalf("cmd = %d, want %d", pkt.Command, EditMessage)
		}
		b := pkt.Payload
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			b = b[n:]
			if num == 3 && typ == protowire.VarintType {
				v, m := protowire.ConsumeVarint(b)
				seenType = v
				b = b[m:]
				continue
			}
			if num == 4 && typ == protowire.BytesType {
				v, m := protowire.ConsumeBytes(b)
				b = b[m:]
				cb := v
				for len(cb) > 0 {
					cn, ct, k := protowire.ConsumeTag(cb)
					cb = cb[k:]
					if ct == protowire.BytesType {
						cv, km := protowire.ConsumeBytes(cb)
						cb = cb[km:]
						if cn == 1 {
							seenRich = cv
						} else if cn == 2 {
							seenTitle = string(cv)
						}
						continue
					}
					km := protowire.ConsumeFieldValue(cn, ct, cb)
					cb = cb[km:]
				}
				continue
			}
			m := protowire.ConsumeFieldValue(num, typ, b)
			b = b[m:]
		}
		return proto.Marshal(&pb.Packet{Command: EditMessage, PayloadType: 1, Cid: pkt.Cid})
	}

	c := New(Account{ID: "100", CanSend: true}, ex)
	chat := Chat{ID: "c1", SelfID: "100", Type: im.Group}
	orig := im.Message{
		ID: "7001", ChatID: "c1", From: "100", Direction: "out", Type: 2,
		Content: "旧标题\n旧正文",
	}
	updated, err := c.EditDraft(context.Background(), chat, orig, Draft{
		Title:    "新标题",
		Text:     "正文 **加粗**\n```go\nfmt.Println(1)\n```",
		Markdown: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if seenType != 2 || seenTitle != "新标题" || len(seenRich) == 0 {
		t.Fatalf("unexpected edit wire payload: type=%d title=%q richLen=%d", seenType, seenTitle, len(seenRich))
	}
	if updated.Type != 2 || updated.Updated <= orig.Updated {
		t.Fatalf("unexpected updated message: %+v", updated)
	}
}

func TestTopicRepliesBeforePagination(t *testing.T) {
	var seenPositions []int32
	ex := func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		var req pb.TopicRequest
		if err := proto.Unmarshal(pkt.Payload, &req); err != nil {
			t.Fatal(err)
		}
		seenPositions = append([]int32(nil), req.Positions...)
		resp := &pb.TopicResponse{
			Chat:   "c1",
			Thread: "th1",
			Messages: map[int32]*pb.Message{
				50: {
					Id: "r50", Chat: "c1", ChatType: 2, Sender: "200", Kind: 4, Created: 100,
					Root: "root1", Parent: "root1", Thread: "th1",
					Body: mustMarshalText("回复50"),
				},
			},
		}
		payload, _ := proto.Marshal(resp)
		return proto.Marshal(&pb.Packet{Command: PullTopic, PayloadType: 1, Cid: pkt.Cid, Payload: payload})
	}
	c := New(Account{ID: "100", CanSend: true}, ex)
	chat := Chat{ID: "c1", SelfID: "100", Type: im.Group}
	root := im.Message{
		ID: "root1", ChatID: "c1", ChatType: im.Group, Scope: "topic", Anchor: "root1",
		ThreadID: "th1", ThreadReplies: 80,
	}
	rows, nextEnd, err := c.TopicRepliesBefore(context.Background(), chat, root, 79)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || nextEnd != 29 || len(seenPositions) != 50 || seenPositions[0] != 79 || seenPositions[49] != 30 {
		t.Fatalf("unexpected pagination: rows=%d nextEnd=%d positionsLen=%d first=%d last=%d", len(rows), nextEnd, len(seenPositions), seenPositions[0], seenPositions[len(seenPositions)-1])
	}
}

func mustMarshalText(s string) []byte {
	b, _ := proto.Marshal(&pb.Text{Text: s})
	return b
}
