package protocol

import (
	"context"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
	"testing"
	"time"
)

func TestReaderLookupNeverWrites(t *testing.T) {
	detail := false
	reply := &pb.ReaderStates{States: map[string]*pb.ReaderState{
		"msg":       {Read: proto.Int32(3), Unread: proto.Int32(1), Readers: []string{"me", "a", "a", "b"}, Unreaders: []string{"b", "c"}},
		"missing":   {Read: proto.Int32(0)},
		"unrelated": {Read: proto.Int32(8), Unread: proto.Int32(0)},
	}}
	c := New(Account{ID: "me"}, func(_ context.Context, raw []byte) ([]byte, error) {
		var packet pb.Packet
		var req pb.ReadTargets
		if proto.Unmarshal(raw, &packet) != nil || packet.Command != 12 || proto.Unmarshal(packet.Payload, &req) != nil || req.Users != detail || req.Pairs[0].Chat != "chat" || req.Pairs[0].Id != "msg" {
			t.Fatal("expected only read-state lookup", packet.Command)
		}
		packet.Command = ackCommand
		packet.Payload = pack(t, reply)
		return proto.Marshal(&packet)
	})
	chat := Chat{ID: "chat", SelfID: "me"}
	rows, err := c.ReaderStates(t.Context(), chat, []string{"msg", "missing"}, false)
	if err != nil || len(rows) != 1 || rows["msg"].Read != 2 || rows["msg"].Unread != 1 || len(rows["msg"].Readers) > 0 {
		t.Fatal(rows, err)
	}
	detail = true
	rows, err = c.ReaderStates(t.Context(), chat, []string{"msg"}, true)
	if err != nil || len(rows["msg"].Readers) != 2 || len(rows["msg"].Unreaders) != 1 || rows["msg"].Unreaders[0] != "c" {
		t.Fatal(rows, err)
	}
	chat.Type = 1
	for _, read := range []int32{0, 1} {
		reply.States["msg"] = &pb.ReaderState{Read: proto.Int32(1 + read), Unread: proto.Int32(1 - read), Readers: []string{"me"}}
		rows, err = c.ReaderStates(t.Context(), chat, []string{"msg"}, true)
		if err != nil || rows["msg"].Read != int(read) || rows["msg"].Unread != int(1-read) || len(rows["msg"].Readers) != 0 {
			t.Fatal(rows, err)
		}
	}
	delete(reply.States, "msg")
	if _, err = c.ReaderStates(t.Context(), chat, []string{"msg"}, true); err == nil {
		t.Fatal("unrelated ACK accepted")
	}
	chat.SelfID = "other"
	if _, err = c.ReaderStates(t.Context(), chat, []string{"msg"}, true); err != ErrAccount {
		t.Fatal(err)
	}
}

func TestReaderNoticeIsMetadata(t *testing.T) {
	c := New(Account{ID: "me"}, nil)
	data := pack(t, &pb.ReaderNotice{Pairs: []*pb.ReadTargets_Pair{{Chat: "g", Id: "m"}, {Id: "bad"}}})
	wire, err := encodeFrame(&pb.Packet{Command: 41, PayloadType: 1, Payload: data}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	rows, err := c.receive(t.Context(), wire, nil, func(chat, id string) error {
		if chat != "g" || id != "m" {
			t.Fatal(chat, id)
		}
		n++
		return nil
	})
	if err != nil || len(rows) != 0 || n != 1 {
		t.Fatal(rows, n, err)
	}
}
