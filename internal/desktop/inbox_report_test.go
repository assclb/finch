package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

type failingInbox struct {
	fakeService
	err error
}

func (f *failingInbox) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	if f.err != nil {
		return protocol.Inbox{}, f.err
	}
	return f.fakeService.List(ctx, expected, token)
}

func TestInboxRetryStatus(t *testing.T) {
	f := &failingInbox{err: fmt.Errorf("privateURL: %w", context.DeadlineExceeded)}
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := NewConnected(t.Context(), db, f)
	var reports []string
	a.ReportInbox = func(report InboxReport) error { reports = append(reports, report.String()); return nil }
	tt := ui.NewTester(a.View, 730, 520)
	waitJobs(t, a, tt, 0)
	if !tt.HasText("会话列表请求超时") || tt.HasText("privateURL") || !tt.HasText("连接异常") {
		t.Fatalf("unhelpful or unsafe message: %q", a.live.problem)
	}
	f.err = nil
	click(t, tt, "重新连接")
	waitJobs(t, a, tt, 0)
	if a.live.problem != "" || a.active == "" || len(a.chats) != 2 {
		t.Fatalf("retry failed: %q", a.live.problem)
	}
	f.err = errors.New("privateURL")
	a.list("privateCursor")
	waitJobs(t, a, tt, 0)
	if len(a.chats) != 2 || strings.Contains(a.live.problem, "private") || a.live.problem == "" {
		t.Fatal("failed page discarded chats or exposed private details")
	}
	if len(reports) != 3 || !strings.Contains(reports[0], "result=timeout") || !strings.Contains(reports[1], "result=ok") || !strings.Contains(reports[2], "page=next") || strings.Contains(strings.Join(reports, " "), "private") {
		t.Fatal(reports)
	}
}
