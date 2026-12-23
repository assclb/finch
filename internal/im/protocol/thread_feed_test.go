package protocol

import (
	"context"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestFeedDecodesMsgThreadCards(t *testing.T) {
	// Build a raw entities.Thread payload for Feed unknown field 8.
	var thVal []byte
	thVal = protowire.AppendTag(thVal, 1, protowire.BytesType)
	thVal = protowire.AppendString(thVal, "7722311157826243533")
	thVal = protowire.AppendTag(thVal, 2, protowire.BytesType)
	thVal = protowire.AppendString(thVal, "7673555130737757165")
	thVal = protowire.AppendTag(thVal, 6, protowire.VarintType)
	thVal = protowire.AppendVarint(thVal, 1797991659)
	thVal = protowire.AppendTag(thVal, 7, protowire.BytesType)
	thVal = protowire.AppendString(thVal, "7722311157826243533")
	thVal = protowire.AppendTag(thVal, 8, protowire.BytesType)
	thVal = protowire.AppendString(thVal, "7722315373894225161")
	thVal = protowire.AppendTag(thVal, 9, protowire.VarintType)
	thVal = protowire.AppendVarint(thVal, 6)
	thVal = protowire.AppendTag(thVal, 11, protowire.VarintType)
	thVal = protowire.AppendVarint(thVal, 7)
	thVal = protowire.AppendTag(thVal, 19, protowire.BytesType)
	thVal = protowire.AppendString(thVal, "7722315373894225161")
	thVal = protowire.AppendTag(thVal, 20, protowire.VarintType)
	thVal = protowire.AppendVarint(thVal, 5)
	thVal = protowire.AppendTag(thVal, 21, protowire.VarintType)
	thVal = protowire.AppendVarint(thVal, 6)
	thVal = protowire.AppendTag(thVal, 22, protowire.VarintType)
	thVal = protowire.AppendVarint(thVal, 8) // 8 - 6 = 2 unread
	thVal = protowire.AppendTag(thVal, 24, protowire.BytesType)
	thVal = protowire.AppendString(thVal, "排查告警工单问题")

	var thEntry []byte
	thEntry = protowire.AppendTag(thEntry, 1, protowire.BytesType)
	thEntry = protowire.AppendString(thEntry, "7722311157826243533")
	thEntry = protowire.AppendTag(thEntry, 2, protowire.BytesType)
	thEntry = protowire.AppendBytes(thEntry, thVal)

	var feedUnk []byte
	feedUnk = protowire.AppendTag(feedUnk, 8, protowire.BytesType)
	feedUnk = protowire.AppendBytes(feedUnk, thEntry)

	replyBody, _ := proto.Marshal(&pb.Text{Text: "最新话题回复"})
	mainBody, _ := proto.Marshal(&pb.Text{Text: "群内普通消息"})

	feed := &pb.Feed{
		Cards: []*pb.Entry{
			{Id: "7722311157826243533", Type: FeedCardTypeMsgThread, Status: 1},
			{Id: "7673555130737757165", Type: 1, Status: 1},
		},
		Chats: map[string]*pb.Conversation{
			"7673555130737757165": {Id: "7673555130737757165", Name: "灭霸", Type: 2, Members: 5, Latest: "m-main", Position: 10},
		},
		Messages: map[string]*pb.Message{
			"m-main":              {Id: "m-main", Chat: "7673555130737757165", Kind: 4, Sender: "201", Created: 1797991000, Position: 10, Body: mainBody},
			"7722315373894225161": {Id: "7722315373894225161", Chat: "7673555130737757165", Kind: 4, Sender: "202", Created: 1797991659, Position: -3, Root: "7722311157826243533", Thread: "7722311157826243533", Body: replyBody},
		},
	}
	feed.ProtoReflect().SetUnknown(feedUnk)

	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		_ = proto.Unmarshal(raw, &p)
		payload, _ := proto.Marshal(feed)
		return proto.Marshal(&pb.Packet{Command: PullFeed, PayloadType: 1, Cid: p.Cid, Payload: payload})
	})

	box, err := client.List(t.Context(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(box.Chats) != 2 {
		t.Fatalf("expected 2 feed items (thread + group), got %d", len(box.Chats))
	}
	th := box.Chats[0]
	if th.ID != "thread:7722311157826243533" || th.ThreadFeed == nil {
		t.Fatalf("expected first item to be thread feed card, got %+v", th)
	}
	if th.Name != "排查告警工单问题" || th.Unread != 2 || th.ThreadFeed.ParentChatID != "7673555130737757165" || th.ThreadFeed.ParentName != "灭霸" || th.ThreadFeed.ReplyCount != 7 {
		t.Fatalf("unexpected thread feed metadata: chat=%+v tf=%+v", th, th.ThreadFeed)
	}
	if th.Last.ID != "7722315373894225161" || th.Last.Content != "最新话题回复" || th.Last.Type != 4 || th.Type != im.TopicGroup {
		t.Fatalf("unexpected thread last message: %+v", th.Last)
	}
}
