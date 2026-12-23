package desktop

import (
	"context"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type deliveryFeed struct {
	fakeService
	started chan string
	release chan struct{}
	failure error
}

func (s *deliveryFeed) Send(ctx context.Context, c protocol.Chat, key, parent, text string) (string, error) {
	select {
	case s.started <- key:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if s.release != nil {
		select {
		case <-s.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "", s.failure
}

func (s *deliveryFeed) key(t *testing.T) string {
	t.Helper()
	select {
	case key := <-s.started:
		return key
	case <-time.After(time.Second):
		t.Fatal("message was not submitted")
		return ""
	}
}

func serverText(key, id string) im.Message {
	return im.Message{ID: id, ClientID: key, From: "me", SenderName: "我", ChatID: "a", ChatType: 2, Type: 4, Content: "2", Scope: "chat", Direction: "out", Created: time.Now().Unix()}
}

func TestDeliveryPushBeforeTimeout(t *testing.T) {
	f := &deliveryFeed{fakeService: fakeService{allow: true}, started: make(chan string, 2), release: make(chan struct{}), failure: context.DeadlineExceeded}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	p := a.people["a"]
	for range 2 {
		p.draft = "2"
		click(t, tt, "发送")
		if p.draft != "" {
			t.Fatal("composer not cleared")
		}
	}
	first := f.key(t)
	if first == "" || len(f.started) != 0 || len(a.live.inbox["a"].outbox) != 2 {
		t.Fatal("queued writes ran out of order")
	}
	p.draft = "下一条"
	tt.Frame()
	snapshot(t, tt, "delivery-sending")
	m := serverText(first, "one")
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	second := f.key(t)
	if second == first {
		t.Fatal("two intentional sends shared a CID")
	}
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	if len(a.live.inbox["a"].outbox) != 1 {
		t.Fatal("replay settled the wrong send")
	}
	if err := a.applyPush([]im.Message{serverText(second, "two")}); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	waitJobs(t, a, tt, 0)
	if tt.HasText("待确认") || len(a.live.inbox["a"].outbox) != 0 || p.draft != "下一条" || len(a.chat.messages) != 3 || len(f.started) != 0 {
		t.Fatal("late error changed a confirmed send or new draft")
	}
	snapshot(t, tt, "delivery-confirmed")
}

func TestDeliveryUnknownThenPush(t *testing.T) {
	f := &fakeService{allow: true}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	p := a.people["a"]
	p.draft = "2"
	click(t, tt, "发送")
	waitJobs(t, a, tt, 0)
	if len(f.keys) != 1 || !tt.HasText("待确认") {
		t.Fatal("timeout must not resend")
	}
	key := f.keys[0]
	for i, mutate := range []func(*im.Message){
		func(m *im.Message) { m.ClientID = "" },
		func(m *im.Message) { m.ClientID = "another" },
		func(m *im.Message) { m.ChatID = "b" },
		func(m *im.Message) { m.From = "other" },
		func(m *im.Message) { m.Direction = "in" },
	} {
		m := serverText(key, number(i+1))
		mutate(&m)
		if err := a.applyPush([]im.Message{m}); err != nil {
			t.Fatal(err)
		}
		if len(a.live.inbox["a"].outbox) != 1 {
			t.Fatalf("unrelated message %d confirmed send", i)
		}
	}
	p.draft = "2"
	a.choose("b")
	waitJobs(t, a, tt, 0)
	if tt.HasText("待确认") {
		t.Fatal("leaked across conversations")
	}
	if err := a.applyPush([]im.Message{serverText(key, "match")}); err != nil {
		t.Fatal(err)
	}
	a.choose("a")
	waitJobs(t, a, tt, 0)
	if p.draft != "2" || tt.HasText("待确认") || len(f.keys) != 1 || len(a.live.inbox["a"].outbox) != 0 {
		t.Fatal("late push failed to reconcile or overwrote identical next draft")
	}
}

type readBackFeed struct {
	fakeService
	lists, reads int
}

func (s *readBackFeed) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	s.lists++
	box, err := s.fakeService.List(ctx, expected, token)
	if s.lists > 1 {
		box.Chats[0].Position = 2
	}
	return box, err
}
func (s *readBackFeed) History(ctx context.Context, chat protocol.Chat, token string) (protocol.HistoryPage, error) {
	s.reads++
	if chat.Position == 2 {
		return protocol.HistoryPage{Messages: []im.Message{serverText(s.keys[0], "confirmed")}}, nil
	}
	return s.fakeService.History(ctx, chat, token)
}

func TestDeliveryHistoryReadBack(t *testing.T) {
	f := &readBackFeed{fakeService: fakeService{allow: true}}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	a.people["a"].draft = "2"
	click(t, tt, "发送")
	waitJobs(t, a, tt, 0)
	if f.lists != 2 || f.reads != 2 || len(f.keys) != 1 || len(a.chat.messages) != 2 || a.chat.messages[1].ID != "confirmed" || len(a.live.inbox["a"].outbox) != 0 {
		t.Fatalf("expected one write and a single check at the fresh position: lists %d reads %d writes %d", f.lists, f.reads, len(f.keys))
	}
}

func TestDeliveryRejectAndRemove(t *testing.T) {
	f := &deliveryFeed{fakeService: fakeService{allow: true}, started: make(chan string, 2), failure: protocol.ErrSendRejected}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	a.people["a"].draft = "2"
	click(t, tt, "发送")
	waitJobs(t, a, tt, 0)
	key := f.key(t)
	if !tt.HasText("发送失败") || tt.HasText("待确认") {
		t.Fatal("not a definite failure")
	}
	a.prefs.Dark = true
	tt.Frame()
	snapshot(t, tt, "delivery-failed")
	click(t, tt, "重发")
	waitJobs(t, a, tt, 0)
	if f.key(t) != key {
		t.Fatal("manual retry changed CID")
	}
	click(t, tt, "移除本地待发记录")
	if len(a.live.inbox["a"].outbox) > 0 || len(f.started) > 0 || len(a.chat.messages) != 1 {
		t.Fatal("did not remove local pending row")
	}
}
