package storage

import (
	"testing"

	"finch/internal/im"
)

func TestTopicPreviewsBatchesAndFiltersRemovedBeforeLimit(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	msgs := []im.Message{
		{ID: "r1", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 4, Created: 100, Position: 1, Scope: "chat", Content: "话题1"},
		{ID: "r1-1", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 4, Created: 101, Root: "r1", Parent: "r1", Scope: "topic", Anchor: "r1", Content: "回复1"},
		{ID: "r1-2", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 4, Created: 102, Root: "r1", Parent: "r1", Scope: "topic", Anchor: "r1", Content: "回复2"},
		{ID: "r1-3", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 4, Created: 103, Root: "r1", Parent: "r1", Scope: "topic", Anchor: "r1", Content: "回复3", Removed: true},
		{ID: "r1-4", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 4, Created: 104, Root: "r1", Parent: "r1", Scope: "topic", Anchor: "r1", Content: "回复4"},
		{ID: "r2", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 4, Created: 200, Position: 2, Scope: "chat", Content: "话题2"},
		{ID: "r2-1", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 4, Created: 201, Root: "r2", Parent: "r2", Scope: "topic", Anchor: "r2", Content: "二号回复"},
	}
	if _, err := store.Save(msgs); err != nil {
		t.Fatal(err)
	}

	got, err := store.TopicPreviews("g1", []string{"r1", "r2"}, "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got["r1"]) != 3 || got["r1"][0].ID != "r1-1" || got["r1"][1].ID != "r1-2" || got["r1"][2].ID != "r1-4" {
		t.Fatalf("expected 3 non-removed chronological replies for r1, got %+v", got["r1"])
	}
	if len(got["r2"]) != 1 || got["r2"][0].ID != "r2-1" {
		t.Fatalf("expected 1 reply for r2, got %+v", got["r2"])
	}
}

func TestQuotedMessageTopicRootDoesNotHijackQuotedMessage(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	orig := im.Message{ID: "orig", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 4, Created: 100, Position: 796, Scope: "chat", ThreadID: "orig", Content: "原始普通消息"}
	quotedRoot := im.Message{ID: "qroot", ChatID: "g1", ChatType: im.Group, Direction: "in", Type: 2, Created: 200, Position: 800, Root: "orig", Parent: "orig", Scope: "topic", Anchor: "qroot", ThreadID: "qroot", Content: "引用原消息后发起的话题"}
	rep1 := im.Message{ID: "rep1", ChatID: "g1", ChatType: im.Group, Direction: "out", Type: 4, Created: 300, Root: "qroot", Parent: "qroot", Scope: "topic", Anchor: "qroot", ThreadID: "qroot", ThreadOnly: true, Content: "话题里的第一条回复"}
	rep2 := im.Message{ID: "rep2", ChatID: "g1", ChatType: im.Group, Direction: "out", Type: 4, Created: 301, Root: "qroot", Parent: "qroot", Scope: "topic", Anchor: "qroot", ThreadID: "qroot", ThreadOnly: true, Content: "话题里的第二条回复"}
	if _, err := store.Save([]im.Message{orig, quotedRoot, rep1, rep2}); err != nil {
		t.Fatal(err)
	}

	counts, err := store.ReplyCounts("g1", []im.Message{orig, quotedRoot})
	if err != nil {
		t.Fatal(err)
	}
	if counts["orig"] != 0 || counts["qroot"] != 2 {
		t.Fatalf("unexpected reply counts: %+v", counts)
	}

	previews, err := store.TopicPreviews("g1", []string{"orig", "qroot"}, "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(previews["orig"]) != 0 || len(previews["qroot"]) != 2 {
		t.Fatalf("unexpected topic previews: %+v", previews)
	}

	origPage, _, err := store.TopicReplies("g1", "orig", nil)
	if err != nil || len(origPage.Messages) != 0 {
		t.Fatalf("orig should have 0 topic replies, got %+v err=%v", origPage.Messages, err)
	}
	qPage, _, err := store.TopicReplies("g1", "qroot", nil)
	if err != nil || len(qPage.Messages) != 2 {
		t.Fatalf("qroot should have 2 topic replies, got %+v err=%v", qPage.Messages, err)
	}
	// UnreadAnchor must skip thread_only hidden replies when anchoring main chat unreads.
	anchorID, err := store.UnreadAnchor("g1", 1)
	if err != nil || anchorID != "qroot" {
		t.Fatalf("UnreadAnchor should anchor to qroot (main timeline), got %q err=%v", anchorID, err)
	}
}
