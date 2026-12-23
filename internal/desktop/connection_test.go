package desktop

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
)

type delayedReceipt struct {
	fakeTransfer
	release chan struct{}
}

func (s *delayedReceipt) List(ctx context.Context, id, token string) (protocol.Inbox, error) {
	box, err := s.fakeService.List(ctx, id, token)
	for i := range 8 {
		id := fmt.Sprintf("other%d", i)
		box.Chats = append(box.Chats, protocol.Chat{ID: id, Name: id, Type: im.Direct, SelfID: "me"})
	}
	return box, err
}
func (s *delayedReceipt) Send(context.Context, protocol.Chat, string, string, string) (string, error) {
	<-s.release
	return "delayed", nil
}
func (s *delayedReceipt) Post(context.Context, protocol.Chat, protocol.Draft) (string, error) {
	<-s.release
	return "delayed", nil
}

func TestReceiptAfterEviction(t *testing.T) {
	for _, kind := range []string{"text", "file", "topic"} {
		t.Run(kind, func(t *testing.T) {
			s := &delayedReceipt{release: make(chan struct{})}
			s.allow = true
			s.data = sampleImage(t, 100)
			a, tt := connected(t, s)
			t.Cleanup(a.CloseMedia)
			waitJobs(t, a, tt, 0)
			p := a.people["a"]
			switch kind {
			case "topic":
				a.openTopic(a.chat.messages[0])
				a.pane.topic.draft.Text = "hello"
				a.sendTopic()
			case "file":
				a.attach(nil, s.data, false)
				mediaIdle(t, a, tt)
			case "text":
				p.draft = "hello"
			}
			if kind != "topic" {
				if err := a.send(time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if a.live.pending != 1 {
				t.Fatal("no pending receipt")
			}
			for i := range 8 {
				a.choose(fmt.Sprintf("other%d", i))
				waitJobs(t, a, tt, 1)
			}
			close(s.release)
			waitJobs(t, a, tt, 0)
			w, err := a.db.Window(storage.Timeline{ChatID: "a"}, "")
			if err != nil || len(w.Messages) != 0 || len(a.media.remote) != 0 || a.media.used != 0 {
				t.Fatalf("late receipt revived %d messages and %d bytes of media: %v", len(w.Messages), a.media.used, err)
			}
			if p.draft != "" || len(p.attachments) != 0 || len(p.topicDrafts) != 0 || a.active != "other7" {
				t.Fatal("confirmed draft or wrong active conversation")
			}
		})
	}
}

type deniedRead struct {
	actionFeed
	calls int
}

func (s *deniedRead) ReadThrough(context.Context, protocol.Chat, int32, []string) (int, error) {
	s.calls++
	return 0, fmt.Errorf("read: %w", protocol.ErrReadOnly)
}

func TestReadOnlyStopsBatch(t *testing.T) {
	s := &deniedRead{}
	s.allow = true
	a, tt := connected(t, s)
	waitJobs(t, a, tt, 0)
	for _, id := range []string{"a", "b"} {
		a.people[id].unread = 1
		a.live.inbox[id].chat.Position = 1
	}
	a.markRead("")
	waitJobs(t, a, tt, 0)
	if s.calls != 1 || a.people["a"].unread != 1 || a.people["b"].unread != 1 {
		t.Errorf("read calls %d", s.calls)
	}
	a.list("")
	waitJobs(t, a, tt, 0)
	a.people["a"].draft = "still here"
	if !errors.Is(a.send(time.Now()), protocol.ErrReadOnly) {
		t.Error("write permission restored by inbox refresh")
	}
}

func TestColdRecall(t *testing.T) {
	s := &delayedReceipt{}
	a, tt := connected(t, s)
	waitJobs(t, a, tt, 0)
	m := im.Message{ID: "msgb", ChatID: "b", ChatType: im.Direct, Scope: "chat", Created: 20, Content: "[消息已撤回]", Type: im.SystemMessage, Removed: true, Direction: "in"}
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		a.choose("b")
		waitJobs(t, a, tt, 0)
		if len(a.chat.messages) != 1 || !a.chat.messages[0].Removed || a.chat.messages[0].Content == "你好" || !a.live.inbox["b"].last.Removed {
			t.Fatal("stale history resurrected recalled message")
		}
		for i := range 8 {
			a.choose(fmt.Sprintf("other%d", i))
			waitJobs(t, a, tt, 0)
		}
	}
}

type changingInbox struct {
	fakeService
	ready chan struct{}
	calls int
}

func (s *changingInbox) List(ctx context.Context, id, token string) (protocol.Inbox, error) {
	s.calls++
	if s.calls == 1 {
		<-s.ready
	}
	box, err := s.fakeService.List(ctx, id, token)
	if s.calls >= 2 {
		box.Chats = append(box.Chats, protocol.Chat{ID: "new", Name: "new", SelfID: "me", Type: im.Direct})
	}
	return box, err
}

func TestUnknownDuringList(t *testing.T) {
	s := &changingInbox{ready: make(chan struct{})}
	a, tt := connected(t, s)
	for range 3 {
		if err := a.applyPush([]im.Message{{ChatID: "new", ID: "one"}}); err != nil {
			t.Fatal(err)
		}
	}
	close(s.ready)
	waitJobs(t, a, tt, 0)
	if a.people["new"] == nil || s.calls != 2 {
		t.Fatal("inbox refreshes", s.calls)
	}
}

type recallInbox struct {
	fakeService
	removed bool
}

func (s *recallInbox) List(ctx context.Context, id, token string) (protocol.Inbox, error) {
	box, err := s.fakeService.List(ctx, id, token)
	if s.removed {
		for i, c := range box.Chats {
			box.Chats[i].Last = im.Message{ChatID: c.ID, ID: "msg" + c.ID, Created: 20, Removed: true, Direction: "in", Scope: "chat", Content: "stale"}
		}
	}
	return box, err
}

func TestInboxRecallBeforePush(t *testing.T) {
	s := &recallInbox{}
	a, tt := connected(t, s)
	waitJobs(t, a, tt, 0)
	s.removed = true
	a.list("")
	waitJobs(t, a, tt, 0)
	if len(a.chat.messages) != 1 || !a.chat.messages[0].Removed || a.chat.messages[0].Content != "[消息已撤回]" {
		t.Fatal("visible content survived recall")
	}
	if _, err := a.db.Get("b", "msgb"); err == nil {
		t.Fatal("loaded cold history")
	}
	a.choose("b")
	waitJobs(t, a, tt, 0)
	if len(a.chat.messages) != 1 || !a.chat.messages[0].Removed {
		t.Fatal("stale history after list recall")
	}
}
