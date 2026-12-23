package storage_test

import (
	"finch/internal/im"
	"testing"
)

func TestReplyCountsAcrossChats(t *testing.T) {
	db := open(t, ":memory:")
	root := msg("root", 1)
	reply := msg("child", 2)
	reply.Scope, reply.Anchor, reply.Root, reply.Parent = "topic", "thread-1", root.ID, root.ID
	removed := reply
	removed.ID, removed.Removed = "old", true
	other := reply
	other.ChatID = "other"
	save(t, db, 4, root, reply, removed, other)
	counts, err := db.ReplyCounts("c", []im.Message{root})
	if err != nil || len(counts) != 1 || counts[root.ID] != 1 {
		t.Fatal(counts, err)
	}
	page, parents, err := db.TopicReplies("c", root.ID, nil)
	if err != nil || len(page.Messages) != 2 || parents[root.ID].ID != root.ID {
		t.Fatal(page, parents, err)
	}
	if _, _, err = db.TopicReplies("c", "", nil); err == nil {
		t.Fatal("missing root returned all chats")
	}
}
