package protocol

import (
	"context"
	"errors"
	"testing"

	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

func TestSendReceiptInAck(t *testing.T) {
	chat := Chat{ID: "room", SelfID: "me"}
	for _, test := range []struct {
		name   string
		change func(*pb.Message)
		want   error
	}{
		{"matched", func(*pb.Message) {}, nil},
		{"channel", func(m *pb.Message) { m.Channel, m.Chat = m.Chat, "" }, nil},
		{"different chat", func(m *pb.Message) { m.Chat = "other" }, ErrPacket},
		{"different sender", func(m *pb.Message) { m.Sender = "other" }, ErrPacket},
		{"different cid", func(m *pb.Message) { m.Cid = "other" }, ErrPacket},
		{"missing cid", func(m *pb.Message) { m.Cid = "" }, ErrPacket},
		{"no id", func(m *pb.Message) { m.Id = "" }, ErrPacket},
		{"zero id", func(m *pb.Message) { m.Id = "0" }, ErrPacket},
		{"rejected", func(m *pb.Message) { m.Id = "-1" }, ErrSendRejected},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := New(Account{ID: "me", CanSend: true}, func(ctx context.Context, raw []byte) ([]byte, error) {
				var p pb.Packet
				if err := proto.Unmarshal(raw, &p); err != nil {
					return nil, err
				}
				m := &pb.Message{Id: "server", Chat: "room", Sender: "me", Cid: "key"}
				test.change(m)
				p.Command = ackCommand
				p.Payload = pack(t, &pb.Receipt{Message: m})
				return proto.Marshal(&p)
			})
			id, err := c.Send(t.Context(), chat, "key", "", "2")
			if !errors.Is(err, test.want) || (err == nil) != (id == "server") {
				t.Fatal(id, err)
			}
		})
	}
}
