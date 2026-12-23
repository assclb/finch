package desktop

import (
	"testing"
	"time"
)

func TestReceiptPreservesCurrentWindow(t *testing.T) {
	s := &delayedReceipt{release: make(chan struct{})}
	s.allow = true
	a, tt := connected(t, s)
	waitJobs(t, a, tt, 0)
	p := a.people[a.active]
	p.draft = "第一条"
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	p.draft = "正在写第二条"
	a.chat.searching = true
	a.chat.find = "你好"
	a.toggleSelection(a.chat.messages[0])
	close(s.release)
	waitJobs(t, a, tt, 0)
	if p.draft != "正在写第二条" || !a.chat.searching || a.chat.find != "你好" || !a.selection.multi || len(a.selection.rows) != 1 {
		t.Fatal("receipt reset a newer draft, search or selection")
	}
	if _, err := a.db.Get("a", "delayed"); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchResetsWindowAndKeepsDraft(t *testing.T) {
	a, tt := screen(t)
	defer a.CloseMedia()
	p := a.people[a.active]
	p.draft = "留在原来的聊天"
	a.toggleSelection(a.chat.messages[0])
	a.selectPanel("会话附件")
	a.pane.query = "文件"
	a.choose("lin")
	tt.Frame()
	if a.pane.name != "" || a.pane.query != "" || a.pane.files != nil || a.selection.multi || a.selection.rows != nil || a.chat.jump != "" || a.chat.focused != "" {
		t.Fatal("state crossed chats")
	}
	if p.draft != "留在原来的聊天" {
		t.Fatal("draft lost")
	}
}
