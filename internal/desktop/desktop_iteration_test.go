package desktop

import (
	"context"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

func TestStartupNetworkRecovery(t *testing.T) {
	svc := &failingInbox{err: context.DeadlineExceeded}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	if !tt.HasText("2 秒后自动重试") || tt.HasText("请重试") || tt.HasText("没有匹配的会话") {
		t.Fatal("conflicting connection state")
	}
	snapshot(t, tt, "reconnect")
	if a.live.startupRetry.delay != 2*time.Second {
		t.Fatal("missing backoff")
	}
	svc.err = nil
	tt.Advance(time.Second)
	if !tt.HasText("1 秒后自动重试") || a.active != "" {
		t.Fatal("wrong countdown")
	}
	tt.Advance(time.Second)
	waitJobs(t, a, tt, 0)
	if a.active == "" || a.live.startupRetry != (inboxRetry{}) || !tt.HasText("测试工作群") {
		t.Fatal("failed to recover automatically")
	}
	svc.err = context.DeadlineExceeded
	a.RefreshInbox()
	waitJobs(t, a, tt, 0)
	if !a.live.startupRetry.due.IsZero() || !tt.HasText("测试工作群") {
		t.Fatal("a later refresh hid previous chats or retried")
	}
}

func TestStartupRetryPolicy(t *testing.T) {
	var r inboxRetry

	for _, seconds := range []int{2, 4, 8, 16, 30, 30} {
		r.update("http", 503)
		if r.delay != time.Duration(seconds)*time.Second {
			t.Fatal(r.delay)
		}
	}
	for _, result := range []string{"ok", "account", "read_only", "http", "invalid_data", "canceled", "other"} {
		r.update("dns", 0)
		r.update(result, 401)
		if r != (inboxRetry{}) {
			t.Fatal(result)
		}
	}
}

func TestDesktopMessageActions(t *testing.T) {
	svc := &emojiFeed{}
	a, tt := connected(t, svc)
	tt.SetSize(980, 650)
	waitJobs(t, a, tt, 0)
	if _, ok := tt.Find("最新消息回应"); !ok {
		t.Fatal("missing latest reactions")
	}
	more, ok := tt.Find("更多操作 dog")
	if !ok {
		t.Fatal("missing action menu")
	}
	tt.Move(more.X+8, more.Y+8)
	tt.Frame()
	snapshot(t, tt, "message-actions")
	a.prefs.Dark = true
	tt.Frame()
	snapshot(t, tt, "message-actions-dark")
	click(t, tt, "转发消息")
	if a.pane.name != "转发" || len(a.selection.rows) != 1 || len(svc.post) != 0 {
		t.Fatal("forward should wait for a recipient and confirmation")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pane.name != "" || len(a.selection.rows) != 0 {
		t.Fatal("forward not dismissed")
	}
	t1 := a.live.inbox[a.active]
	t1.updateSummary("dog", nil)
	tt.Frame()
	if _, ok := tt.Find("最新消息回应"); ok {
		t.Fatal("empty reaction summary visible")
	}
	t1.updateSummary("dog", []protocol.Reaction{{Kind: "HEART", Count: 1}})
	a.previewLast(t1, im.Message{ID: "next", ChatID: a.active, Content: "新消息", Created: 400})
	tt.Frame()
	if _, ok := tt.Find("最新消息回应"); ok {
		t.Fatal("reaction summary leaked to next message")
	}
}

func TestComposerGrowsInPlace(t *testing.T) {
	_, tt := screen(t)
	tt.SetSize(730, 520)
	click(t, tt, "输入消息")
	single, _ := tt.Find("输入消息")
	tt.Type("第一行")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行")
	tt.Frame()
	multi, ok := tt.Find("输入消息")
	send, _ := tt.Find("发送")
	if !ok || single.H >= multi.H || multi.X+multi.W > send.X || send.X+send.W > 730 {
		t.Fatalf("single %+v multi %+v send %+v", single, multi, send)
	}
	snapshot(t, tt, "multiline")
}
