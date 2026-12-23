package storage_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"finch/internal/im"
	"finch/internal/im/storage"
)

func TestLegacyQuoteMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	s, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	root := msg("r", 1)
	root.ChatType, root.Position, root.ThreadID = im.Group, 3967, root.ID
	q := msg("q", 2)
	q.ChatType, q.Position, q.Scope = im.Group, 3968, "topic"
	q.Parent, q.Root, q.Anchor, q.ThreadID = root.ID, root.ID, root.ID, root.ID
	child := q
	child.ID, child.Position, child.ThreadOnly = "thread", 0, true
	separate := q
	separate.ID, separate.ThreadID, separate.Anchor = "other", "t", "t"
	save(t, s, 4, root, q, child, separate)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.Exec("PRAGMA user_version=0"); err != nil {
		t.Fatal(err)
	}
	if err = raw.Close(); err != nil {
		t.Fatal(err)
	}

	db := open(t, path)
	m, err := db.Get("c", q.ID)
	if err != nil || m.Scope != "chat" || m.Anchor != "" || m.Parent != q.Parent || m.Content != q.Content || m.Position != q.Position {
		t.Fatal(m, err)
	}
	counts, err := db.ReplyCounts("c", []im.Message{root})
	if err != nil || counts[root.ID] != 2 {
		t.Fatal(counts, err)
	}
	page, _, err := db.TopicReplies("c", root.ID, nil)
	if err != nil || len(page.Messages) != 2 || page.Messages[0].ID != child.ID || page.Messages[1].ID != separate.ID {
		t.Fatal(page, err)
	}
	// A new explicit topic reply can share all the serialized fields of an old quote.
	if _, err = db.Sync([]im.Message{q}); err != nil {
		t.Fatal(err)
	}
	again := open(t, path)
	if m, err = again.Get("c", q.ID); err != nil || !m.IsTopicReply() {
		t.Fatal(m, err)
	}
}
