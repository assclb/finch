package storage_test

import (
	"finch/internal/im"
	"finch/internal/im/storage"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

func open(t testing.TB, path string) *storage.Store {
	t.Helper()
	s, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}
func msg(id string, created int64) im.Message {
	return im.Message{ID: id, ChatID: "c", Content: "收到", Type: 4, Created: created, Scope: "chat", Direction: "in"}
}
func save(t testing.TB, s *storage.Store, want int, ms ...im.Message) {
	t.Helper()
	if n, err := s.Save(ms); n != want || err != nil {
		t.Fatal(n, err)
	}
}

var chat = storage.Timeline{ChatID: "c"}

func TestEcho(t *testing.T) {
	s := open(t, ":memory:")
	local := msg("1", 10)
	local.Direction = "out"
	echo := msg("1", 11)
	echo.Position = 9
	peer := msg("2", 12)
	peer.Position = 10
	other := echo
	other.ChatID = "other"
	save(t, s, 4, local, echo, echo, local, peer, other)
	page, err := s.Page(chat, nil, 10)
	if err != nil || len(page.Messages) != 2 || page.Messages[0].Position != 9 || page.Messages[0].Direction != "out" {
		t.Fatal(page, err)
	}
	if min, max, err := s.Positions("c"); err != nil || min != 9 || max != 10 {
		t.Fatal(min, max, err)
	}
}

func TestBackfillAndTopic(t *testing.T) {
	s := open(t, ":memory:")
	a, b, c := msg("a", 20), msg("b", 20), msg("c", 20)
	b.Anchor, b.Scope = "root", "topic"
	save(t, s, 3, a, b, c)
	first, err := s.Page(chat, nil, 2)
	if err != nil || first.Older == nil || len(first.Messages) != 2 || first.Messages[0].ID != "b" || first.Messages[1].ID != "c" {
		t.Fatal(first, err)
	}
	save(t, s, 1, msg("old", 10))
	next, err := s.Page(chat, first.Older, 2)
	if err != nil || next.Older != nil || len(next.Messages) != 2 || next.Messages[0].ID != "old" || next.Messages[1].ID != "a" {
		t.Fatal(next, err)
	}
	for anchor, count := range map[string]int{"root": 1, "": 3, "none": 0} {
		p, err := s.Page(storage.Timeline{ChatID: "c", Anchor: &anchor}, nil, 10)
		if err != nil || len(p.Messages) != count {
			t.Fatal(anchor, p, err)
		}
	}
}

func TestRollbackAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.db")
	t.Run("insert", func(t *testing.T) {
		s := open(t, path)
		if n, err := s.Save([]im.Message{msg("1", 2), msg("", 4)}); err == nil || n != 0 {
			t.Fatal(n, err)
		}
		save(t, s, 1, msg("2", 3))
	})
	s := open(t, path)
	page, err := s.Page(chat, nil, 10)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].ID != "2" {
		t.Fatal(page, err)
	}
}

func TestConcurrentReplay(t *testing.T) {
	s := open(t, ":memory:")
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if _, err := s.Save([]im.Message{msg("one", 20)}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	p, err := s.Page(chat, nil, 10)
	if err != nil || len(p.Messages) != 1 {
		t.Fatal(p, err)
	}
}

func BenchmarkPage50(b *testing.B) {
	s := open(b, ":memory:")
	batch := make([]im.Message, 10000)
	for i := range batch {
		batch[i] = msg(strconv.Itoa(i), int64(i/3))
	}
	save(b, s, len(batch), batch...)
	b.ReportAllocs()
	for b.Loop() {
		page, err := s.Page(chat, nil, 50)
		if err != nil || len(page.Messages) != 50 {
			b.Fatal(err)
		}
	}
}

func TestChats(t *testing.T) {
	s := open(t, ":memory:")
	latest := msg("new", 9)
	other := msg("another", 8)
	other.ChatID = "d"
	older := msg("old", 5)
	older.ChatName = "产品组"
	older.ChatType = im.Group
	save(t, s, 3, latest, other, older)
	chats, err := s.Chats(1)
	if err != nil || len(chats) != 1 || chats[0].Name != "产品组" || chats[0].Type != 2 || chats[0].Last.ID != "new" {
		t.Fatal(chats, err)
	}
	echo := msg("another", 11)
	echo.ChatID = "d"
	echo.Position = 10
	save(t, s, 1, echo)
	chats, err = s.Chats(10)
	if err != nil || len(chats) != 2 || chats[0].ID != "d" || chats[1].ID != "c" {
		t.Fatal(chats, err)
	}
}

func TestRecallSurvivesPositionedEcho(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	original := msg("recalled", 20)
	original.Attachment = &im.Attachment{Key: "photo", Image: true}
	t.Run("recall", func(t *testing.T) {
		s := open(t, path)
		save(t, s, 1, original)
		removed := original
		removed.Removed = true
		if n, err := s.Sync([]im.Message{removed}); err != nil || n != 1 {
			t.Fatal(n, err)
		}
	})
	s := open(t, path)
	original.Position = 5
	save(t, s, 0, original)
	if n, err := s.Sync([]im.Message{original}); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	got, err := s.Get(original.ChatID, original.ID)
	if err != nil || !got.Removed || got.Attachment != nil || got.Content != "[消息已撤回]" {
		t.Fatal(got, err)
	}
}
