package preview_test

import (
	"errors"
	"testing"
	"time"

	"finch/internal/preview"
	"finch/internal/im"
	"finch/internal/im/protocol"
)

func TestRoundTrip(t *testing.T) {
	chat := protocol.Chat{ID: "group", Name: "讨论组", SelfID: preview.SelfID, Type: im.Group}
	stamp := time.Unix(1700000000, 0)
	draft := protocol.Draft{Key: "logical-id", Text: "消息内容", Parent: "origin"}
	m, err := preview.Post(chat, draft, stamp)
	if err != nil || m.ChatID != chat.ID || m.Content != draft.Text || m.ClientID != draft.Key || m.Parent != draft.Parent || m.Direction != "out" || m.Created != stamp.Unix() {
		t.Fatal(m, err)
	}
	replay, err := preview.Post(chat, draft, stamp)
	if err != nil || replay.ID != m.ID {
		t.Fatal("retry changed identity", err)
	}
	if err := preview.React(chat, m.ID, "HEART", false); err != nil {
		t.Fatal(err)
	}
	if err := preview.React(chat, m.ID, "HEART", true); err != nil {
		t.Fatal(err)
	}
	ids := []string{m.ID, "another"}
	if err := preview.MarkRead(chat, 0, ids); err != nil {
		t.Fatal(err)
	}
	for _, merge := range []bool{false, true} {
		result, err := preview.Forward(chat, ids, merge)
		if err != nil || merge && len(result) != 1 || !merge && len(result) != 2 {
			t.Fatal(result, err)
		}
	}
	removed, err := preview.Recall(m)
	if err != nil || !removed.Removed || removed.ID != m.ID || removed.Content == m.Content {
		t.Fatal(removed, err)
	}
	chat.SelfID = "other"
	if _, err = preview.Post(chat, draft, stamp); !errors.Is(err, protocol.ErrAccount) {
		t.Fatal(err)
	}
}

func TestHistoryAndMedia(t *testing.T) {
	at := time.Unix(1700000000, 0)
	history, err := preview.History(at)
	if err != nil || len(history) != 120 {
		t.Fatal(len(history), err)
	}
	positions := map[int64]bool{}
	for _, m := range history {
		if m.SenderName == "" || m.Position < 1 || m.Position > 120 || positions[m.Position] {
			t.Fatal("broken page", m.Position)
		}
		positions[m.Position] = true
	}
	chat := protocol.Chat{ID: "group", SelfID: preview.SelfID, Type: im.Group}
	f := im.Attachment{Key: "photo", Name: "cover.png", Image: true, Width: 96, Height: 60, Size: 1024}
	m, err := preview.Post(chat, protocol.Draft{Key: "media", Attachment: &f}, at)
	if err != nil || m.Attachment == nil || m.Attachment.Key != f.Key || m.Attachment.Name != f.Name {
		t.Fatal(m, err)
	}
}
