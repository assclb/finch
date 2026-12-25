package protocol

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestPullMissingPushBodies(t *testing.T) {
	frame := func(p *pb.Packet) []byte { return pack(t, &pb.Frame{Payload: pack(t, p)}) }
	m := func(id string, pos int32) *pb.Message {
		return &pb.Message{Id: id, Chat: "demo", Sender: "22", Kind: 4, Body: pack(t, &pb.Text{Text: id}), Position: pos}
	}
	packet := func(id string, pos int32) *pb.Packet {
		return &pb.Packet{Command: 6, PayloadType: 1, Payload: pack(t, &pb.Push{Messages: map[string]*pb.Message{id: m(id, pos)}})}
	}
	calls := 0
	client := New(Account{ID: "11"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		calls++
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		switch p.Command {
		case pullPackets:
			var keys pb.PacketKeys
			if proto.Unmarshal(p.Payload, &keys) != nil || !slices.Equal(keys.Ids, []string{"10", "11"}) {
				t.Fatal(keys.Ids)
			}
			// Real gateway returns Command=1 (ackCommand) carrying the PacketBatch payload.
			p.Command = ackCommand
			p.Payload = pack(t, &pb.PacketBatch{Packets: map[string]*pb.Packet{"10": packet("102", 2), "11": packet("101", 1)}})
		case pullByID:
			var keys pb.MessageKeys
			if proto.Unmarshal(p.Payload, &keys) != nil || !slices.Equal(keys.Ids, []string{"101"}) {
				t.Fatal(keys.Ids)
			}
			p.Payload = pack(t, &pb.MessageBatch{Messages: map[string]*pb.Message{"101": m("101", 1)}})
		default:
			t.Fatal(p.Command)
		}
		return pack(t, &p), nil
	})
	for _, wire := range [][]byte{
		frame(&pb.Packet{Command: 6000, PushId: "10", MorePushIds: []int64{10, 11, 11}}),
		frame(&pb.Packet{Command: 134, Payload: pack(t, &pb.ForwardBatch{Ids: []int64{101, 101, 102}, Last: m("102", 2)})}),
	} {
		rows, err := client.Receive(t.Context(), wire)
		if err != nil || len(rows) != 2 || rows[0].ID != "101" || rows[1].ID != "102" {
			t.Fatal(rows, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestReceiveLocalizesPushedCardAndSystem(t *testing.T) {
	prevDelay := localizeStaleRetryDelay
	localizeStaleRetryDelay = 5 * time.Millisecond
	t.Cleanup(func() { localizeStaleRetryDelay = prevDelay })

	frame := func(p *pb.Packet) []byte { return pack(t, &pb.Frame{Payload: pack(t, p)}) }
	cardBody := func(title, summary string) []byte {
		return pack(t, &pb.Card{Header: &pb.Header{Title: title}, Summary: summary})
	}
	sysBody := func(tmpl string) []byte {
		var b []byte
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendString(b, tmpl)
		return b
	}

	// 1. Pushed English card + system message localize via pullByID while preserving Mentioned & Position.
	var pulledIDs [][]string
	client := New(Account{ID: "11"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Command != pullByID {
			t.Fatalf("unexpected command %d", p.Command)
		}
		var keys pb.MessageKeys
		if err := proto.Unmarshal(p.Payload, &keys); err != nil {
			t.Fatal(err)
		}
		pulledIDs = append(pulledIDs, slices.Clone(keys.Ids))
		p.Command = ackCommand
		p.Payload = pack(t, &pb.MessageBatch{Messages: map[string]*pb.Message{
			"201": {
				Id: "201", Chat: "doc-bot", Sender: "bot-1", Kind: 14, Created: 1000, Updated: 1010,
				Body: cardBody("权限申请（外部）", "外部用户向你申请文档阅读权限"),
			},
			"202": {
				Id: "202", Chat: "group-1", Sender: "22", Kind: 6, Created: 1001, Position: 9,
				Body: sysBody("张三 置顶了一条消息"),
			},
		}})
		return pack(t, &p), nil
	})

	pushWire := frame(&pb.Packet{
		Command: PushMessages, PayloadType: 1,
		Payload: pack(t, &pb.Push{
			Messages: map[string]*pb.Message{
				"201": {
					Id: "201", Chat: "doc-bot", Sender: "bot-1", Kind: 14, Created: 1000, Updated: 1010, Position: 42,
					Body: cardBody("You have a pending request (external)", "The external user requests permission"),
				},
				"202": {
					Id: "202", Chat: "group-1", Sender: "22", Kind: 6, Created: 1001, Position: 9,
					Body: sysBody("Alice pinned a custom notice"),
				},
				"203": {
					Id: "203", Chat: "group-1", Sender: "22", Kind: 4, Created: 1002, Position: 10,
					Body: pack(t, &pb.Text{Text: "hello"}),
				},
			},
			Mentions: map[string]bool{"201": true},
		}),
	})
	rows, err := client.Receive(t.Context(), pushWire)
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if len(pulledIDs) != 1 || !slices.Contains(pulledIDs[0], "201") || !slices.Contains(pulledIDs[0], "202") || slices.Contains(pulledIDs[0], "203") {
		t.Fatalf("unexpected pullByID ids: %v", pulledIDs)
	}
	if !strings.Contains(rows[0].Content, "权限申请（外部）") || !rows[0].Mentioned || rows[0].Position != 42 {
		t.Fatalf("localized card lost fields: %+v", rows[0])
	}
	if !strings.Contains(rows[1].Content, "张三 置顶了一条消息") {
		t.Fatalf("localized system msg = %q", rows[1].Content)
	}
	if rows[2].Content != "hello" {
		t.Fatalf("text msg = %q", rows[2].Content)
	}

	// 2. Pure text push makes zero pullByID requests.
	pulledIDs = nil
	textWire := frame(&pb.Packet{
		Command: PushMessages, PayloadType: 1,
		Payload: pack(t, &pb.Push{Messages: map[string]*pb.Message{
			"204": {Id: "204", Chat: "group-1", Sender: "22", Kind: 4, Created: 1003, Position: 11, Body: pack(t, &pb.Text{Text: "plain"})},
		}}),
	})
	rows, err = client.Receive(t.Context(), textWire)
	if err != nil || len(rows) != 1 || len(pulledIDs) != 0 {
		t.Fatalf("text push should not call pullByID: rows=%+v err=%v pulled=%v", rows, err, pulledIDs)
	}

	// 3. pullByID failure falls back cleanly to original pushed card.
	failing := New(Account{ID: "11"}, func(context.Context, []byte) ([]byte, error) {
		return nil, errors.New("temporary gateway error")
	})
	cardOnlyWire := frame(&pb.Packet{
		Command: PushMessages, PayloadType: 1,
		Payload: pack(t, &pb.Push{Messages: map[string]*pb.Message{
			"205": {
				Id: "205", Chat: "doc-bot", Sender: "bot-1", Kind: 14, Created: 1005, Updated: 1020, Position: 50,
				Body: cardBody("You have a pending request (external)", "Fallback text"),
			},
		}}),
	})
	rows, err = failing.Receive(t.Context(), cardOnlyWire)
	if err != nil || len(rows) != 1 || !strings.Contains(rows[0].Content, "You have a pending request") {
		t.Fatalf("fallback failed: rows=%+v err=%v", rows, err)
	}

	// 4. Stale replica on first pullByID triggers one retry and delivers the fresh localized card.
	attempts := 0
	retryClient := New(Account{ID: "11"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		attempts++
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		updated := int64(1005)
		summary := "旧版本内容"
		if attempts >= 2 {
			updated = 1020
			summary = "你已同意该申请"
		}
		p.Command = ackCommand
		p.Payload = pack(t, &pb.MessageBatch{Messages: map[string]*pb.Message{
			"205": {
				Id: "205", Chat: "doc-bot", Sender: "bot-1", Kind: 14, Created: 1005, Updated: updated, Position: 50,
				Body: cardBody("权限申请（外部）", summary),
			},
		}})
		return pack(t, &p), nil
	})
	rows, err = retryClient.Receive(t.Context(), cardOnlyWire)
	if err != nil || len(rows) != 1 || attempts != 2 || !strings.Contains(rows[0].Content, "你已同意该申请") {
		t.Fatalf("stale retry failed: attempts=%d rows=%+v err=%v", attempts, rows, err)
	}
}
