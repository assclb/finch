package protocol

import (
	"context"
	"slices"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
)

func TestChatShortcuts(t *testing.T) {
	calls := 0
	c := New(Account{ID: "u"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		var req pb.ShortcutsRequest
		if proto.Unmarshal(raw, &p) != nil || p.Command != PullShortcuts || proto.Unmarshal(p.Payload, &req) != nil {
			t.Fatal("unexpected request")
		}
		calls++
		result := &pb.ShortcutsResponse{Version: 5}
		if calls == 1 {
			result.HasMore = true
			result.Shortcuts = []*pb.Shortcut{{Id: "b", Type: 1, Position: 3}, {Id: "file", Type: 3, Position: 2}}
		} else {
			if req.Position != 2 || req.Version != 5 {
				t.Fatal("wrong cursor")
			}
			result.Shortcuts = []*pb.Shortcut{{Id: "b", Type: 1}, {Id: "a", Type: 1}}
		}
		p.Command = ackCommand
		p.Payload = pack(t, result)
		return pack(t, &p), nil
	})
	ids, err := c.Shortcuts(t.Context())
	if err != nil || calls != 2 || !slices.Equal(ids, []string{"b", "a"}) {
		t.Fatal(ids, err)
	}
}

func TestThreadRootAndVisibleReplies(t *testing.T) {
	chat := Chat{ID: "group", Type: im.Group, SelfID: "u"}
	root, err := message(&pb.Message{Id: "root", Kind: 2, Chat: "group", Thread: "root", ThreadMessageType: 1}, chat)
	if err != nil || root.Scope != "topic" {
		t.Fatal(root, err)
	}
	v := &pb.Message{Id: "answer", Kind: 4, Root: root.ID, Thread: root.ThreadID, Chat: chat.ID, Position: 88}
	c := New(Account{ID: "u"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		var r pb.TopicRequest
		if proto.Unmarshal(raw, &p) != nil || p.Command != PullTopic || proto.Unmarshal(p.Payload, &r) != nil || !r.OnlyVisible || r.Thread != "root" || r.Chat != "group" || len(r.Positions) != 50 {
			t.Fatal("wrong thread request")
		}
		p.Command = ackCommand
		p.Payload = pack(t, &pb.TopicResponse{Thread: r.Thread, Chat: r.Chat, Messages: map[int32]*pb.Message{1: v}})
		return pack(t, &p), nil
	})
	rows, err := c.TopicReplies(t.Context(), chat, root)
	if err != nil || len(rows) != 1 || rows[0].Position != 0 || !rows[0].ThreadOnly || !rows[0].IsTopicReply() || rows[0].Root != "root" {
		t.Fatal(rows, err)
	}
	v.Root = "other"
	if _, err := c.TopicReplies(t.Context(), chat, root); err == nil {
		t.Fatal("accepted wrong root")
	}
}

func TestTopicSummaryOnlyUsesMatchingRoots(t *testing.T) {
	c := New(Account{ID: "u"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var packet pb.Packet
		var req pb.TopicSummariesRequest
		if proto.Unmarshal(raw, &packet) != nil || packet.Command != PullTopicSummaries || proto.Unmarshal(packet.Payload, &req) != nil || req.LastMessageCount != 5 || len(req.ThreadIds) != 2 {
			t.Fatal("invalid summaries request")
		}
		packet.Command = ackCommand
		packet.Payload = pack(t, &pb.TopicSummariesResponse{
			Threads: map[string]*pb.TopicInfo{
				"thread1": {Id: "thread1", Chat: "g", Root: "r1", ReplyCount: 2, LastPosition: 5},
				"thread2": {Id: "thread2", Chat: "another", Root: "r2"},
			},
			Excerpts: map[string]*pb.TopicExcerpt{"thread1": {Root: &pb.Message{Id: "r1"}, Replies: []*pb.Message{
				{Id: "c", Kind: 4, Thread: "thread1", Chat: "g", Root: "r1", Position: -3},
				{Id: "bad", Kind: 4, Thread: "thread1", Chat: "g", Root: "r1", Position: -5},
				{Id: "mixed", Kind: 4, Thread: "thread2", Chat: "g", Root: "r2"},
			}}},
		})
		return pack(t, &packet), nil
	})
	results, err := c.TopicSummaries(t.Context(), Chat{ID: "g", Type: im.Group, SelfID: "u"}, map[string]string{"thread1": "r1", "thread2": "r2"})
	v := results["r1"]
	if err != nil || len(results) != 1 || v.Last != 5 || v.Count != 2 || len(v.Replies) != 1 || v.Replies[0].ID != "c" || !v.Replies[0].ThreadOnly {
		t.Fatal(results, err)
	}
}

func TestFirstTopicReplyUsesPositionZero(t *testing.T) {
	chat := Chat{ID: "g", SelfID: "u", Type: im.Group}
	root := im.Message{ID: "root", ChatID: chat.ID, ThreadID: "t", Scope: "topic", ThreadReplies: 1}
	c := New(Account{ID: "u"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var packet pb.Packet
		var req pb.TopicRequest
		if proto.Unmarshal(raw, &packet) != nil || proto.Unmarshal(packet.Payload, &req) != nil || !slices.Equal(req.Positions, []int32{0}) {
			t.Fatalf("positions %v", req.Positions)
		}
		packet.Command = ackCommand
		packet.Payload = pack(t, &pb.TopicResponse{Thread: "t", Chat: "g", Messages: map[int32]*pb.Message{0: {Id: "reply", Chat: "g", Thread: "t", Position: -3, Kind: 4, Body: pack(t, &pb.Text{Text: "明天确认"})}}})
		return pack(t, &packet), nil
	})
	rows, err := c.TopicReplies(t.Context(), chat, root)
	if err != nil || len(rows) != 1 || rows[0].Content != "明天确认" || !rows[0].ThreadOnly || rows[0].Root != root.ID || rows[0].Position != 0 || rows[0].ThreadID != "t" {
		t.Fatal(rows, err)
	}
}

func TestTopicPositionSentinelIsScoped(t *testing.T) {
	chat := Chat{ID: "g", SelfID: "u", Type: im.Group}
	v := &pb.Message{Id: "m", Chat: "g", Position: -3, Kind: 4}
	if _, err := message(v, chat); err == nil {
		t.Fatal("accepted invalid main position")
	}
	v.Thread, v.Root = "t", "r"
	m, err := message(v, chat)
	if err != nil || !m.ThreadOnly || m.Position != 0 || m.Scope != "topic" {
		t.Fatal(m, err)
	}
	v.Position = -4
	if _, err := message(v, chat); err == nil {
		t.Fatal("accepted unknown sentinel")
	}
}

func TestQuoteAndThreadWithSameRoot(t *testing.T) {
	chat := Chat{ID: "g", Type: im.Group}
	root := &pb.Message{Id: "r", Kind: 2, Thread: "r", ReplyCount: 1, Position: 3967}
	v := &pb.Message{Id: "q", Kind: 4, Root: "r", Parent: "r", Thread: "r", Position: 3968}
	for _, item := range []*pb.Message{root, v} {
		m, err := message(item, chat)
		if err != nil || m.Scope != "chat" || m.Anchor != "" || m.Parent != item.Parent || m.Position != int64(item.Position) {
			t.Fatal(m, err)
		}
	}
	root.ThreadReplyCount = 1
	if m, err := message(root, chat); err != nil || m.Scope != "topic" || m.IsTopicReply() {
		t.Fatal(m, err)
	}
	chat.Thread = true
	if m, err := message(v, chat); err != nil || !m.IsTopicReply() {
		t.Fatal(m, err)
	}
	chat.Thread = false
	v.Position = -3
	if m, err := message(v, chat); err != nil || !m.IsTopicReply() || !m.ThreadOnly {
		t.Fatal(m, err)
	}
}
