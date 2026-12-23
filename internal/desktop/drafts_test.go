package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

func openDraftPreview(t *testing.T, dir string) *App {
	t.Helper()
	db, err := storage.Open(filepath.Join(dir, "drafts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a, err := OpenLocal(db, time.Now(), filepath.Join(dir, "files"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.CloseMedia)
	return a
}

func TestDraftRestartWithoutQuit(t *testing.T) {
	dir := t.TempDir()
	a := openDraftPreview(t, dir)
	tt := ui.NewTester(a.View, 1050, 730)
	file := filepath.Join(dir, "封面文案.txt")
	if err := os.WriteFile(file, []byte("夏日海岸"), 0600); err != nil {
		t.Fatal(err)
	}
	a.attach([]string{file}, nil, true)
	first := a.chat.messages[0]
	a.openTopic(first)
	a.pane.topic.draft.Text = "我把两版对照图发到群里。"
	a.choose("lin")
	mediaIdle(t, a, tt)
	a.people["lin"].reply = a.chat.messages[0]
	a.people["studio"].mentions = []im.Mention{{Name: "林小满", UserID: "101"}}
	a.people["studio"].draft = "@林小满 封面文案已更新"
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	// No SaveLocal or quit hook between opening these independent windows.
	b := openDraftPreview(t, dir)
	p := b.people["studio"]
	if p.draft != "@林小满 封面文案已更新" || len(p.mentions) != 1 || len(p.attachments) != 1 || p.attachments[0].ref.Name != "封面文案.txt" || b.people["lin"].reply.ID == "" {
		t.Fatal("missing autosaved text, mention, attachment or reply")
	}
	tt = ui.NewTester(b.View, 1050, 730)
	click(t, tt, "草稿")
	click(t, tt, "继续写 产品设计组 话题回复 我把两版对照图发到群里。")
	if b.pane.topic.key != ref(first) || b.pane.topic.draft.Text != "我把两版对照图发到群里。" {
		t.Fatal("wrong topic")
	}
	click(t, tt, "发送话题回复")
	click(t, tt, "继续写 林小满 引用回复")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, "继续写 产品设计组 1 个附件")
	click(t, tt, "发送")
	tt.Frame()
	if !tt.HasText("暂无草稿") {
		t.Fatal("sent drafts still listed", b.problem)
	}
	restored := openDraftPreview(t, dir)
	p = restored.people["studio"]
	if p.draft != "" || len(p.attachments) > 0 || len(p.topicDrafts) > 0 || restored.people["lin"].reply.ID != "" {
		t.Fatal("sent or cleared draft came back")
	}
}

func TestDraftList(t *testing.T) {
	a, tt := screen(t)
	p := a.people["studio"]
	p.draft = "封面文案已更新，大家再看一眼。"
	a.openTopic(a.chat.messages[0])
	a.pane.topic.draft.Text = "第二版的留白更好。"
	a.openTopic(a.chat.messages[2])
	a.pane.topic.draft.Text = "标题再小一点试试？"
	a.choose("lin")
	a.people["lin"].draft = "我把修改意见放在文档里了。"
	a.people["notes"].draft = "下周一整理评审记录"
	a.people["yang"].draft = " \n "
	tt.Frame()
	click(t, tt, "草稿")
	click(t, tt, "继续写 产品设计组 消息")
	tt.Frame()
	if !tt.HasText("第二版的留白更好。") || !tt.HasText("标题再小一点试试？") {
		t.Fatal("missing topic drafts")
	}
	if _, ok := tt.Find("继续写 陆扬 消息"); ok {
		t.Fatal("listed whitespace")
	}
	snapshot(t, tt, "drafts")
	tt.Type("谢谢")
	tt.Frame()
	if p.draft != "封面文案已更新，大家再看一眼。谢谢" {
		t.Fatal("resume failed", p.draft)
	}
	a.prefs.Dark = true
	tt.SetSize(730, 520)
	tt.Advance(time.Second)
	tt.Frame()
	snapshot(t, tt, "drafts-dark")
	click(t, tt, "继续写 产品设计组 话题回复 标题再小一点试试？")
	if a.pane.topic.key.ID != "feedback" {
		t.Fatal("resumed another topic")
	}
	click(t, tt, "关闭面板")
	click(t, tt, "全部")
	click(t, tt, "林小满")
	if a.active != "lin" {
		t.Fatal("filter not reset")
	}
}

func TestDraftSchedule(t *testing.T) {
	a := openDraftPreview(t, t.TempDir())
	now := time.Now()
	p := a.people["studio"]
	for i := range 10 {
		p.draft += "字"
		wait := a.autosave(now.Add(time.Duration(i) * 500 * time.Millisecond))
		if wait <= 0 || wait > 750*time.Millisecond {
			t.Fatal(i, wait)
		}
	}
	if data, err := a.db.Desktop(); err != nil || len(data) > 0 {
		t.Fatal("wrote on each edit", err)
	}
	p.draft += "。"
	now = now.Add(5 * time.Second)
	if a.autosave(now) != 0 {
		t.Fatal("continuous typing did not flush")
	}
	if data, err := a.db.Desktop(); err != nil || len(data) == 0 {
		t.Fatal("missing snapshot", err)
	}
	if n := testing.AllocsPerRun(100, func() {
		if a.autosave(now) != 0 {
			t.Fatal("idle timer")
		}
	}); n != 0 {
		t.Fatalf("idle autosave allocations %v", n)
	}
	db := a.db
	closed, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	a.db = closed
	p.draft = ""
	if a.autosave(now) != 5*time.Second {
		t.Fatal("missing retry")
	}
	a.db = db
	p.draft = "重试时保留我"
	if a.autosave(now.Add(time.Second)) != 4*time.Second || a.autosave(now.Add(5*time.Second)) != 0 || !a.drafts.retry.IsZero() {
		t.Fatal("retry delay")
	}
	data, err := a.db.Desktop()
	if err != nil || !bytes.Contains(data, []byte("重试时保留我")) {
		t.Fatal("retry did not save latest draft", err)
	}
}

func TestDraftConnectionIsolation(t *testing.T) {
	f := &fakeService{allow: true}
	a, tt := connected(t, f)
	waitJobs(t, a, tt, 0)
	a.people["b"].draft = "留在窗口里"
	a.people["a"].topicDrafts = map[string]*topicDraft{"old": {Parent: "old", Text: "旧话题的草稿"}}
	tt.Frame()
	click(t, tt, "草稿")
	click(t, tt, "继续写 测试工作群 话题回复 旧话题的草稿")
	waitJobs(t, a, tt, 0)
	if a.pane.topic.key.ID != "old" || a.topicBlocked() == "" || a.pane.topic.draft.Text != "旧话题的草稿" {
		t.Fatal("missing root must not lose or redirect reply")
	}
	// Narrow windows keep the chat beside the topic and restore the sidebar on close.
	click(t, tt, "关闭面板")
	click(t, tt, "继续写 陈可 消息")
	waitJobs(t, a, tt, 0)
	tt.Advance(6 * time.Second)
	tt.Frame()
	if a.active != "b" || len(f.keys) != 0 || a.people["b"].draft != "留在窗口里" {
		t.Fatal("connected draft changed")
	}
	if err := a.SaveLocal(); err != nil {
		t.Fatal(err)
	}
	if data, err := a.db.Desktop(); err != nil || len(data) > 0 {
		t.Fatal("connected draft persisted", err)
	}
}
