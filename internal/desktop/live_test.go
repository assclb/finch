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
	"github.com/egoist/mygo/ui"
)

type fakeService struct {
	allow bool
	keys  []string
	block chan struct{}
}

func (f *fakeService) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	return protocol.Inbox{Account: protocol.Account{ID: "me", Name: "本人", CanSend: f.allow}, Chats: []protocol.Chat{
		{ID: "a", Name: "测试工作群", Type: 2, SelfID: "me"}, {ID: "b", Name: "陈可", Type: 1, SelfID: "me"},
	}}, nil
}
func (f *fakeService) History(ctx context.Context, c protocol.Chat, token string) (protocol.HistoryPage, error) {
	if c.ID == "a" && f.block != nil {
		<-f.block
	}
	m := im.Message{ChatID: c.ID, ID: "msg" + c.ID + token, Content: "你好", Type: 4, Direction: "in", SenderName: "小安", Scope: "chat", Created: 20}
	next := "earlier"
	if token != "" {
		next = ""
		m.Created = 10
	}
	return protocol.HistoryPage{Messages: []im.Message{m}, Next: next}, nil
}
func (f *fakeService) Send(ctx context.Context, c protocol.Chat, key, parent, text string) (string, error) {
	f.keys = append(f.keys, key)
	if len(f.keys) == 1 {
		return "", errors.New("timeout")
	}
	return "om_confirmed", nil
}

func connected(t *testing.T, f Service) (*App, *ui.Tester) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := NewConnected(t.Context(), db, f)
	return a, ui.NewTester(a.View, 730, 520)
}

func waitJobs(t *testing.T, a *App, tt *ui.Tester, until int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for a.live.pending > until {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
}

func TestLateResultAndReadOnly(t *testing.T) {
	f := &fakeService{block: make(chan struct{})}
	a, tt := connected(t, f)
	for a.active == "" {
		select {
		case apply := <-a.live.done:
			a.live.pending--
			apply()
		case <-time.After(time.Second):
			t.Fatal("inbox timeout")
		}
	}
	a.choose("b")
	waitJobs(t, a, tt, 1)
	close(f.block)
	waitJobs(t, a, tt, 0)
	if a.active != "b" || len(a.chat.messages) != 1 || a.chat.messages[0].ChatID != "b" {
		t.Fatal(a.chat.messages)
	}
	a.people["b"].draft = "保留草稿"
	if err := a.send(time.Now()); !errors.Is(err, protocol.ErrReadOnly) || len(f.keys) > 0 {
		t.Fatal(err)
	}
	for _, s := range []string{"飞书 · 只读", "单聊", "刷新消息", "发送", "输入消息"} {
		r, ok := tt.Find(s)
		if !ok || r.X < 0 || r.X+r.W > 731 || r.Y+r.H > 521 {
			t.Errorf("%s %+v", s, r)
		}
	}
	click(t, tt, "加载更早消息")
	waitJobs(t, a, tt, 0)
	if len(a.chat.messages) != 2 || a.chat.messages[0].Created != 10 {
		t.Fatal(a.chat.messages)
	}
	m := a.chat.messages[1]
	m.Type = 6
	m.Content = "[消息已撤回]"
	if err := a.syncPage(a.live.inbox["b"], protocol.HistoryPage{Messages: []im.Message{m}}, ""); err != nil || a.chat.messages[1].Type != 6 {
		t.Fatal(err, a.chat.messages)
	}
}

func TestRetryAndSwitch(t *testing.T) {
	f := &fakeService{allow: true}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	p := a.people["a"]
	p.draft = "测试回复"
	p.reply = a.chat.messages[0]
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	a.send(time.Now())
	waitJobs(t, a, tt, 0)
	if len(f.keys) != 1 || p.draft != "" || p.reply.ID != "" || !tt.HasText("待确认") || len(a.chat.messages) != 1 {
		t.Fatal("false receipt")
	}
	snapshot(t, tt, "delivery-unknown")
	click(t, tt, "重发")
	if len(f.keys) != 1 || !tt.HasText("可能重复发送") {
		t.Fatal("retried before confirmation")
	}
	click(t, tt, "确认重发")
	a.choose("b")
	waitJobs(t, a, tt, 0)
	if len(f.keys) != 2 || f.keys[0] != f.keys[1] || p.draft != "" || p.reply.ID != "" || a.active != "b" {
		t.Fatal(f.keys, p, a.active)
	}
	w, err := a.db.Window(storage.Timeline{ChatID: "a"}, "")
	if err != nil || len(w.Messages) != 2 || w.Messages[1].ID != "om_confirmed" || w.Messages[1].Parent != "msga" {
		t.Fatal(err, w)
	}
}

func TestDiscardColdHistory(t *testing.T) {
	a, tt := connected(t, &fakeService{})
	waitJobs(t, a, tt, 0)
	a.people["a"].draft = "草稿"
	cached := &localAsset{ref: im.Attachment{Key: "copy", Size: 10}}
	draft := &localAsset{ref: im.Attachment{Key: "draft", Size: 5}}
	a.media.add(cached)
	a.media.add(draft)
	a.people["a"].attachments = []*localAsset{draft}
	m := a.chat.messages[0]
	m.Attachment = &im.Attachment{Key: "remote"}
	a.bindAsset(m, cached)
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("id%d", i)
		a.people[id] = &contact{name: id, members: 1}
		a.live.inbox[id] = &thread{chat: protocol.Chat{ID: id, Name: id, Type: 1, SelfID: "me"}}
		a.choose(id)
		waitJobs(t, a, tt, 0)
	}
	if len(a.media.remote) != 0 || a.media.used != 5 || a.media.items["draft"] != draft {
		t.Fatal("cold media or missing draft")
	}
	w, e := a.db.Window(storage.Timeline{ChatID: "a"}, "")
	if e != nil || len(w.Messages) != 0 || a.people["a"].draft != "草稿" || a.live.inbox["a"].loaded {
		t.Fatal(e, w)
	}
	a.choose("a")
	waitJobs(t, a, tt, 0)
	if len(a.chat.messages) != 1 || a.live.inbox["a"].next == "" {
		t.Fatal("cold reload failed")
	}
}

type expiredService struct {
	fakeService
	block chan struct{}
}

func (f *expiredService) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	if f.block != nil {
		<-f.block
	}
	return protocol.Inbox{}, protocol.ErrAccount
}

func TestAuthExpiredCallback(t *testing.T) {
	block := make(chan struct{})
	a, tt := connected(t, &expiredService{block: block})
	called := 0
	a.AuthExpired = func() { called++ }
	close(block)
	waitJobs(t, a, tt, 0)
	if called != 1 || !a.live.writeBlocked {
		t.Fatalf("called=%d blocked=%v", called, a.live.writeBlocked)
	}
	tt.Frame()
	if called != 1 {
		t.Fatal("expiry callback repeated")
	}
}
