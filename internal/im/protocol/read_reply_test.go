package protocol

import (
	"context"
	"testing"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

func TestReadAcknowledgements(t *testing.T) {
	feed, history := fixture(t, "feed"), fixture(t, "history")
	var mutate func(*pb.Packet)
	c := New(Account{ID: "11"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		p.Payload = feed
		if p.Command == PullPositions {
			p.Payload = history
		}
		p.Command = 1
		if mutate != nil {
			mutate(&p)
		}
		return pack(t, &p), nil
	})
	box, err := c.List(t.Context(), "11", "")
	if err != nil || len(box.Chats) != 1 {
		t.Fatalf("feed ACK: %v", err)
	}
	page, err := c.History(t.Context(), box.Chats[0], "")
	if err != nil || len(page.Messages) != 2 {
		t.Fatalf("history ACK: %v", err)
	}
	for name, change := range map[string]func(*pb.Packet){
		"wrong operation": func(p *pb.Packet) { p.Command = PutMessage },
		"wrong request":   func(p *pb.Packet) { p.Cid = "other" },
		"status":          func(p *pb.Packet) { p.Status = 4 },
		"format":          func(p *pb.Packet) { p.PayloadType = 2 },
		"empty":           func(p *pb.Packet) { p.Payload = nil },
		"plain ACK":       func(p *pb.Packet) { p.Payload = []byte{8, 0} },
		"unrelated":       func(p *pb.Packet) { p.Payload = history },
	} {
		t.Run(name, func(t *testing.T) {
			mutate = change
			if _, err := c.List(t.Context(), "11", ""); err == nil {
				t.Fatal("accepted unrelated ACK")
			}
		})
	}
	mutate = func(p *pb.Packet) { p.Payload = []byte{8, 0} }
	if _, err = c.History(t.Context(), box.Chats[0], ""); err == nil {
		t.Fatal("empty history acknowledgement")
	}
	if err = c.call(t.Context(), PutMessage, &pb.Send{}, &pb.Receipt{}); err == nil {
		t.Fatal("accepted generic ACK for send")
	}
	if err = c.call(t.Context(), RecallMessage, &pb.RecallRequest{}, &pb.RecallResponse{}); err == nil {
		t.Fatal("accepted ACK for write")
	}
}
