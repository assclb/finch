package desktop

import (
	"bytes"

	"finch/internal/im"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func menuChoice(t *testing.T, tt *ui.Tester, name string, path ...string) {
	t.Helper()
	if err := tt.RightClick(name); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(path...); err != nil {
		t.Fatal(err, tt.Menu())
	}
	tt.Frame()
}

func TestActionsAndForward(t *testing.T) {
	a, tt := screen(t)
	first := a.chat.messages[0]
	menuChoice(t, tt, first.Content, "收藏")
	if len(a.stars) != 1 {
		t.Fatal(a.stars)
	}
	menuChoice(t, tt, first.Content, "表情回应", "👍")
	if a.reactions[reactionKey(first)] != "THUMBSUP" {
		t.Fatal(a.reactions)
	}
	snapshot(t, tt, "actions")
	click(t, tt, "会话信息")
	if !tt.HasText("群公告") {
		t.Fatal("announcement unavailable")
	}
	snapshot(t, tt, "group")
	click(t, tt, "关闭面板")
	click(t, tt, "我的收藏")
	snapshot(t, tt, "favorites")
	click(t, tt, "查看来源 brief")
	if a.chat.focused != "brief" {
		t.Fatal(a.chat.focused)
	}
	menuChoice(t, tt, first.Content, "多选")
	click(t, tt, "选择 feedback")
	if len(a.selection.rows) != 2 {
		t.Fatal(a.selection.rows)
	}
	click(t, tt, "转发")
	snapshot(t, tt, "forward")
	click(t, tt, "合并转发")
	click(t, tt, "转发给 陆扬")
	if a.active == "yang" {
		t.Fatal("sent without confirmation")
	}
	snapshot(t, tt, "forward-confirm")
	click(t, tt, "确认转发")
	if a.active != "yang" || a.chat.messages[len(a.chat.messages)-1].Type != 11 {
		t.Fatal(a.active, a.problem)
	}
	snapshot(t, tt, "transcript")
}
func TestActionsUnread(t *testing.T) {
	a, tt := screen(t)
	n, count := 0, 0
	a.SetBadge = func(v int) { n = v }
	a.Notify = func(title, body string, open func()) { count++ }
	a.prefs.Alerts = true
	menuChoice(t, tt, "林小满", "消息免打扰")
	if !a.people["lin"].muted || n != 8 {
		t.Fatal(n)
	}
	menuChoice(t, tt, "林小满", "模拟收到新消息")
	if count != 0 {
		t.Fatal(count)
	}
	menuChoice(t, tt, "陆扬", "模拟收到新消息")
	if count != 1 || n != 9 {
		t.Fatal(n, count)
	}
	click(t, tt, "客户端研发")
	click(t, tt, "定位首条未读")
	if a.chat.focused != "prior-3" {
		t.Fatal(a.chat.focused)
	}
	menuChoice(t, tt, "客户端研发", "全部标为已读")
	if n != 0 {
		t.Fatal(n)
	}
	menuChoice(t, tt, "客户端研发", "标记未读")
	if n != 1 {
		t.Fatal(n)
	}
}
func TestActionsReopen(t *testing.T) {
	dir := t.TempDir()
	open := func() (*App, *storage.Store) {
		db, e := storage.Open(filepath.Join(dir, "timeline.sqlite"))
		if e != nil {
			t.Fatal(e)
		}
		a, e := OpenLocal(db, time.Now(), filepath.Join(dir, "media"))
		if e != nil {
			t.Fatal(e)
		}
		return a, db
	}
	a, db := open()
	a.choose("xu")
	p := a.people["xu"]
	p.pinned = true
	p.muted = true
	pic := sampleImage(t, 100)
	f, e := a.media.spool.importOne("", pic, false, 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	a.media.add(f)
	p.attachments = []*localAsset{f}
	if e = a.send(time.Now()); e != nil {
		t.Fatal(e)
	}
	orig := a.chat.messages[len(a.chat.messages)-1]
	a.selection.rows = []im.Message{orig}
	if e = a.forwardLocal("yang", false); e != nil {
		t.Fatal(e)
	}
	forwarded := a.chat.messages[len(a.chat.messages)-1]
	a.bookmark(forwarded)
	a.people["yang"].recordRead(forwarded.ID, directory[1])
	a.react(forwarded, "OK")
	a.choose("xu")
	if e = a.recallPreview(orig); e != nil {
		t.Fatal(e)
	}
	p.draft = "下次继续"
	p.reply = a.chat.messages[0]
	a.people["release"].anchor = "sample-45"
	a.prefs.Font = 2
	if e = a.SaveLocal(); e != nil {
		t.Fatal(e)
	}
	a.CloseMedia()
	db.Close()
	a, db = open()
	defer db.Close()
	defer a.CloseMedia()
	p = a.people["xu"]
	if len(a.people["yang"].readers[forwarded.ID]) != 1 {
		t.Fatal("lost read receipt")
	}
	if !p.pinned || !p.muted || p.draft != "下次继续" || p.reply.ID == "" || a.active != "xu" || len(a.stars) != 1 || a.reactions[reactionKey(forwarded)] != "OK" || a.prefs.Font != 2 {
		t.Fatal(p, a.active, a.stars)
	}
	if !a.chat.messages[len(a.chat.messages)-1].Removed {
		t.Fatal("recall lost")
	}
	data, e := os.ReadFile(a.asset(forwarded).path)
	if e != nil || !bytes.Equal(pic, data) {
		t.Fatal("shared media lost", e)
	}
	a.choose("release")
	if a.chat.jump != "sample-45" {
		t.Fatal("reading position lost")
	}
}
func TestActionsMedia(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	click(t, tt, "许知夏")
	click(t, tt, "会话附件")
	snapshot(t, tt, "library")
	click(t, tt, "查看附件 sample-cover")
	mediaIdle(t, a, tt)
	click(t, tt, "放大")
	if a.display.zoom != 1.25 {
		t.Fatal(a.display.zoom)
	}
	click(t, tt, "复制图片")
	mediaIdle(t, a, tt)
	data, err := tt.ClipboardData().Read(transfer.PNG)
	if err != nil || !bytes.Equal(data, a.media.items["cover"].sample) {
		t.Fatal("clipboard", err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, "关闭面板")
	click(t, tt, "偏好设置")
	click(t, tt, "开启深色外观")
	tt.Frame()
	snapshot(t, tt, "settings")
	click(t, tt, "关闭面板")
	snapshot(t, tt, "dark")
}
func TestActionsGIF(t *testing.T) {
	pic := image.NewPaletted(image.Rect(0, 0, 10, 10), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{pic, pic}, Delay: []int{5, 5}}); err != nil {
		t.Fatal(err)
	}
	a, tt := screen(t)
	defer a.CloseMedia()
	f, err := a.media.spool.importOne("", buf.Bytes(), false, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	a.media.add(f)
	a.showAsset(f)
	mediaIdle(t, a, tt)
	if a.display.player == nil {
		t.Fatal("missing gif player")
	}
	a.closeViewer()
}
func TestActionsFilters(t *testing.T) {
	a, tt := screen(t)
	a.sidebar.query = "验收稿"
	tt.Frame()
	click(t, tt, "筛选记录")
	h := a.sidebar.lookup.page.Hits[0]
	for _, f := range []struct{ label, value string }{{"会话名称", "研发"}, {"发件人", h.Sender}, {"日期 YYYY-MM-DD", time.Unix(h.Created, 0).Format("2006-01-02")}} {
		click(t, tt, f.label)
		tt.Type(f.value)
		tt.Frame()
	}
	if len(a.sidebar.lookup.page.Hits) != 1 || a.sidebar.lookup.page.Hits[0] != h {
		t.Fatal(a.sidebar.lookup.filters, a.sidebar.lookup.page, a.sidebar.lookup.err)
	}
	snapshot(t, tt, "filters")
}

func TestActionsCancelDownload(t *testing.T) {
	f := &fakeTransfer{blockDownload: make(chan struct{})}
	a, tt := connected(t, f)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	m := a.chat.messages[0]
	m.Attachment = &im.Attachment{Key: "k", Name: "report.pdf", Size: 120}
	a.download(f, m)
	tt.Frame()
	click(t, tt, "取消下载")
	mediaIdle(t, a, tt)
	if a.media.download != nil || a.media.used != 0 {
		t.Fatal("cancelled file retained")
	}
}
func TestActionsRichPost(t *testing.T) {
	a, tt := screen(t)
	a.choose("notes")
	tt.Frame()
	if len(a.chat.messages) != 2 || len(a.chat.messages[0].Fragments) != 4 || !a.chat.messages[0].Fragments[0].Heading || !tt.HasText("width = 960") {
		t.Fatal(a.chat.messages)
	}
	snapshot(t, tt, "rich")
	click(t, tt, "查看图片 夏日海岸.png")
	mediaIdle(t, a, tt)
	if a.display.bitmap == nil {
		t.Fatal("inline photo unavailable")
	}
}
func TestActionsSameSecond(t *testing.T) {
	a, _ := screen(t)
	now := time.Now()
	for _, msg := range []string{"第一条", "第二条"} {
		a.people[a.active].draft = msg
		if err := a.send(now); err != nil {
			t.Fatal(err)
		}
	}
	n := len(a.chat.messages)
	a.toggleSelection(a.chat.messages[n-1])
	a.toggleSelection(a.chat.messages[n-2])
	if err := a.forwardLocal("lin", false); err != nil {
		t.Fatal(err)
	}
	n = len(a.chat.messages)
	if a.chat.messages[n-2].Content != "第一条" || a.chat.messages[n-1].Content != "第二条" {
		t.Fatal("forward order")
	}
}

func TestAnnouncementCard(t *testing.T) {
	a, tt := screen(t)
	a.choose("team")
	tt.Frame()
	m := a.chat.messages[0]
	if m.Type != im.CardMessage || len(m.Fragments) != 2 || !m.Fragments[0].Heading || m.Fragments[1].Href != "https://www.feishu.cn/" || !tt.HasText("设计分享会 · 夏日海岸") || !tt.HasText("消息卡片") {
		t.Fatal("card", m)
	}
	snapshot(t, tt, "card")
	tt.SetSize(730, 520)
	a.prefs.Dark = true
	tt.Frame()
	snapshot(t, tt, "card-dark")
}
