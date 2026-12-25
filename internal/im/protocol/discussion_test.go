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
		if proto.Unmarshal(raw, &p) != nil || p.Command != PullTopic || proto.Unmarshal(p.Payload, &r) != nil || r.OnlyVisible || r.Thread != "root" || r.Chat != "group" || len(r.Positions) != 50 {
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

func TestQuotedMessagePromotedToTopicRoot(t *testing.T) {
	chat := Chat{ID: "g", Type: im.Group, SelfID: "u"}
	// Message q quoted earlier message r in main chat, then became its own topic root (thread=q, threadMsgType=1).
	qRaw := &pb.Message{Id: "q", Chat: "g", Kind: 2, Root: "r", Parent: "r", Thread: "q", Position: 800, ThreadMessageType: 1}
	q, err := message(qRaw, chat)
	if err != nil {
		t.Fatal(err)
	}
	if q.Scope != "topic" || q.Anchor != "q" || q.ThreadID != "q" || q.IsTopicReply() {
		t.Fatalf("quote promoted to topic root misclassified: %+v", q)
	}
	// TopicReplies must accept q as a valid root and pull its replies with OnlyVisible=false.
	reply := &pb.Message{Id: "rep-1", Chat: "g", Kind: 4, Root: "q", Parent: "q", Thread: "q", Position: -3, ThreadMessageType: 2}
	c := New(Account{ID: "u"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		var r pb.TopicRequest
		if proto.Unmarshal(raw, &p) != nil || p.Command != PullTopic || proto.Unmarshal(p.Payload, &r) != nil || r.OnlyVisible || r.Thread != "q" {
			t.Fatalf("unexpected pull topic request: %+v", r)
		}
		p.Command = ackCommand
		p.Payload = pack(t, &pb.TopicResponse{Thread: "q", Chat: "g", Messages: map[int32]*pb.Message{0: reply}})
		return pack(t, &p), nil
	})
	rows, err := c.TopicReplies(t.Context(), chat, q)
	if err != nil || len(rows) != 1 || rows[0].ID != "rep-1" || rows[0].Root != "q" || !rows[0].IsTopicReply() {
		t.Fatalf("TopicReplies on quoted topic root failed: rows=%+v err=%v", rows, err)
	}
	// Sync-to-chat topic reply (position > 0, threadMessageType=2) is still recognized as a topic reply.
	syncedRaw := &pb.Message{Id: "rep-sync", Chat: "g", Kind: 4, Root: "q", Parent: "q", Thread: "q", Position: 801, ThreadMessageType: 2}
	synced, err := message(syncedRaw, chat)
	if err != nil || synced.Scope != "topic" || !synced.IsTopicReply() || synced.ThreadOnly {
		t.Fatalf("synced topic reply misclassified: %+v err=%v", synced, err)
	}

	// TopicReplies must preserve SyncToChat position/visibility AND sort same-second replies by topic pos.
	orderedClient := New(Account{ID: "u"}, func(ctx context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		if err := proto.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		p.Command = ackCommand
		p.Payload = pack(t, &pb.TopicResponse{Thread: "q", Chat: "g", Messages: map[int32]*pb.Message{
			2: {Id: "rep-2", Chat: "g", Kind: 4, Root: "q", Parent: "q", Thread: "q", Position: 801, Created: 1000, ThreadMessageType: 2},
			0: {Id: "rep-0", Chat: "g", Kind: 4, Root: "q", Parent: "q", Thread: "q", Position: -3, Created: 1000, ThreadMessageType: 2},
			1: {Id: "rep-1", Chat: "g", Kind: 4, Root: "q", Parent: "q", Thread: "q", Position: -3, Created: 1000, ThreadMessageType: 2},
		}})
		return pack(t, &p), nil
	})
	ordered, err := orderedClient.TopicReplies(t.Context(), chat, q)
	if err != nil || len(ordered) != 3 {
		t.Fatalf("ordered topic replies failed: len=%d err=%v", len(ordered), err)
	}
	if ordered[0].ID != "rep-0" || ordered[1].ID != "rep-1" || ordered[2].ID != "rep-2" {
		t.Fatalf("same-second topic replies out of order: %v %v %v", ordered[0].ID, ordered[1].ID, ordered[2].ID)
	}
	if !ordered[0].ThreadOnly || ordered[2].ThreadOnly || ordered[2].Position != 801 {
		t.Fatalf("SyncToChat position/visibility corrupted: rep0=%+v rep2=%+v", ordered[0], ordered[2])
	}
}
