package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

func TestLivePersistenceRestoresDraftsAndStars(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.sqlite")
	mediaDir := filepath.Join(dir, "Media")

	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	a := NewConnected(context.Background(), db, &fakeService{allow: true})
	t.Cleanup(func() {
		a.CloseMedia()
		db.Close()
	})
	if err := a.UseMediaDir(mediaDir); err != nil {
		t.Fatal(err)
	}
	if err := a.RestoreLocal(); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1050, 730)
	waitJobs(t, a, tt, 0)

	// Set a draft, rich title, topic draft, and favorite star.
	a.people["b"].draft = "明天同步一下进度"
	a.people["b"].title = "周会同步"
	a.people["a"].topicDrafts = map[string]*topicDraft{
		"1": {Parent: "1", Text: "话题未发草稿"},
	}
	a.bookmark(a.chat.messages[0])
	if err := a.SaveLocal(); err != nil {
		t.Fatal(err)
	}
	// Open a fresh connected app against the same DB and Media dir.
	b := NewConnected(context.Background(), db, &fakeService{allow: true})
	t.Cleanup(b.CloseMedia)
	if err := b.UseMediaDir(mediaDir); err != nil {
		t.Fatal(err)
	}
	if err := b.RestoreLocal(); err != nil {
		t.Fatal(err)
	}
	tt2 := ui.NewTester(b.View, 1050, 730)
	waitJobs(t, b, tt2, 0)

	if b.people["b"].draft != "明天同步一下进度" || b.people["b"].title != "周会同步" {
		t.Fatalf("draft/title not restored: draft=%q title=%q", b.people["b"].draft, b.people["b"].title)
	}
	if td := b.people["a"].topicDrafts["1"]; td == nil || td.Text != "话题未发草稿" {
		t.Fatalf("topic draft not restored: %+v", td)
	}
	if len(b.stars) != 1 || b.stars[0] != ref(a.chat.messages[0]) {
		t.Fatalf("stars not restored: %+v", b.stars)
	}
}

func TestRecallReeditRestoresDraft(t *testing.T) {
	a, tt := screen(t)
	p := a.people["studio"]
	p.draft = "刚刚写错一个字"
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	m := a.chat.messages[len(a.chat.messages)-1]
	a.recall(m)
	tt.Frame()
	if !tt.HasText("重新编辑") {
		t.Fatal("expected 重新编辑 button next to recalled outgoing message")
	}
	click(t, tt, "重新编辑")
	tt.Frame()
	if p.draft != "刚刚写错一个字" {
		t.Fatalf("expected recalled text restored into composer, got %q", p.draft)
	}
}

func TestRichAndMentionMessageEditable(t *testing.T) {
	msgWithMention := im.Message{
		ID: "m1", ChatID: "a", Direction: "out", Type: 4,
		Content:   "@张三 请看下",
		Fragments: []im.Fragment{{Start: 0, End: 7, MentionID: "201"}},
	}
	if !editable(msgWithMention) {
		t.Fatal("expected outgoing text message with mention to be editable")
	}
	postMsg := im.Message{
		ID: "m2", ChatID: "a", Direction: "out", Type: 2,
		Content:   "标题\n正文 **加粗**",
		Fragments: []im.Fragment{{Start: 0, End: 6, Heading: true}},
	}
	if !editable(postMsg) {
		t.Fatal("expected outgoing post message without inline photos to be editable")
	}
	postWithPhoto := postMsg
	postWithPhoto.Fragments = append(postWithPhoto.Fragments, im.Fragment{
		Start: 7, End: 10, Photo: &im.Attachment{Key: "img-1", Image: true},
	})
	if editable(postWithPhoto) {
		t.Fatal("expected post message with inline photo NOT to be editable")
	}
}

func TestMaterializeForExternalPreservesExtension(t *testing.T) {
	a, _ := screen(t)
	defer a.CloseMedia()
	raw := []byte("%PDF-1.4 sample")
	f, err := a.media.spool.snapshot("技术方案.pdf", strings.NewReader(string(raw)), true, maxSessionBytes)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := a.materializeForExternal(f)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(dest) != ".pdf" || filepath.Base(dest) != "技术方案.pdf" {
		t.Fatalf("unexpected materialized path: %q", dest)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("materialized content mismatch: %q (%v)", string(got), err)
	}
}

func TestMentionKeyboardNavigationAndUpEdit(t *testing.T) {
	a, tt := screen(t)
	p := a.people["studio"]
	// Send a message, then verify KeyUp on empty composer starts editing it.
	p.draft = "上一条发出去的话"
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click(t, tt, "输入消息")
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if p.edit == nil || p.edit.text != "上一条发出去的话" {
		t.Fatalf("expected Up on empty composer to edit last sent message, got %+v", p.edit)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Cmd+, toggles preferences panel.
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if a.pane.name != "偏好设置" {
		t.Fatalf("expected Cmd+, to open 偏好设置, got %q", a.pane.name)
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if a.pane.name != "" {
		t.Fatalf("expected second Cmd+, to close 偏好设置, got %q", a.pane.name)
	}

	// Mention picker keyboard navigation: type "@", press Down, then Enter.
	click(t, tt, "输入消息")
	tt.Type("@")
	tt.Frame()
	if a.input.picker != "mention" {
		t.Fatalf("expected mention picker to open, got %q", a.input.picker)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.input.mentionIndex != 1 {
		t.Fatalf("expected mentionIndex=1 after KeyDown, got %d", a.input.mentionIndex)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if a.input.picker != "" || !strings.HasPrefix(p.draft, "@") || len(p.mentions) == 0 {
		t.Fatalf("expected Enter to confirm highlighted mention, picker=%q draft=%q mentions=%+v", a.input.picker, p.draft, p.mentions)
	}
}

func TestNotificationPreviewPreference(t *testing.T) {
	a, _ := screen(t)
	var gotBody string
	a.Notify = func(_, body string, _ func()) { gotBody = body }
	a.prefs.Alerts = true
	a.prefs.NotifyPreview = false
	m := im.Message{
		ID: "n1", ChatID: "lin", Direction: "in", Type: 4,
		SenderName: "林小满", Content: "下午三点评审",
	}
	a.deliverNotice(a.people["lin"], m)
	if gotBody != "收到一条新消息" {
		t.Fatalf("expected private notice by default, got %q", gotBody)
	}
	a.prefs.NotifyPreview = true
	a.deliverNotice(a.people["lin"], m)
	if gotBody != "下午三点评审" {
		t.Fatalf("expected preview body when NotifyPreview=true, got %q", gotBody)
	}
}

func TestEmojiAndStickerSearchFilters(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "表情")
	tt.Frame()
	a.input.pickerQuery = "THUMBSUP"
	tt.Frame()
	if !tt.HasText("匹配表情") {
		t.Fatal("expected emoji search filter footer")
	}
	a.input.pickerQuery = "definitely-not-a-real-emoji-xyz"
	tt.Frame()
	if !tt.HasText("没有匹配的表情") {
		t.Fatal("expected empty emoji search state")
	}
}
