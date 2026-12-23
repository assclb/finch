package desktop

import (
	"context"
	"sync"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"golang.org/x/net/websocket"
)

func TestDefaultAlertsEnabledAndSaved(t *testing.T) {
	a, tt := screen(t)
	if !a.Preferences().Alerts {
		t.Fatal("preview alerts should be enabled by default")
	}
	var saved []Preferences
	a.SavePreferences = func(p Preferences) { saved = append(saved, p) }
	tt.Frame()
	if len(saved) != 0 {
		t.Fatalf("unexpected initial save: %+v", saved)
	}
	click(t, tt, "偏好设置")
	click(t, tt, "关闭系统通知")
	if a.Preferences().Alerts {
		t.Fatal("alerts toggle did not turn off")
	}
	if len(saved) != 1 || saved[0].Alerts {
		t.Fatalf("expected save after toggle, got %+v", saved)
	}
	conn, _ := connected(t, &fakeService{})
	if !conn.Preferences().Alerts {
		t.Fatal("connected alerts should be enabled by default")
	}
}

func TestUnfocusedActiveChatNotifies(t *testing.T) {
	a, tt := connected(t, &fakeService{})
	waitJobs(t, a, tt, 0)
	focused := true
	a.WindowFocused = func() bool { return focused }
	var titles, bodies []string
	a.Notify = func(title, body string, _ func()) {
		titles = append(titles, title)
		bodies = append(bodies, body)
	}
	// Active chat while window is focused stays silent.
	first := im.Message{ID: "m1", ChatID: a.active, Created: 100, Position: 2, Scope: "chat", Direction: "in", Type: 4, Content: "hi"}
	if err := a.applyPush([]im.Message{first}); err != nil {
		t.Fatal(err)
	}
	if len(titles) != 0 {
		t.Fatalf("focused active chat should not notify: %v", titles)
	}
	// Active chat while user switched to another app must notify even without HidePreview.
	focused = false
	second := im.Message{ID: "m2", ChatID: a.active, Created: 101, Position: 3, Scope: "chat", Direction: "in", Type: 4, Content: "ping"}
	if err := a.applyPush([]im.Message{second}); err != nil {
		t.Fatal(err)
	}
	if len(titles) != 1 || bodies[0] != "收到一条新消息" {
		t.Fatalf("unfocused active chat did not notify: titles=%v bodies=%v", titles, bodies)
	}
}

type fakeStreamService struct {
	mu       sync.Mutex
	chats    []protocol.Chat
	pushes   chan []im.Message
	listCnt  int
	profiles map[string]protocol.Profile
}

func (s *fakeStreamService) List(context.Context, string, string) (protocol.Inbox, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCnt++
	out := make([]protocol.Chat, len(s.chats))
	copy(out, s.chats)
	return protocol.Inbox{Account: protocol.Account{ID: "self"}, Chats: out}, nil
}

func (s *fakeStreamService) Profiles(_ context.Context, ids []string) (map[string]protocol.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]protocol.Profile, len(ids))
	for _, id := range ids {
		if p, ok := s.profiles[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func (s *fakeStreamService) History(context.Context, protocol.Chat, string) (protocol.HistoryPage, error) {
	return protocol.HistoryPage{}, nil
}

func (s *fakeStreamService) Send(context.Context, protocol.Chat, string, string, string) (string, error) {
	return "", nil
}

func (s *fakeStreamService) ReadPush(ctx context.Context, _ *websocket.Conn, deliver func([]im.Message) error) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case batch := <-s.pushes:
			if err := deliver(batch); err != nil {
				return err
			}
		}
	}
}

func TestBackgroundPushNotifiesWithoutViewFrame(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	svc := &fakeStreamService{
		chats: []protocol.Chat{
			{ID: "chat-a", Name: "张三", Type: im.Direct, Position: 1},
			{ID: "chat-b", Name: "李四", Type: im.Direct, Position: 1},
		},
		pushes: make(chan []im.Message, 4),
	}

	// Emulate host main-thread dispatcher (Window.Update) while window is occluded (no View frames).
	mainCh := make(chan func(), 32)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for {
			select {
			case fn := <-mainCh:
				fn()
			case <-ctx.Done():
				return
			}
		}
	}()

	a := NewReconnectingSession(ctx, db, svc, func(context.Context) (*websocket.Conn, error) {
		return &websocket.Conn{}, nil
	})
	var mu sync.Mutex
	var gotTitle, gotBody string
	var gotBadge int
	notified := make(chan struct{}, 1)
	a.WindowFocused = func() bool { return false }
	a.Notify = func(title, body string, _ func()) {
		mu.Lock()
		gotTitle, gotBody = title, body
		mu.Unlock()
		select {
		case notified <- struct{}{}:
		default:
		}
	}
	a.SetBadge = func(n int) {
		mu.Lock()
		gotBadge = n
		mu.Unlock()
	}
	a.SetWake(func(fn func()) {
		select {
		case mainCh <- fn:
		case <-ctx.Done():
		}
	})

	// Wait until initial inbox loads and stream starts on main thread without rendering any View frame.
	deadline := time.Now().Add(3 * time.Second)
	for {
		ready := make(chan bool, 1)
		mainCh <- func() { ready <- len(a.live.inbox) == 2 && a.live.startStream == nil }
		if <-ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("initial inbox/stream did not start via Wake")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Deliver an inbound push while no View frame is ever drawn.
	svc.pushes <- []im.Message{{
		ID:        "bg-msg-1",
		ChatID:    "chat-b",
		Scope:     "chat",
		Direction: "in",
		Type:      4,
		Position:  2,
		Created:   200,
		Content:   "在吗",
	}}

	select {
	case <-notified:
	case <-time.After(3 * time.Second):
		t.Fatal("background push did not trigger notification while window was occluded")
	}
	syncCh := make(chan struct{})
	mainCh <- func() { close(syncCh) }
	<-syncCh

	mu.Lock()
	defer mu.Unlock()
	if gotTitle != "李四" || gotBody != "收到一条新消息" || gotBadge != 1 {
		t.Fatalf("got title=%q body=%q badge=%d", gotTitle, gotBody, gotBadge)
	}
}

func TestNewChatPushTriggersNoticeAfterRefresh(t *testing.T) {
	svc := &fakeStreamService{
		chats: []protocol.Chat{{ID: "a", Name: "已有会话", Type: im.Direct, Position: 1}},
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	var titles, bodies []string
	a.Notify = func(title, body string, _ func()) {
		titles = append(titles, title)
		bodies = append(bodies, body)
	}

	// Simulate server now including a brand-new conversation "new-chat".
	svc.mu.Lock()
	svc.chats = []protocol.Chat{
		{ID: "new-chat", Name: "王五", Type: im.Direct, Position: 1, Unread: 1},
		{ID: "a", Name: "已有会话", Type: im.Direct, Position: 1},
	}
	svc.mu.Unlock()

	msg := im.Message{ID: "first-1", ChatID: "new-chat", Created: 300, Position: 1, Scope: "chat", Direction: "in", Type: 4, Content: "你好"}
	if err := a.applyPush([]im.Message{msg}); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, a, tt, 0)

	if len(titles) != 1 || titles[0] != "王五" || bodies[0] != "收到一条新消息" {
		t.Fatalf("new chat push did not notify after refresh: titles=%v bodies=%v", titles, bodies)
	}
	if a.people["new-chat"] == nil || a.people["new-chat"].unread != 1 {
		t.Fatalf("unexpected unread for new chat: %+v", a.people["new-chat"])
	}

	// A subsequent inbox refresh (e.g. reconnect reconciliation) must not re-notify.
	a.RefreshInbox()
	waitJobs(t, a, tt, 0)
	if len(titles) != 1 {
		t.Fatalf("refresh re-notified existing chat: %v", titles)
	}
}

func TestNewDirectChatPushResolvesProfileName(t *testing.T) {
	svc := &fakeStreamService{
		chats:    []protocol.Chat{{ID: "a", Name: "已有会话", Type: im.Direct, Position: 1}},
		profiles: map[string]protocol.Profile{"peer-99": {Name: "机器人助手"}},
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	var titles []string
	a.Notify = func(title, _ string, _ func()) { titles = append(titles, title) }

	svc.mu.Lock()
	svc.chats = []protocol.Chat{
		{ID: "7668158920254393305", Name: "", Type: im.Direct, Position: 1, Unread: 1, Last: im.Message{ID: "bot-1", ChatID: "7668158920254393305", From: "peer-99", Direction: "in", Type: 4, Created: 300}},
		{ID: "a", Name: "已有会话", Type: im.Direct, Position: 1},
	}
	svc.mu.Unlock()

	msg := im.Message{ID: "bot-1", ChatID: "7668158920254393305", From: "peer-99", Created: 300, Position: 1, Scope: "chat", Direction: "in", Type: 4, Content: "测试"}
	if err := a.applyPush([]im.Message{msg}); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, a, tt, 0)
	if len(titles) != 1 || titles[0] != "机器人助手" {
		t.Fatalf("expected resolved profile title, got %v", titles)
	}
}

func TestInitialStreamConnectSkipsDuplicateInboxFetch(t *testing.T) {
	svc := &fakeStreamService{
		chats: []protocol.Chat{{ID: "a", Name: "已有会话", Type: im.Direct, Position: 1}},
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	svc.mu.Lock()
	afterInit := svc.listCnt
	svc.mu.Unlock()

	a.live.pushes = make(chan streamEvent, 4)
	a.live.pushes <- streamEvent{restored: true, initial: true}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	svc.mu.Lock()
	afterFirstConnect := svc.listCnt
	svc.mu.Unlock()
	if afterFirstConnect != afterInit {
		t.Fatalf("initial stream connect triggered duplicate inbox fetch: before=%d after=%d", afterInit, afterFirstConnect)
	}

	a.live.pushes <- streamEvent{restored: true, initial: false}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	svc.mu.Lock()
	afterReconnect := svc.listCnt
	svc.mu.Unlock()
	if afterReconnect != afterInit+1 {
		t.Fatalf("reconnect did not refresh inbox: before=%d after=%d", afterInit, afterReconnect)
	}
}

func TestTrimImagesClearsStickerPreviews(t *testing.T) {
	a, _ := screen(t)
	a.stickers.previews.entries = map[string]*thumbnail{
		"ready":   {pending: false},
		"pending": {pending: true},
	}
	a.TrimImages()
	if _, ok := a.stickers.previews.entries["ready"]; ok {
		t.Fatal("TrimImages did not clear ready sticker preview")
	}
	if _, ok := a.stickers.previews.entries["pending"]; !ok {
		t.Fatal("TrimImages removed in-flight sticker preview")
	}
}
