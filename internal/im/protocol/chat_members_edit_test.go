package protocol

import (
	"context"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestChatMembersProtocol(t *testing.T) {
	var seenCmd int32
	var seenChat string
	var seenNeed bool
	var seenLimit int32

	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		if err := proto.Unmarshal(raw, &pkt); err != nil {
			t.Fatal(err)
		}
		seenCmd = pkt.Command
		b := pkt.Payload
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				t.Fatal("bad request tag")
			}
			b = b[n:]
			switch num {
			case 1:
				v, m := protowire.ConsumeString(b)
				if m < 0 {
					t.Fatal("bad chatId")
				}
				seenChat = v
				b = b[m:]
			case 2:
				v, m := protowire.ConsumeVarint(b)
				if m < 0 {
					t.Fatal("bad needChatters")
				}
				seenNeed = v != 0
				b = b[m:]
			case 5:
				v, m := protowire.ConsumeVarint(b)
				if m < 0 {
					t.Fatal("bad limit")
				}
				seenLimit = int32(v)
				b = b[m:]
			default:
				m := protowire.ConsumeFieldValue(num, typ, b)
				b = b[m:]
			}
		}

		// Build PullChatChattersResponse with 2 chatters, 1 group nickname, nextCursor=42.
		var resp []byte
		addChatter := func(id, name, url string) {
			mb, _ := proto.Marshal(&pb.Member{Id: id, Name: name, AvatarUrl: url})
			var entry []byte
			entry = protowire.AppendTag(entry, 1, protowire.BytesType)
			entry = protowire.AppendString(entry, id)
			entry = protowire.AppendTag(entry, 2, protowire.BytesType)
			entry = protowire.AppendBytes(entry, mb)
			resp = protowire.AppendTag(resp, 1, protowire.BytesType)
			resp = protowire.AppendBytes(resp, entry)
		}
		addChatter("201", "张三", "https://img.feishu.cn/a.png")
		addChatter("202", "李四", "")
		var nickEntry []byte
		nickEntry = protowire.AppendTag(nickEntry, 1, protowire.VarintType)
		nickEntry = protowire.AppendVarint(nickEntry, 202)
		nickEntry = protowire.AppendTag(nickEntry, 2, protowire.BytesType)
		nickEntry = protowire.AppendString(nickEntry, "老李")
		resp = protowire.AppendTag(resp, 7, protowire.BytesType)
		resp = protowire.AppendBytes(resp, nickEntry)
		resp = protowire.AppendTag(resp, 5, protowire.VarintType)
		resp = protowire.AppendVarint(resp, 42)
		resp = protowire.AppendTag(resp, 9, protowire.BytesType)
		resp = protowire.AppendString(resp, "off-2")

		return proto.Marshal(&pb.Packet{Command: ackCommand, PayloadType: 1, Cid: pkt.Cid, Payload: resp})
	})

	page, err := client.ChatMembers(t.Context(), "9001", 0, "", 150)
	if err != nil {
		t.Fatal(err)
	}
	if seenCmd != PullChatChatters || seenChat != "9001" || !seenNeed || seenLimit != 150 {
		t.Fatalf("unexpected request: cmd=%d chat=%q need=%v limit=%d", seenCmd, seenChat, seenNeed, seenLimit)
	}
	if page.NextCursor != 42 || page.NextOffset != "off-2" || len(page.Members) != 2 {
		t.Fatalf("unexpected page: %+v", page)
	}
	foundNick := false
	for _, m := range page.Members {
		if m.ID == "202" && m.Nickname == "老李" {
			foundNick = true
		}
	}
	if !foundNick {
		t.Fatalf("missing group nickname: %+v", page.Members)
	}
}

func TestEditMessageProtocol(t *testing.T) {
	var seenMsgID int64
	var seenKind int32
	var seenPlain string

	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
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
			switch num {
			case 1:
				v, m := protowire.ConsumeVarint(b)
				seenMsgID = int64(v)
				b = b[m:]
			case 3:
				v, m := protowire.ConsumeVarint(b)
				seenKind = int32(v)
				b = b[m:]
			case 4:
				cb, m := protowire.ConsumeBytes(b)
				b = b[m:]
				num2, _, n2 := protowire.ConsumeTag(cb)
				cb = cb[n2:]
				if num2 == 1 {
					rb, _ := protowire.ConsumeBytes(cb)
					var rich pb.Rich
					if err := proto.Unmarshal(rb, &rich); err != nil {
						t.Fatal(err)
					}
					seenPlain = rich.Plain
				}
			default:
				m := protowire.ConsumeFieldValue(num, typ, b)
				b = b[m:]
			}
		}
		body, _ := proto.Marshal(&pb.Text{Text: seenPlain})
		resp, _ := proto.Marshal(&pb.Receipt{
			Message: &pb.Message{
				Id:      "55555",
				Chat:    "9001",
				Kind:    4,
				Sender:  "100",
				Created: 1000,
				Updated: 1050,
				Body:    body,
			},
		})
		return proto.Marshal(&pb.Packet{Command: EditMessage, PayloadType: 1, Cid: pkt.Cid, Payload: resp})
	})

	chat := Chat{ID: "9001", SelfID: "100", Type: im.Group}
	orig := im.Message{ID: "55555", ChatID: "9001", From: "100", Direction: "out", Type: 4, Created: 1000, Content: "旧文本"}
	updated, err := client.Edit(t.Context(), chat, orig, "新文本")
	if err != nil {
		t.Fatal(err)
	}
	if seenMsgID != 55555 || seenKind != 4 || seenPlain != "新文本" {
		t.Fatalf("unexpected edit request: msg=%d kind=%d plain=%q", seenMsgID, seenKind, seenPlain)
	}
	if updated.Content != "新文本" || updated.Updated != 1050 {
		t.Fatalf("unexpected updated message: %+v", updated)
	}
}

func TestMentionAllEncoding(t *testing.T) {
	var sent pb.Send
	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var pkt pb.Packet
		_ = proto.Unmarshal(raw, &pkt)
		_ = proto.Unmarshal(pkt.Payload, &sent)
		resp, _ := proto.Marshal(&pb.Receipt{
			Message: &pb.Message{Id: "777", Chat: sent.Chat, Cid: sent.Cid, Sender: "100"},
		})
		return proto.Marshal(&pb.Packet{Command: PutMessage, PayloadType: 1, Cid: pkt.Cid, Payload: resp})
	})

	chat := Chat{ID: "9001", SelfID: "100", Type: im.Group}
	_, err := client.Post(t.Context(), chat, Draft{
		Key:  "k1",
		Text: "@所有人 @张三 集合",
		Mentions: []im.Mention{
			{Name: "所有人", UserID: "all"},
			{Name: "张三", UserID: "201"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sent.NotifyUsers) != 1 || sent.NotifyUsers[0] != 201 {
		t.Fatalf("NotifyUsers = %v, want [201]", sent.NotifyUsers)
	}
	rich := sent.GetContent().GetRich()
	if rich == nil || len(rich.Mentions) != 2 {
		t.Fatalf("expected 2 mention elements, got %+v", rich)
	}
	foundAll := false
	for _, id := range rich.Mentions {
		node := rich.Elements.Nodes[id]
		var prop pb.Mention
		if err := proto.Unmarshal(node.Property, &prop); err == nil && prop.User == "all" && prop.Label == "@所有人" {
			foundAll = true
		}
	}
	if !foundAll {
		t.Fatal("missing @all mention node")
	}
}
