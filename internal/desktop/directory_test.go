package desktop

import (
	"path/filepath"
	"testing"
	"time"

	"finch/internal/preview"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

func TestDirectoryAndChat(t *testing.T) {
	a, tt := screen(t)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	if a.pane.name != "通讯录" || !tt.HasText("本地示例联系人  ·  56 人") {
		t.Fatalf("directory %s, %d", a.pane.name, len(directory))
	}
	snapshot(t, tt, "contacts")
	click(t, tt, "搜索联系人")
	tt.Type("交互设计师")
	tt.Frame()
	click(t, tt, "查看资料 陈一宁")
	if !tt.HasText("共同群聊") {
		t.Fatal("missing profile")
	}
	snapshot(t, tt, "profile")
	click(t, tt, "返回列表")
	if a.pane.query != "交互设计师" {
		t.Fatal("filter lost")
	}
	click(t, tt, "私聊 陈一宁")
	if a.active != "dm-105" || len(a.chats) != len(samples)+1 || len(a.chat.messages) != 0 {
		t.Fatalf("new chat %s %d", a.active, len(a.chat.messages))
	}
	tt.Type("你好，想请你看一下原型。")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if len(a.chat.messages) != 1 || a.chat.messages[0].Content != "你好，想请你看一下原型。" {
		t.Fatalf("first message %v %v", a.people[a.active].draft, a.chat.messages)
	}
	snapshot(t, tt, "direct")
	click(t, tt, "通讯录")
	click(t, tt, "私聊 林小满")
	if a.active != "lin" || len(a.chats) != len(samples)+1 || len(a.chat.messages) == 0 {
		t.Fatal("existing conversation not reused")
	}
	click(t, tt, "打开名片 林小满")
	if a.pane.profile.chat != "lin" {
		t.Fatal("avatar")
	}
}

func TestDirectoryGlobalSearch(t *testing.T) {
	a, tt := screen(t)
	tt.SetSize(730, 520)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("沈星河")
	tt.Frame()
	snapshot(t, tt, "people-search")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.active != "dm-106" || a.sidebar.query != "" {
		t.Fatalf("search %s %s", a.active, a.sidebar.query)
	}
}

func TestGroupDirectory(t *testing.T) {
	a, tt := screen(t)
	for _, s := range samples {
		if s.count == 1 {
			continue
		}
		people := roster(s.key)
		ids := map[string]bool{}
		for _, who := range people {
			ids[who.id] = true
		}
		if len(ids) != s.count || !ids[preview.SelfID] {
			t.Fatal(s.key, len(ids))
		}
	}
	a.prefs.Dark = true
	tt.SetSize(730, 520)
	tt.Frame()
	click(t, tt, "会话信息")
	click(t, tt, "搜索群成员")
	tt.Type("苏青")
	tt.Frame()
	snapshot(t, tt, "group-search")
	click(t, tt, "查看资料 苏青")
	click(t, tt, "在群里 @苏青")
	tt.Frame()
	p := a.people["studio"]
	if p.draft != "@苏青 " || len(p.mentions) != 1 || p.mentions[0].UserID != "107" {
		t.Fatal(p.draft, p.mentions)
	}
	tt.Type("明天见")
	tt.Frame()
	if p.draft != "@苏青 明天见" {
		t.Fatal(p.draft)
	}
}

func TestMentionPicker(t *testing.T) {
	a, tt := screen(t)
	p := a.people["studio"]
	click(t, tt, "输入消息")
	tt.Type("请 @陈一")
	tt.Frame()
	tt.Frame()
	snapshot(t, tt, "typed-mention")
	click(t, tt, "@陈一宁")
	if p.draft != "请 @陈一宁 " || len(p.mentions) != 1 || p.mentions[0].UserID != "105" {
		t.Fatalf("typed %q %#v", p.draft, p.mentions)
	}
	click(t, tt, "提及成员")
	tt.Frame()
	snapshot(t, tt, "mentions")
	click(t, tt, "@所有人")
	if p.draft != "请 @陈一宁 @所有人 " {
		t.Fatalf("all %q", p.draft)
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	last := a.chat.messages[len(a.chat.messages)-1]
	if !last.MentionAll || last.Content != "请 @陈一宁 @所有人" || len(p.mentions) > 0 {
		t.Fatal(last, p.mentions, a.problem, tt.Focused("输入消息"), p.draft, a.input.picker)
	}
	click(t, tt, "提及成员")
	click(t, tt, "筛选提及成员")
	tt.Type("前端")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if p.draft != "@沈星河 " {
		t.Fatal(p.draft)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("普通文本")
	tt.Frame()
	if len(p.mentions) > 0 {
		t.Fatal("stale selection", p.mentions)
	}
}

func TestDirectReopen(t *testing.T) {
	dir := t.TempDir()
	open := func() *App {
		db, err := storage.Open(filepath.Join(dir, "chat.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		a, err := OpenLocal(db, time.Now(), filepath.Join(dir, "Media"))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	closeApp := func(a *App) {
		if err := a.SaveLocal(); err != nil {
			t.Fatal(err)
		}
		a.CloseMedia()
		a.db.Close()
	}
	a := open()
	a.startDirect(directory[4])
	a.people[a.active].draft = "跨启动保留"
	closeApp(a)
	b := open()
	if b.active != "dm-105" || b.people[b.active].draft != "跨启动保留" || len(b.chat.messages) != 0 || len(b.chats) != 11 {
		t.Fatal("draft lost", b.active, len(b.chats))
	}
	if err := b.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	closeApp(b)
	c := open()
	defer closeApp(c)
	if c.active != "dm-105" || len(c.chat.messages) != 1 || c.chat.messages[0].Content != "跨启动保留" || len(c.chats) != 11 || c.people[c.active].draft != "" {
		t.Fatal("sent thread", c.active, len(c.chats))
	}
}

func TestMentionMiddleAndEmail(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "输入消息")
	tt.Type("cc@example.org")
	tt.Frame()
	if a.input.picker != "" {
		t.Fatal("email opened picker")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("🌊 请 过目")
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyLeft)
	tt.Type("＠苏")
	tt.Frame()
	tt.Frame()
	click(t, tt, "@苏青")
	tt.Type("明天")
	tt.Frame()
	if got := a.people["studio"].draft; got != "🌊 请 @苏青 明天过目" {
		t.Fatalf("middle insertion %q", got)
	}
}

func TestDirectoryIsPreviewOnly(t *testing.T) {
	a, tt := connected(t, &fakeService{})
	waitJobs(t, a, tt, 0)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("陈一宁")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.pane.name != "" || a.active != "a" || tt.HasText("设计部 · 交互设计师") || a.people["dm-105"] != nil {
		t.Fatal("preview directory visible on connected account")
	}
}
