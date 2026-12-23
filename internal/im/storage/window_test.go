package storage_test

import (
	"database/sql"
	"errors"
	"strconv"
	"testing"

	"finch/internal/im"
	"finch/internal/im/storage"
)

func TestChatWindow(t *testing.T) {
	s := open(t, ":memory:")
	batch := make([]im.Message, 10000)
	for i := range batch {
		batch[i] = msg(strconv.Itoa(i), int64(i/4))
	}
	batch[0].Content = "Finch 100%_"
	batch[9999].Parent = "0"
	other := msg("0", 10)
	other.ChatID = "other"
	other.Content = "different"
	save(t, s, len(batch)+1, append(batch, other)...)
	latest, err := s.Window(chat, "")
	if err != nil || len(latest.Messages) != 50 || !latest.Older || latest.Newer || latest.Parents["0"].Content != "Finch 100%_" {
		t.Fatal(err, latest.Parents)
	}
	middle, err := s.Window(chat, "5001")
	if err != nil || len(middle.Messages) != 100 || !middle.Older || !middle.Newer {
		t.Fatal(err)
	}
	for i, m := range middle.Messages {
		if m.ID != strconv.Itoa(4951+i) {
			t.Fatal(i, m)
		}
	}
	found, err := s.Window(storage.Timeline{ChatID: "c", Match: "finch 100%_"}, "")
	if err != nil || len(found.Messages) != 1 || found.Messages[0].ID != "0" {
		t.Fatal(found, err)
	}
	if _, err := s.Window(chat, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
