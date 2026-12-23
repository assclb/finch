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
