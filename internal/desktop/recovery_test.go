package desktop

import (
	"context"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"golang.org/x/net/websocket"
)

func TestStreamReconnect(t *testing.T) {
	frame, err := os.ReadFile("../im/protocol/testdata/push.pb")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	server := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		if ws.Request().URL.Path == "/2" {
			_ = websocket.Message.Send(ws, frame)
			<-ctx.Done()
		}
	}))
	defer server.Close()
	client := protocol.New(protocol.Account{ID: "11"}, nil)
	attempts, online, offline, received := 0, 0, 0, 0
	readStream(ctx, client, nil, func(ctx context.Context) (*websocket.Conn, error) {
		attempts++
		return websocket.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/"+strconv.Itoa(attempts), "", server.URL)
	}, func(e streamEvent) error {
		if e.restored {
			online++
		}
		if e.problem != "" {
			offline++
		}
		if len(e.rows) > 0 {
			received += len(e.rows)
			cancel()
		}
		return nil
	})
	if attempts != 2 || online != 2 || offline != 1 || received != 2 {
		t.Fatal(attempts, online, offline, received)
	}
}

type positionedFeed struct {
	fakeService
	end        int32
	windows    []string
	incomplete bool
}

func (s *positionedFeed) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	box, err := s.fakeService.List(ctx, expected, token)
	box.Chats[0].Position = s.end
	return box, err
}
func positionedMessage(pos int32) im.Message {
	id := "pos-" + strconv.Itoa(int(pos))
	return im.Message{ChatID: "a", ChatType: im.Group, ID: id, Type: 4, Content: id, Position: int64(pos), Created: int64(1000 + pos), Direction: "in", Scope: "chat"}
}
func (s *positionedFeed) History(ctx context.Context, chat protocol.Chat, token string) (protocol.HistoryPage, error) {
	end := chat.Position
	if token != "" {
		s.windows = append(s.windows, token)
		n, err := strconv.Atoi(token)
		if err != nil {
			return protocol.HistoryPage{}, err
		}
		end = int32(n)
	}
	var page protocol.HistoryPage
	for pos := max(1, end-49); pos <= end; pos++ {
		if s.incomplete && pos == 6 {
			continue
		}
		page.Messages = append(page.Messages, positionedMessage(pos))
	}
	return page, nil
}
func TestRepairPushAndReconnect(t *testing.T) {
	s := &positionedFeed{end: 3, incomplete: true}
	a, tt := connected(t, s)
	waitJobs(t, a, tt, 0)
	tr := a.live.inbox["a"]
	if tr.covered != 3 {
		t.Fatal(tr.covered)
	}
	if err := a.applyPush([]im.Message{positionedMessage(9)}); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, a, tt, 0)
	if tr.covered != 3 || tr.gapProblem == "" {
		t.Fatal("skipped missing slot")
	}
	s.incomplete = false
	s.end = 9
	a.fetch("")
	waitJobs(t, a, tt, 0)
	if tr.covered != 9 || tr.gapProblem != "" || len(a.chat.messages) != 9 {
		t.Fatal(tr.covered, tr.gapProblem, len(a.chat.messages))
	}
	s.end = 116
	a.live.pushes = make(chan streamEvent, 2)
	a.live.pushes <- streamEvent{restored: true}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if tr.covered != 116 || strings.Join(s.windows, ",") != "9,9,59,109,116" || tr.last.Position != 116 {
		t.Fatal(tr.covered, s.windows, tr.last.Position)
	}
	for i := int32(1); i <= 116; i++ {
		if _, err := a.db.Get("a", positionedMessage(i).ID); err != nil {
			t.Fatal(i, err)
		}
	}
	if a.people["a"].unread != 0 {
		t.Fatal("replay incremented unread")
	}
}

func TestWakeSyncInterruptsReconnectBackoff(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	wake := make(chan struct{}, 1)
	attempts := make(chan int, 8)
	count := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		readStreamWithWake(ctx, protocol.New(protocol.Account{ID: "11"}, nil), nil, func(context.Context) (*websocket.Conn, error) {
			count++
			attempts <- count
			if count >= 4 {
				cancel()
			}
			return nil, context.DeadlineExceeded
		}, wake, func(streamEvent) error { return nil })
	}()
	// Wait for 1st failure (backoff=1s), then 2nd failure (backoff=2s), then 3rd failure (backoff=4s).
	// Immediately signal wake after 3rd attempt and verify 4th attempt runs within 300ms (not 4s!).
	for range 3 {
		select {
		case <-attempts:
		case <-time.After(4 * time.Second):
			t.Fatal("timed out waiting for backoff attempts")
		}
	}
	start := time.Now()
	wake <- struct{}{}
	select {
	case <-attempts:
		if time.Since(start) > 500*time.Millisecond {
			t.Fatalf("wake did not interrupt backoff quickly: %v", time.Since(start))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("4th attempt never ran after wake")
	}
	<-done
}

type zeroIndexedFeed struct {
	fakeService
	chats []protocol.Chat
	msgs  map[string][]im.Message
}

func (s *zeroIndexedFeed) List(context.Context, string, string) (protocol.Inbox, error) {
	return protocol.Inbox{Account: protocol.Account{ID: "me", Name: "本人", CanSend: true}, Chats: s.chats}, nil
}

func (s *zeroIndexedFeed) History(_ context.Context, chat protocol.Chat, token string) (protocol.HistoryPage, error) {
	end := chat.Position
	if token != "" {
		n, err := strconv.Atoi(token)
		if err != nil {
			return protocol.HistoryPage{}, err
		}
		end = int32(n)
	}
	if end == 0 && !chat.HasMessages && chat.Last.ID == "" && token == "" {
		return protocol.HistoryPage{}, nil
	}
	var out []im.Message
	for _, m := range s.msgs[chat.ID] {
		if m.Position >= int64(max(0, end-49)) && m.Position <= int64(end) {
			out = append(out, m)
		}
	}
	return protocol.HistoryPage{Messages: out}, nil
}

func TestPositionZeroChatLoadsAndAdvances(t *testing.T) {
	m0 := im.Message{ID: "first-0", ChatID: "p0", ChatType: im.Direct, Type: 4, Content: "第一条零号消息", Position: 0, Created: 1000, Direction: "in", Scope: "chat"}
	m1 := im.Message{ID: "second-1", ChatID: "p1", ChatType: im.Direct, Type: 4, Content: "零号原文", Position: 0, Created: 1000, Direction: "in", Scope: "chat"}
	m2 := im.Message{ID: "second-2", ChatID: "p1", ChatType: im.Direct, Type: 4, Content: "一号回复", Position: 1, Created: 1010, Direction: "out", Scope: "chat"}
	feed := &zeroIndexedFeed{
		chats: []protocol.Chat{
			{ID: "p0", Name: "仅零号消息", Type: im.Direct, SelfID: "me", Position: 0, HasMessages: true, Last: m0},
			{ID: "p1", Name: "零号加一号", Type: im.Direct, SelfID: "me", Position: 1, HasMessages: true, Last: m2},
			{ID: "empty", Name: "空会话", Type: im.Direct, SelfID: "me", Position: 0, HasMessages: false},
		},
		msgs: map[string][]im.Message{
			"p0": {m0},
			"p1": {m1, m2},
		},
	}
	a, tt := connected(t, feed)
	waitJobs(t, a, tt, 0)

	// 1. Chat with only position=0 message loads and renders without showing "暂无消息".
	if a.problem != "" || len(a.chat.messages) != 1 || a.chat.messages[0].ID != "first-0" || a.live.inbox["p0"].covered != 0 {
		t.Fatalf("pos=0 chat failed: problem=%q msgs=%+v covered=%d", a.problem, a.chat.messages, a.live.inbox["p0"].covered)
	}
	if !tt.HasText("第一条零号消息") || tt.HasText("暂无消息") {
		t.Fatal("pos=0 chat did not render first message")
	}

	// 2. Chat with position=0 and position=1 loads BOTH without position conflict.
	a.choose("p1")
	waitJobs(t, a, tt, 0)
	if a.problem != "" || len(a.chat.messages) != 2 || a.chat.messages[0].Position != 0 || a.chat.messages[1].Position != 1 || a.live.inbox["p1"].covered != 1 {
		t.Fatalf("pos=0,1 chat failed: problem=%q msgs=%+v covered=%d", a.problem, a.chat.messages, a.live.inbox["p1"].covered)
	}

	// 3. Truly empty chat loads cleanly and accepts a pushed pos=0 message (as well as offline pos=0 repair).
	a.choose("empty")
	waitJobs(t, a, tt, 0)
	trEmpty := a.live.inbox["empty"]
	if a.problem != "" || trEmpty.covered != 0 || len(a.chat.messages) != 0 {
		t.Fatalf("empty chat state wrong: problem=%q covered=%d msgs=%d", a.problem, trEmpty.covered, len(a.chat.messages))
	}
	pushed0 := im.Message{ID: "empty-0", ChatID: "empty", ChatType: im.Direct, Type: 4, Content: "开场白", Position: 0, Created: 2000, Direction: "in", Scope: "chat"}
	if err := a.applyPush([]im.Message{pushed0}); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, a, tt, 0)
	if trEmpty.covered != 0 || !trEmpty.chat.HasMessages || len(a.chat.messages) != 1 || a.chat.messages[0].ID != "empty-0" {
		t.Fatalf("empty chat after pos=0 push wrong: covered=%d hasMsgs=%v msgs=%+v", trEmpty.covered, trEmpty.chat.HasMessages, a.chat.messages)
	}
}
