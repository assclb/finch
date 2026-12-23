package desktop

import (
	"github.com/egoist/mygo/ui"
	"testing"
	"time"
)

func TestSearchAllConversations(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "未读")
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("验收稿")
	tt.Frame()
	if len(a.sidebar.lookup.page.Hits) != 12 {
		t.Fatal(a.sidebar.lookup.page, a.sidebar.lookup.err)
	}
	snapshot(t, tt, "results")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.sidebar.filter != 1 || a.sidebar.query != "" {
		t.Fatal("filter lost")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("快捷键的验收稿")
	tt.Frame()
	if len(a.sidebar.lookup.page.Hits) != 1 {
		t.Fatal(a.sidebar.query, a.sidebar.lookup.page.Hits)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.active != "release" || a.chat.focused != "sample-0" || !tt.HasText("快捷键的验收稿") || !a.chat.newer || a.chat.match != "" {
		t.Fatalf("jump failed %s %s %v %v", a.active, a.chat.focused, a.chat.newer, a.chat.match)
	}
	snapshot(t, tt, "jump")
}

func TestSearchLocalAttachments(t *testing.T) {
	a, tt := screen(t)
	tt.SetSize(730, 520)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type(".txt")
	tt.Frame()
	click(t, tt, "文件")
	if len(a.sidebar.lookup.page.Hits) != 1 {
		t.Fatal(a.sidebar.lookup.page.Hits)
	}
	click(t, tt, "定位 许知夏 [文件] 插画规范.txt")
	if a.active != "xu" || a.chat.focused != "sample-spec" {
		t.Fatal("wrong file", a.active, a.chat.focused)
	}
	snapshot(t, tt, "files")
	click(t, tt, "图片")
	if len(a.sidebar.lookup.page.Hits) != 0 || !tt.HasText("没有找到匹配的本地记录") {
		t.Fatal("filter", a.sidebar.lookup.page.Hits)
	}
	click(t, tt, "清除搜索")
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type(".png")
	tt.Frame()
	click(t, tt, "图片")
	click(t, tt, "定位 许知夏 [图片] 夏日海岸.png")
	if a.chat.focused != "sample-cover" {
		t.Fatal("image not found")
	}
}

func TestSearchPagingAndRefresh(t *testing.T) {
	a, tt := screen(t)
	a.sidebar.query = "陆扬"
	tt.Frame()
	click(t, tt, "消息")
	if a.sidebar.lookup.page.Older == nil {
		t.Fatal("missing next")
	}
	first := a.sidebar.lookup.page.Hits[0]
	click(t, tt, "下一页结果")
	tt.Frame()
	if a.sidebar.lookup.page.Hits[0] == first || len(a.sidebar.lookup.cursors) != 1 {
		t.Fatal("did not page")
	}
	click(t, tt, "上一页结果")
	tt.Frame()
	if a.sidebar.lookup.page.Hits[0] != first {
		t.Fatal("did not return")
	}
	a.sidebar.query = "待撤回样例"
	tt.Frame()
	a.people[a.active].draft = a.sidebar.query
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.sidebar.lookup.page.Hits) != 1 {
		t.Fatal("missing new message")
	}
	if err := a.recallPreview(a.chat.messages[len(a.chat.messages)-1]); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.sidebar.lookup.page.Hits) != 0 {
		t.Fatal("stale hit")
	}
}
