package desktop

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"finch/internal/localapi"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

func TestReaderRingTracksRecipientRatio(t *testing.T) {
	// Compare the painted arcs, including the five-of-six case. A fixed
	// half-circle would produce identical images for all three messages.
	read := 1
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Center().Background(white).Children(func() {
			readerRing(c, read, 6-read)
		})
	}, 32, 32)
	blue := func(n int) int {
		read = n
		tt.Frame()
		img := tt.Image()
		sum := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				r, _, b, _ := img.At(x, y).RGBA()
				sum += int(b) - int(r)
			}
		}
		return sum
	}
	small, half, large := blue(1), blue(3), blue(5)
	if !(small > 0 && small < half && half < large) {
		t.Fatal("expected increasing read progress", small, half, large)
	}
}

type receiptFeed struct {
	fakeService
	messageActions
	full, failed          atomic.Bool
	calls, details, marks atomic.Int32
}

func (f *receiptFeed) ReadThrough(context.Context, protocol.Chat, int32, []string) (int, error) {
	f.marks.Add(1)
	return 0, nil
}
func (f *receiptFeed) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	box, err := f.fakeService.List(ctx, expected, token)
	box.Chats[0].Unread = 4
	return box, err
}
func (f *receiptFeed) History(ctx context.Context, chat protocol.Chat, token string) (protocol.HistoryPage, error) {
	p, _ := f.fakeService.History(ctx, chat, token)
	m := outgoingMessage(chat, protocol.Draft{Text: "周五下午两点一起过一下新版设计。"}, "sent", time.Now())
	p.Messages = append(p.Messages, m)
	p.Next = ""
	return p, nil
}
func (f *receiptFeed) ReaderStates(_ context.Context, chat protocol.Chat, ids []string, users bool) (map[string]protocol.ReaderState, error) {
	f.calls.Add(1)
	if len(ids) != 1 || ids[0] != "sent" || chat.ID != "a" || f.failed.Load() {
		return nil, protocol.ErrPacket
	}
	s := protocol.ReaderState{Read: 2, Unread: 1}
	if users {
		f.details.Add(1)
		s.Readers = []string{"u1", "u2"}
		s.Unreaders = []string{"u3"}
	}
	if f.full.Load() {
		s.Read = 3
		s.Unread = 0
		s.Readers = []string{"u1", "u2", "u3"}
		s.Unreaders = nil
	}
	return map[string]protocol.ReaderState{"sent": s}, nil
}
func TestRecipientPanel(t *testing.T) {
	f := &receiptFeed{fakeService: fakeService{allow: true}}
	a, tt := connected(t, f)
	defer a.CloseMedia()
	tt.SetSize(1120, 690)
	a.members.people = map[string]protocol.Profile{"u1": {Name: "林小满"}, "u2": {Name: "陈一宁"}, "u3": {Name: "陆扬"}}
	waitJobs(t, a, tt, 0)
	waitJobs(t, a, tt, 0)
	if f.calls.Load() != 1 || f.details.Load() != 0 {
		t.Fatal("expected one counts-only lookup", f.calls.Load())
	}
	if _, ok := tt.Find("阅读详情 msga"); ok {
		t.Fatal("incoming receipt")
	}
	r := readLocal(t, a, localapi.Request{Command: "inspect", ID: "sent"})
	data := r.Data.(map[string]any)
	if data["read_count"] != 2 || data["unread_count"] != 1 {
		t.Fatal(data)
	}
	click(t, tt, "阅读详情 sent")
	waitJobs(t, a, tt, 0)
	if !tt.HasText("已读 2 人") || !tt.HasText("未读 1 人") || !tt.HasText("陈一宁") {
		t.Fatal(a.pane.details)
	}
	snapshot(t, tt, "readers")
	click(t, tt, "未读 1 人")
	if !tt.HasText("陆扬") {
		t.Fatal("unread tab")
	}
	tt.SetSize(730, 520)
	a.prefs.Dark = true
	tt.Frame()
	snapshot(t, tt, "unread")
	f.full.Store(true)
	a.live.pushes = make(chan streamEvent, 1)
	a.live.pushes <- streamEvent{readers: messageRef{"a", "sent"}}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if !tt.HasText("全部已读") {
		t.Fatal(a.pane.details)
	}
	f.failed.Store(true)
	click(t, tt, "刷新阅读详情")
	waitJobs(t, a, tt, 0)
	if !tt.HasText("暂时无法获取阅读详情") || tt.HasText("未读 0 人") {
		t.Fatal("failed lookup rendered as zero")
	}
	f.failed.Store(false)
	click(t, tt, "重新获取")
	waitJobs(t, a, tt, 0)
	click(t, tt, "关闭面板")
	if f.marks.Load() != 0 || a.people["a"].unread != 4 || a.pane.details.count != nil {
		t.Fatal("viewing recipients changed my read state", f.marks.Load(), a.people["a"].unread)
	}
}

func TestReaderRingDoesNotBlinkOnPushReconnectOrBackgroundError(t *testing.T) {
	f := &receiptFeed{fakeService: fakeService{allow: true}}
	a, tt := connected(t, f)
	defer a.CloseMedia()
	tt.SetSize(1120, 690)
	waitJobs(t, a, tt, 0)
	waitJobs(t, a, tt, 0)

	cur := a.chat.receipts.rows["sent"]
	if cur == nil || !cur.known || cur.read != 2 || cur.unread != 1 {
		t.Fatalf("expected initial known count (2/1), got %+v", cur)
	}

	// 1. Incoming readers push keeps the known ring intact while marking stale.
	a.live.pushes = make(chan streamEvent, 2)
	a.live.pushes <- streamEvent{readers: messageRef{"a", "sent"}}
	a.drainPushes()
	cur = a.chat.receipts.rows["sent"]
	if cur == nil || !cur.known || !cur.stale || cur.read != 2 || cur.unread != 1 {
		t.Fatalf("push should mark stale without clearing known ring: %+v", cur)
	}

	// 2. A failed background refresh preserves the last known ring instead of regressing to loading dots.
	f.failed.Store(true)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	cur = a.chat.receipts.rows["sent"]
	if cur == nil || !cur.known || cur.read != 2 || cur.unread != 1 {
		t.Fatalf("background error must not clear known ring: %+v", cur)
	}

	// 3. WebSocket reconnect keeps the known ring visible and refreshes smoothly in background.
	f.failed.Store(false)
	f.full.Store(true)
	a.live.pushes <- streamEvent{restored: true, initial: false}
	a.drainPushes()
	cur = a.chat.receipts.rows["sent"]
	if cur == nil || !cur.known || !cur.stale {
		t.Fatalf("reconnect reload must preserve known ring while scheduling refresh: %+v", cur)
	}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	cur = a.chat.receipts.rows["sent"]
	if cur == nil || !cur.known || cur.read != 3 || cur.unread != 0 || cur.stale {
		t.Fatalf("expected smooth update to all-read (3/0), got %+v", cur)
	}

	// 4. Already all-read messages are not needlessly re-queried on subsequent reconnects.
	callsBefore := f.calls.Load()
	a.chat.receipts.reload()
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if f.calls.Load() != callsBefore {
		t.Fatalf("expected 0 extra calls for already all-read message, got +%d", f.calls.Load()-callsBefore)
	}
}
