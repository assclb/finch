package protocol

import (
	"context"
	"slices"
	"testing"

	"finch/internal/im/protocol/pb"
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
