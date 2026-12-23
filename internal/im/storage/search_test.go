package storage_test

import (
	"finch/internal/im"
	"strconv"
	"strings"
	"testing"
)

func TestGlobalSearch(t *testing.T) {
	s := open(t, ":memory:")
	one := msg("same", 1)
	one.Content = strings.Repeat("早期群聊", 100) + "定位_100%"
	two := msg("same", 1)
	two.ChatID = "b"
	two.SenderName = "林小满"
	two.Type = im.ImageMessage
	two.Content = "[图片]"
	two.Attachment = &im.Attachment{Image: true, Name: "定位_100%.PNG"}
	save(t, s, 2, one, two)
	page, err := s.Search("  定位_100%  ", 0, nil, 1)
	if err != nil || page.Older == nil || len(page.Hits) != 1 || page.Hits[0].ChatID != "b" {
		t.Fatal(page, err)
	}
	page, err = s.Search("定位_100%", 0, page.Older, 1)
	if err != nil || page.Older != nil || len(page.Hits) != 1 || page.Hits[0].ChatID != "c" || !strings.Contains(page.Hits[0].Preview, "定位_100%") || len(page.Hits[0].Preview) > 100 {
		t.Fatal(page, err)
	}
	for _, q := range []string{".png", "林小满"} {
		page, err = s.Search(q, im.ImageMessage, nil, 10)
		if err != nil || len(page.Hits) != 1 || page.Hits[0].ChatID != "b" {
			t.Fatal(page, err)
		}
	}
	page, err = s.Search("定位_100%", im.FileMessage, nil, 10)
	if err != nil || len(page.Hits) != 0 {
		t.Fatal(page, err)
	}
	rev := s.Revision()
	two.Removed = true
	if _, err = s.Sync([]im.Message{two}); err != nil || s.Revision() == rev {
		t.Fatal("recall", err)
	}
	page, err = s.Search("定位", 0, nil, 10)
	if err != nil || len(page.Hits) != 1 || page.Hits[0].ChatID != "c" {
		t.Fatal(page, err)
	}
	if err = s.ForgetHistory("c"); err != nil {
		t.Fatal(err)
	}
	page, err = s.Search("定位", 0, nil, 10)
	if err != nil || len(page.Hits) != 0 {
		t.Fatal(page, err)
	}
}

func BenchmarkSearch10K(b *testing.B) {
	s := open(b, ":memory:")
	batch := make([]im.Message, 10000)
	for i := range batch {
		batch[i] = msg(strconv.Itoa(i), int64(i/3))
		batch[i].ChatID = "chat-" + strconv.Itoa(i%100)
		if i%400 == 0 {
			batch[i].Content = "快捷键的验收稿"
		}
	}
	save(b, s, len(batch), batch...)
	for b.Loop() {
		hits, err := s.Search("验收稿", 0, nil, 20)
		if err != nil || len(hits.Hits) != 20 {
			b.Fatal(err)
		}
	}
}
