package protocol

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

// Synthetic wire fixtures for core IM action packets.
func TestActionWire(t *testing.T) {
	for _, test := range []struct {
		msg proto.Message
		hex string
	}{
		{&pb.ReadRequest{Chat: "c", Ids: []string{"m"}, Position: 42}, "0a016312016d182a"},
		{&pb.Transmit{Chats: []string{"c"}, Id: "m", Cids: map[string]string{"c": "k"}}, "0a016312016d1a060a016312016b"},
		{&pb.Merge{Ids: []string{"m", "n"}, Chats: []string{"c"}, Cids: map[string]string{"c": "k"}, Locale: "zh_CN", Kind: 1}, "0a016d0a016e1201631a060a016312016b22057a685f434e4801"},
		{&pb.Reaction{Id: "m", Emoji: "OK"}, "0a016d12024f4b"},
	} {
		if got := fmt.Sprintf("%x", pack(t, test.msg)); got != test.hex {
			t.Fatal(got)
		}
	}
}
func TestActionReceipt(t *testing.T) {
	calls := 0
	c := New(Account{ID: "me", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		calls++
		switch p.Command {
		case PutTransmit:
			id := "ok"
			if calls > 1 {
				id = "-1"
			}
			p.Payload = pack(t, &pb.TransmitReceipt{Messages: map[string]*pb.Message{"c": {Id: id}}})
		case PutMerge:
			p.Payload = pack(t, &pb.MergeReceipt{Threads: map[string]*pb.ThreadReceipt{"t": {Chat: "c", Message: &pb.Message{Id: "merged"}}}})
		default:
			t.Fatal(p.Command)
		}
		return pack(t, &p), nil
	})
	chat := Chat{ID: "c", SelfID: "me"}
	ids, e := c.Forward(t.Context(), chat, []string{"a", "b", "c"}, false)
	if !errors.Is(e, ErrPacket) || len(ids) != 1 || calls != 2 {
		t.Fatal(ids, e, calls)
	}
	ids, e = c.Forward(t.Context(), chat, []string{"a", "b"}, true)
	if e != nil || len(ids) != 1 || ids[0] != "merged" {
		t.Fatal(ids, e)
	}
	c.user.CanSend = false
	if c.MarkRead(t.Context(), chat, 1, nil) != ErrReadOnly || c.React(t.Context(), chat, "a", "OK", false) != ErrReadOnly {
		t.Fatal("write accepted")
	}
}

func TestReadThroughAcceptsAckResponse(t *testing.T) {
	c := New(Account{ID: "me", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Command != PutReadMessages {
			t.Fatalf("cmd = %d, want %d", p.Command, PutReadMessages)
		}
		p.Command = ackCommand
		p.Payload = pack(t, &pb.ReadReceipt{Unread: 0, Position: 42})
		return pack(t, &p), nil
	})
	rem, err := c.ReadThrough(t.Context(), Chat{ID: "c", SelfID: "me"}, 42, nil)
	if err != nil || rem != 0 {
		t.Fatalf("ReadThrough with ACK failed: rem=%d err=%v", rem, err)
	}
}

func TestForwardAndRecallAcceptAckResponses(t *testing.T) {
	t.Run("transmit ack keyed by message id and channel", func(t *testing.T) {
		c := New(Account{ID: "me", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
			var p pb.Packet
			if err := proto.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			if p.Command != PutTransmit {
				t.Fatalf("cmd = %d, want %d", p.Command, PutTransmit)
			}
			var req pb.Transmit
			if err := proto.Unmarshal(p.Payload, &req); err != nil {
				t.Fatal(err)
			}
			p.Command = ackCommand
			p.Payload = pack(t, &pb.TransmitReceipt{
				Messages: map[string]*pb.Message{
					"new-msg-1": {Id: "new-msg-1", Channel: "c", Cid: req.Cids["c"]},
				},
			})
			return pack(t, &p), nil
		})
		ids, err := c.ForwardWithKeys(t.Context(), Chat{ID: "c", SelfID: "me"}, []string{"src-1"}, false, []string{"cid-1"})
		if err != nil || len(ids) != 1 || ids[0] != "new-msg-1" {
			t.Fatalf("ForwardWithKeys transmit ACK = (%v, %v)", ids, err)
		}
	})

	t.Run("merge ack keyed by message id and thread channel", func(t *testing.T) {
		c := New(Account{ID: "me", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
			var p pb.Packet
			if err := proto.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			if p.Command != PutMerge {
				t.Fatalf("cmd = %d, want %d", p.Command, PutMerge)
			}
			var req pb.Merge
			if err := proto.Unmarshal(p.Payload, &req); err != nil {
				t.Fatal(err)
			}
			p.Command = ackCommand
			p.Payload = pack(t, &pb.MergeReceipt{
				Threads: map[string]*pb.ThreadReceipt{
					"thread-1": {Message: &pb.Message{Id: "merged-99", Channel: "c", Cid: req.Cids["c"]}},
				},
			})
			return pack(t, &p), nil
		})
		ids, err := c.ForwardWithKeys(t.Context(), Chat{ID: "c", SelfID: "me"}, []string{"s1", "s2"}, true, []string{"cid-m"})
		if err != nil || len(ids) != 1 || ids[0] != "merged-99" {
			t.Fatalf("ForwardWithKeys merge ACK = (%v, %v)", ids, err)
		}
	})

	t.Run("empty forward ack is rejected", func(t *testing.T) {
		c := New(Account{ID: "me", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
			var p pb.Packet
			if err := proto.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			p.Command = ackCommand
			p.Payload = nil
			return pack(t, &p), nil
		})
		if _, err := c.ForwardWithKeys(t.Context(), Chat{ID: "c", SelfID: "me"}, []string{"s1"}, false, []string{"cid-1"}); !errors.Is(err, ErrPacket) {
			t.Fatalf("empty transmit ACK err = %v, want ErrPacket", err)
		}
		if _, err := c.ForwardWithKeys(t.Context(), Chat{ID: "c", SelfID: "me"}, []string{"s1", "s2"}, true, []string{"cid-m"}); !errors.Is(err, ErrPacket) {
			t.Fatalf("empty merge ACK err = %v, want ErrPacket", err)
		}
	})

	t.Run("mismatched message in forward ack is rejected", func(t *testing.T) {
		c := New(Account{ID: "me", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
			var p pb.Packet
			if err := proto.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			p.Command = ackCommand
			p.Payload = pack(t, &pb.TransmitReceipt{
				Messages: map[string]*pb.Message{
					"other-msg": {Id: "other-msg", Chat: "other-chat", Cid: "cid-1"},
				},
			})
			return pack(t, &p), nil
		})
		if _, err := c.ForwardWithKeys(t.Context(), Chat{ID: "c", SelfID: "me"}, []string{"s1"}, false, []string{"cid-1"}); !errors.Is(err, ErrPacket) {
			t.Fatalf("mismatched chat err = %v, want ErrPacket", err)
		}
	})

	t.Run("sole unambiguous message receipt without chat or cid", func(t *testing.T) {
		c := New(Account{ID: "me", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
			var p pb.Packet
			if err := proto.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			p.Command = ackCommand
			p.Payload = pack(t, &pb.TransmitReceipt{
				Messages: map[string]*pb.Message{
					"758000111": {Id: "758000111"},
				},
			})
			return pack(t, &p), nil
		})
		ids, err := c.ForwardWithKeys(t.Context(), Chat{ID: "c", SelfID: "me"}, []string{"src-1"}, false, []string{"cid-1"})
		if err != nil || len(ids) != 1 || ids[0] != "758000111" {
			t.Fatalf("sole unambiguous receipt = (%v, %v)", ids, err)
		}
	})

	t.Run("recall accepts ack response", func(t *testing.T) {
		c := New(Account{ID: "me", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
			var p pb.Packet
			if err := proto.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			if p.Command != RecallMessage {
				t.Fatalf("cmd = %d, want %d", p.Command, RecallMessage)
			}
			p.Command = ackCommand
			p.Payload = pack(t, &pb.RecallResponse{Message: "ok"})
			return pack(t, &p), nil
		})
		if err := c.Recall(t.Context(), im.Message{ID: "m1", From: "me", Direction: "out"}); err != nil {
			t.Fatalf("Recall with ACK failed: %v", err)
		}
	})
}
func TestFoldedChat(t *testing.T) {
	c := New(Account{ID: "me"}, func(_ context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		if proto.Unmarshal(raw, &p) != nil {
			t.Fatal()
		}
		switch p.Command {
		case PullFeed:
			var r pb.FeedRequest
			if proto.Unmarshal(p.Payload, &r) != nil {
				t.Fatal()
			}
			if r.Folder == 0 {
				p.Payload = pack(t, &pb.Feed{Cards: []*pb.Entry{{Id: "12", Type: 5}}, Next: 345})
			} else {
				if r.Folder != 12 {
					t.Fatal(r.Folder)
				}
				p.Payload = pack(t, &pb.Feed{Cards: []*pb.Entry{{Id: "c", Type: 1}}, Chats: map[string]*pb.Conversation{"c": {Id: "c", Name: "chat", Type: 2}}})
			}
		case PullChats:
			p.Payload = pack(t, &pb.ChatBatch{Chats: map[string]*pb.Conversation{"c": {Position: 99}}})
		default:
			t.Fatal(p.Command)
		}
		return pack(t, &p), nil
	})
	box, e := c.List(t.Context(), "me", "")
	if e != nil || box.Next != "345" || len(box.Chats) != 1 || box.Chats[0].ID != "c" {
		t.Fatal(box, e)
	}
	pos, e := c.LastPositions(t.Context(), []string{"c"})
	if e != nil || pos["c"] != 99 {
		t.Fatal(pos, e)
	}
}
func TestActionMediaBodies(t *testing.T) {
	voice := attachment(7, pack(t, &pb.Voice{Key: "aud", Size: 400, Duration: 500}))
	video := attachment(15, pack(t, &pb.Attachment{Key: "vid", Name: "clip.mp4", Mime: "video/mp4", Size: 1000}))
	if voice == nil || voice.Key != "aud" || video == nil || video.Name != "clip.mp4" {
		t.Fatal(voice, video)
	}
	raw := pack(t, &pb.Transcript{Name: "组", Messages: []*pb.Message{{Kind: 4, Sender: "同事", Body: pack(t, &pb.Text{Text: "请看文件"})}, {Kind: 11, Removed: true}}})
	if got := summary(11, raw); got != "[聊天记录] 组\n同事  请看文件\n[消息已撤回]" {
		t.Fatal(got)
	}
}
