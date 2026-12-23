package protocol

import (
	"context"
	"errors"
	"testing"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

func TestReactionGenericReceipt(t *testing.T) {
	for _, remove := range []bool{false, true} {
		writes, reads := 0, 0
		c := New(Account{ID: "me", CanSend: true}, func(ctx context.Context, b []byte) ([]byte, error) {
			var p pb.Packet
			if err := proto.Unmarshal(b, &p); err != nil {
				t.Fatal(err)
			}
			switch p.Command {
			case PutReaction, DeleteReaction:
				writes++
				if (p.Command == DeleteReaction) != remove {
					t.Fatal("wrong action")
				}
				p.Payload = nil
			case PullReactions:
				reads++
				var query pb.ReactionQuery
				if proto.Unmarshal(p.Payload, &query) != nil || len(query.Ids) != 1 || query.Ids[0] != "m" {
					t.Fatal("wrong message")
				}
				item := &pb.MessageReactions{Id: "m", Groups: []*pb.ReactionGroup{{Type: "OnIt", Count: 1, Chatters: []string{"other"}}, {Type: "OK", Count: 1, Chatters: []string{"me"}}}}
				// First read is stale. The group still exists when another person reacted.
				p.Payload = pack(t, &pb.ReactionList{Messages: []*pb.MessageReactions{item}, Mine: []*pb.MyReaction{{Id: "m", User: "me", Type: "OnIt", Cancelled: remove != (reads == 1)}}})
			default:
				t.Fatal("unexpected request")
			}
			p.Command = ackCommand
			return proto.Marshal(&p)
		})
		err := c.React(t.Context(), Chat{ID: "chat", SelfID: "me"}, "m", "OnIt", remove)
		if err != nil || writes != 1 || reads != 2 {
			t.Fatalf("remove=%t writes=%d reads=%d err=%v", remove, writes, reads, err)
		}
	}
}

func TestReactionInvalidReceipt(t *testing.T) {
	for name, mutate := range map[string]func(*pb.Packet){
		"wrong request":  func(p *pb.Packet) { p.Cid = "other" },
		"rejected":       func(p *pb.Packet) { p.Status = 2 },
		"wrong format":   func(p *pb.Packet) { p.PayloadType = 4 },
		"wrong response": func(p *pb.Packet) { p.Command = PullFeed },
	} {
		t.Run(name, func(t *testing.T) {
			c := New(Account{ID: "me", CanSend: true}, func(ctx context.Context, b []byte) ([]byte, error) {
				var p pb.Packet
				if proto.Unmarshal(b, &p) != nil || p.Command != PutReaction {
					t.Fatal("must not try to confirm invalid packet")
				}
				p.Command = ackCommand
				mutate(&p)
				return proto.Marshal(&p)
			})
			if err := c.React(t.Context(), Chat{ID: "c", SelfID: "me"}, "id", "OK", false); err == nil || errors.Is(err, ErrReactionUnconfirmed) {
				t.Fatal(err)
			}
		})
	}
}

func TestReactionReadbackRequiresEvidence(t *testing.T) {
	for _, remove := range []bool{true, false} {
		writes, reads := 0, 0
		c := New(Account{ID: "me", CanSend: true}, func(ctx context.Context, b []byte) ([]byte, error) {
			var p pb.Packet
			if proto.Unmarshal(b, &p) != nil {
				t.Fatal("bad request")
			}
			if IsReactionWrite(p.Command) {
				writes++
				p.Command, p.Payload = ackCommand, nil
			} else {
				reads++
				row := &pb.MessageReactions{Id: "m", Groups: []*pb.ReactionGroup{{Type: "OK", Count: 1, Users: []string{"other"}}}}
				if remove {
					row.Id = "unrelated"
				}
				p.Payload = pack(t, &pb.ReactionList{Messages: []*pb.MessageReactions{row}})
			}
			return proto.Marshal(&p)
		})
		err := c.React(t.Context(), Chat{ID: "c", SelfID: "me"}, "m", "OK", remove)
		if !errors.Is(err, ErrReactionUnconfirmed) || writes != 1 || reads != 3 {
			t.Fatal("incorrect confirmation", err, writes, reads)
		}
	}
}
