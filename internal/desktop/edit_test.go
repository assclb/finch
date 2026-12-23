package desktop

import (
	"testing"
	"time"

	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

func TestEditAndReaders(t *testing.T) {
	a, tt := screen(t)
	p := a.people["studio"]
	p.draft = "评审改到周三"
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	m := a.chat.messages[len(a.chat.messages)-1]
	a.bookmark(m)
	p.draft = "另一个草稿"
	p.reply = m
	tt.Frame()
	click(t, tt, "阅读详情 "+m.ID)
	click(t, tt, "模拟已读 陈一宁")
	tt.Frame()
	if !tt.HasText("已读 1 人    未读 6 人") {
		t.Fatal(p.readers)
	}
	snapshot(t, tt, "readers")
	click(t, tt, "模拟全部已读")
	tt.Frame()
	if len(p.readers[m.ID]) != 7 {
		t.Fatal(p.readers)
	}
	click(t, tt, "关闭面板")
	menuChoice(t, tt, m.Content, "编辑消息")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("评审改到周五")
	tt.Frame()
	snapshot(t, tt, "editing")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if p.edit != nil || p.reply.Content != "评审改到周五" || p.draft != "另一个草稿" || len(p.readers[m.ID]) != 0 || !tt.HasText("已编辑") {
		t.Fatal(p.edit, p.reply.Content, p.draft, p.readers)
	}
	if a.chat.messages[len(a.chat.messages)-1].ID != m.ID || a.chats[0].Last.Content != p.reply.Content {
		t.Fatal("changed ID or stale preview")
	}
	snapshot(t, tt, "edited")
	for _, term := range []string{m.Content, p.reply.Content} {
		page, err := a.db.SearchFiltered(term, 0, nil, 20, storage.Filters{})
		if err != nil || (len(page.Hits) == 1) != (term == p.reply.Content) {
			t.Fatal(term, page, err)
		}
	}
	click(t, tt, "我的收藏")
	if len(a.pane.files) != 1 || a.pane.files[0].Content != p.reply.Content {
		t.Fatal("stale favorite")
	}
	click(t, tt, "关闭面板")
	menuChoice(t, tt, p.reply.Content, "编辑消息")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("取消这句")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if p.edit != nil || p.draft != "另一个草稿" {
		t.Fatal("cancel lost draft")
	}
	p.recordRead(m.ID, directory[1])
	if err := a.recallPreview(p.reply); err != nil || len(p.readers) != 0 {
		t.Fatal(err, p.readers)
	}
}
func TestDirectReadIsIndependent(t *testing.T) {
	a, tt := screen(t)
	a.choose("lin")
	p := a.people["lin"]
	p.draft = "测试阅读详情"
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	m := a.chat.messages[len(a.chat.messages)-1]
	a.readLocal("lin", 1)
	if len(p.readers) > 0 {
		t.Fatal("mark read changed peer")
	}
	click(t, tt, "阅读详情 "+m.ID)
	click(t, tt, "模拟已读 林小满")
	click(t, tt, "关闭面板")
	if !tt.HasText("已读") || len(p.readers[m.ID]) != 1 {
		t.Fatal(p.readers)
	}
}
