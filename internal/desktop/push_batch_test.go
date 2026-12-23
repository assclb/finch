package desktop

import (
	"strings"
	"testing"

	"finch/internal/im"
)

func TestPushBatchProgress(t *testing.T) {
	s := &positionedFeed{end: 3}
	a, tt := connected(t, s)
	waitJobs(t, a, tt, 0)
	a.hidden = true
	a.prefs.Alerts = true
	alerts := 0
	a.Notify = func(_, _ string, _ func()) { alerts++ }
	tr := a.live.inbox["a"]
	batch := []im.Message{positionedMessage(6), positionedMessage(4), positionedMessage(5), positionedMessage(4)}
	for range 2 {
		if err := a.applyPush(batch); err != nil {
			t.Fatal(err)
		}
		waitJobs(t, a, tt, 0)
	}
	if tr.covered != 6 || tr.last.Position != 6 || len(s.windows) != 0 || len(a.chat.messages) != 6 || a.people["a"].unread != 3 || alerts != 3 {
		t.Fatal(tr.covered, tr.last.Position, s.windows, len(a.chat.messages), a.people["a"].unread, alerts)
	}
}

func TestPushRollbackAndRetry(t *testing.T) {
	a, tt := connected(t, &positionedFeed{end: 3})
	waitJobs(t, a, tt, 0)
	tr := a.live.inbox["a"]
	cold := positionedMessage(7)
	cold.ChatID = "b"
	batch := []im.Message{cold, positionedMessage(4), positionedMessage(5)}
	batch[2].Direction = "invalid"
	if err := a.applyPush(batch); err == nil {
		t.Fatal("invalid batch accepted")
	}
	if tr.chat.Position != 3 || tr.covered != 3 || tr.last.Position != 3 || a.live.inbox["b"].last.ID != "" || a.chats[0].ID != "a" || a.people["b"].unread != 0 || a.live.pending != 0 {
		t.Fatal("failed commit changed UI or cursor")
	}
	if _, err := a.db.Get("a", batch[1].ID); err == nil {
		t.Fatal("partial batch committed")
	}
	batch[2].Direction = "in"
	conflict := batch[2]
	conflict.ID = batch[1].ID
	if err := a.applyPush([]im.Message{batch[1], conflict}); err == nil || tr.covered != 3 {
		t.Fatal("one ID advanced two positions")
	}
	if err := a.applyPush(batch); err != nil {
		t.Fatal(err)
	}
	if tr.covered != 5 || a.people["b"].unread != 1 || len(a.chat.messages) != 5 {
		t.Fatal("retry failed")
	}
}

func TestFirstHistoryGap(t *testing.T) {
	s := &positionedFeed{end: 54, incomplete: true}
	a, tt := connected(t, s)
	waitJobs(t, a, tt, 0)
	tr := a.live.inbox["a"]
	if tr.covered != 5 || tr.gapProblem == "" || len(s.windows) != 1 {
		t.Fatal(tr.covered, tr.gapProblem, s.windows)
	}
	s.incomplete = false
	a.fetch("")
	waitJobs(t, a, tt, 0)
	if tr.covered != 54 || tr.gapProblem != "" || len(a.chat.messages) != 50 {
		t.Fatal(tr.covered, tr.gapProblem, len(a.chat.messages))
	}
	if _, err := a.db.Get("a", positionedMessage(6).ID); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryConflictingPositions(t *testing.T) {
	first, second := positionedMessage(4), positionedMessage(5)
	conflict := second
	conflict.ID = first.ID
	another := first
	another.ID = "another"
	otherChat := second
	otherChat.ChatID = "b"
	for _, batch := range [][]im.Message{{first, conflict}, {first, second, another}, {first, otherChat}} {
		if n, err := historyCoverage("a", batch, 3, 5); err == nil || n != 3 {
			t.Fatal(n, err)
		}
	}
	if n, err := historyCoverage("a", []im.Message{second, first, first}, 3, 5); err != nil || n != 5 {
		t.Fatal(n, err)
	}
}

func TestPreviewKeepsHistory(t *testing.T) {
	a, tt := connected(t, &positionedFeed{end: 3})
	waitJobs(t, a, tt, 0)
	m := positionedMessage(4)
	m.Content = strings.Repeat("飞🍃", 2048)
	m.Fragments = []im.Fragment{{Start: 0, End: 3, Heading: true}}
	m.Attachment = &im.Attachment{Key: "example"}
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []im.Message{a.chats[0].Last, a.live.inbox["a"].last} {
		if p.Content != strings.Repeat("飞🍃", 60)+"…" || p.Fragments != nil || p.Attachment != nil {
			t.Fatal("unbounded preview")
		}
	}
	full, err := a.db.Get("a", m.ID)
	if err != nil || full.Content != m.Content || len(full.Fragments) != 1 || full.Attachment == nil {
		t.Fatal("lost original", err)
	}
}

func TestTopicOnlyReplyDoesNotBumpChatOrOverwriteLast(t *testing.T) {
	a, tt := connected(t, &positionedFeed{end: 3})
	waitJobs(t, a, tt, 0)
	a.hidden = true
	a.prefs.Alerts = true
	alerts := 0
	a.Notify = func(_, _ string, _ func()) { alerts++ }

	// Seed chat "b" (second in list) with a real main-chat message.
	mainB := positionedMessage(1)
	mainB.ID, mainB.ChatID, mainB.Created, mainB.Content = "b-main", "b", 10, "群主消息"
	a.previewLast(a.live.inbox["b"], mainB)
	a.people["b"].setUnread(0)

	// Push a newer thread-only topic reply into chat "b" (not mentioning us).
	reply := im.Message{
		ID:         "b-topic-reply",
		ChatID:     "b",
		ChatType:   im.Group,
		Scope:      "topic",
		Anchor:     "thread-1",
		Root:       "b-main",
		Parent:     "b-main",
		ThreadID:   "thread-1",
		ThreadOnly: true,
		Position:   0,
		Created:    999,
		Direction:  "in",
		From:       "201",
		Type:       4,
		Content:    "话题里的回复",
	}
	if err := a.applyPush([]im.Message{reply}); err != nil {
		t.Fatal(err)
	}
	if a.chats[0].ID != "a" {
		t.Fatalf("topic-only reply bumped chat b to top: %+v", a.chats[0].ID)
	}
	if a.live.inbox["b"].last.ID != "b-main" || a.live.inbox["b"].last.Content != "群主消息" {
		t.Fatalf("topic-only reply overwrote sidebar last message: %+v", a.live.inbox["b"].last)
	}
	if a.people["b"].unread != 0 || alerts != 0 {
		t.Fatalf("topic-only reply caused false unread=%d or alerts=%d", a.people["b"].unread, alerts)
	}

	// Mentioning us inside a topic reply promotes a participated thread card and alerts without polluting chat b.
	mentionReply := reply
	mentionReply.ID, mentionReply.Created, mentionReply.Mentioned = "b-topic-at", 1000, true
	if err := a.applyPush([]im.Message{mentionReply}); err != nil {
		t.Fatal(err)
	}
	if a.chats[0].ID != "thread:thread-1" || a.live.inbox["b"].last.ID != "b-main" || a.people["b"].unread != 0 || alerts != 1 {
		t.Fatalf("topic @mention behaved unexpectedly: top=%s last=%s bUnread=%d alerts=%d", a.chats[0].ID, a.live.inbox["b"].last.ID, a.people["b"].unread, alerts)
	}
}
