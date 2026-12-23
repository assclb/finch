package query

import (
	"testing"

	"finch/internal/localapi"
	"finch/internal/im"
	"finch/internal/im/storage"
)

func openQueryTestStore(t *testing.T) *storage.Store {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	rows := []im.Message{
		{
			ChatID:     "c1",
			ID:         "m1",
			Created:    100,
			Type:       4,
			From:       "u1",
			SenderName: "林青",
			Content:    "请确认今晚发布清单",
			Direction:  "in",
			Scope:      "chat",
		},
		{
			ChatID:        "c1",
			ChatType:      im.Group,
			ID:            "m2",
			Created:       110,
			Type:          4,
			From:          "me",
			Content:       "已确认，准备灰度",
			Direction:     "out",
			Scope:         "topic",
			Anchor:        "m2",
			ThreadReplies: 1,
		},
		{
			ChatID:     "c1",
			ChatType:   im.Group,
			ID:         "m3",
			Created:    120,
			Type:       4,
			From:       "u1",
			SenderName: "林青",
			Content:    "收到，辛苦",
			Direction:  "in",
			Scope:      "topic",
			Anchor:     "m2",
			Root:       "m2",
			Parent:     "m2",
			ThreadOnly: true,
		},
		{
			ChatID:     "c2",
			ID:         "m4",
			Created:    130,
			Type:       4,
			From:       "u2",
			SenderName: "苏青",
			Content:    "未在列表中的私密消息",
			Direction:  "in",
			Scope:      "chat",
		},
	}
	if _, err := db.Sync(rows); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSnapshotQueries(t *testing.T) {
	db := openQueryTestStore(t)
	active := Chat{ID: "c1", Name: "研发群", Kind: 2, Unread: 2, Loaded: true, Last: 120}
	unloaded := Chat{ID: "c3", Name: "产品群", Kind: 2, Unread: 0, Loaded: false}
	snap := Snapshot{
		Store:       db,
		Mode:        "live",
		Status:      map[string]any{"push_online": true},
		Current:     Context{Active: &active, Topic: "m2"},
		Chats:       []Chat{active, unloaded},
		Names:       map[string]string{"c1": "研发群", "c3": "产品群"},
		Senders:     map[string]string{"u1": "林青"},
		ReceiptChat: "c1",
		Receipts:    map[string][2]int{"m2": {3, 1}},
	}

	// status & context
	st := snap.Run(localapi.Request{Command: "status"})
	if !st.OK || st.Scope != "desktop" || st.Mode != "live" {
		t.Fatalf("unexpected status reply: %+v", st)
	}
	ctxRep := snap.Run(localapi.Request{Command: "context"})
	if !ctxRep.OK || ctxRep.Scope != "desktop" {
		t.Fatalf("unexpected context reply: %+v", ctxRep)
	}

	// chats with unread filter and pagination
	unread := snap.Run(localapi.Request{Command: "chats", Unread: true, Limit: 10})
	chats, ok := unread.Data.([]Chat)
	if !unread.OK || !ok || len(chats) != 1 || chats[0].ID != "c1" {
		t.Fatalf("unexpected unread chats: %+v", unread)
	}
	paged := snap.Run(localapi.Request{Command: "chats", Limit: 1})
	if !paged.OK || paged.Next != "1" {
		t.Fatalf("expected next cursor '1', got %+v", paged)
	}

	// messages excludes topic-only replies in live mode and attaches receipts
	msgsRep := snap.Run(localapi.Request{Command: "messages", Limit: 10})
	if !msgsRep.OK || msgsRep.Scope != "local_cache" {
		t.Fatalf("unexpected messages reply: %+v", msgsRep)
	}
	data := msgsRep.Data.(map[string]any)
	rows := data["messages"].([]map[string]any)
	if len(rows) != 2 {
		t.Fatalf("expected 2 non-topic-only messages, got %d: %+v", len(rows), rows)
	}
	if rows[0]["message_id"] != "m1" || rows[1]["message_id"] != "m2" || rows[1]["read_count"] != 3 || rows[1]["unread_count"] != 1 {
		t.Fatalf("expected chronological rows [m1, m2] with receipts on m2, got %+v", rows)
	}

	// thread returns root + topic reply
	thRep := snap.Run(localapi.Request{Command: "thread", Limit: 10})
	if !thRep.OK {
		t.Fatalf("unexpected thread reply: %+v", thRep)
	}
	thData := thRep.Data.(map[string]any)
	thRows := thData["messages"].([]map[string]any)
	if len(thRows) != 1 || thRows[0]["message_id"] != "m3" {
		t.Fatalf("expected topic reply m3, got %+v", thRows)
	}

	// inspect single message
	insp := snap.Run(localapi.Request{Command: "inspect", ID: "m1"})
	if !insp.OK || insp.Data.(map[string]any)["sender"] != "林青" {
		t.Fatalf("unexpected inspect reply: %+v", insp)
	}

	// search respects live visible chat allowlist (c2 is hidden from snap.Names)
	srch := snap.Run(localapi.Request{Command: "search", Term: "发布", Limit: 10})
	hits := srch.Data.([]map[string]any)
	if !srch.OK || len(hits) != 1 || hits[0]["message_id"] != "m1" {
		t.Fatalf("unexpected search hits: %+v", srch)
	}
	hidden := snap.Run(localapi.Request{Command: "search", Term: "私密", Limit: 10})
	if !hidden.OK || len(hidden.Data.([]map[string]any)) != 0 {
		t.Fatalf("expected unlisted chat c2 to be filtered out in live mode, got %+v", hidden)
	}

	// error paths: unknown chat and uncached chat
	if rep := snap.Run(localapi.Request{Command: "messages", Chat: "missing", Limit: 5}); rep.OK || rep.Code != "unknown_chat" {
		t.Fatalf("expected unknown_chat error, got %+v", rep)
	}
	if rep := snap.Run(localapi.Request{Command: "messages", Chat: "c3", Limit: 5}); rep.OK || rep.Code != "not_cached" {
		t.Fatalf("expected not_cached error, got %+v", rep)
	}
}
