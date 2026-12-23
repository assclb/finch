package storage_test

import (
	"finch/internal/im"
	"testing"
)

func TestEmbeddedResources(t *testing.T) {
	db := open(t, ":memory:")
	msg := im.Message{ChatID: "chat", ID: "post", Direction: "in", Type: 2, Scope: "chat", Content: "[图片][图片]", Fragments: []im.Fragment{
		{Photo: &im.Attachment{Key: "a", Image: true}}, {Photo: &im.Attachment{Key: "b", Image: true}},
	}}
	if _, err := db.Sync([]im.Message{msg}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Attachments("chat")
	if err != nil || len(rows) != 2 || rows[0].Attachment.Key != "a" || rows[1].Attachment.Key != "b" || !db.HasAttachment("b") {
		t.Fatal(rows, err)
	}
	msg.Removed = true
	if _, err := db.Sync([]im.Message{msg}); err != nil {
		t.Fatal(err)
	}
	if rows, err = db.Attachments("chat"); err != nil || len(rows) > 0 || db.HasAttachment("a") {
		t.Fatal(rows, err)
	}
}
