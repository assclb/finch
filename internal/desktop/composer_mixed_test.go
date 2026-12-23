package desktop

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestMixedImageAndTextKeepsFocusAndText(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	click(t, tt, "许知夏")
	click(t, tt, "输入消息")
	if !tt.Focused("输入消息") {
		t.Fatal("composer not focused initially")
	}

	// Paste an image while focused; focus must remain in the text area.
	img1 := sampleImage(t, 120)
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, img1))))
	tt.Key(ui.Cmd, ui.KeyV)
	mediaIdle(t, a, tt)
	p := a.people["xu"]
	if len(p.attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(p.attachments))
	}
	if !tt.Focused("输入消息") {
		t.Fatal("composer lost focus after pasting image")
	}

	// Typing the very first character and subsequent characters (including IME
	// preedit composition) must never drop focus or lose characters.
	tt.Compose("ni", 2)
	tt.Frame()
	if !tt.Focused("输入消息") {
		t.Fatal("composer lost focus during IME preedit")
	}
	for _, ch := range []string{"你", "好", "世", "界"} {
		tt.Type(ch)
		tt.Frame()
		if !tt.Focused("输入消息") {
			t.Fatalf("composer lost focus after typing %q (draft=%q)", ch, p.draft)
		}
	}
	if p.draft != "你好世界" {
		t.Fatalf("draft text dropped: got %q, want %q", p.draft, "你好世界")
	}

	// Paste a second image while text is present; both images, text and focus stay intact.
	img2 := sampleImage(t, 80)
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, img2))))
	tt.Key(ui.Cmd, ui.KeyV)
	mediaIdle(t, a, tt)
	if len(p.attachments) != 2 || p.draft != "你好世界" {
		t.Fatalf("unexpected state after 2nd paste: att=%d draft=%q", len(p.attachments), p.draft)
	}
	if !tt.Focused("输入消息") {
		t.Fatal("composer lost focus after pasting 2nd image")
	}

	// Remove one attachment via per-item remove button; focus and text stay intact.
	click(t, tt, "移除附件 "+p.attachments[0].ref.Name)
	tt.Frame()
	if len(p.attachments) != 1 || p.draft != "你好世界" {
		t.Fatalf("unexpected state after per-item remove: att=%d draft=%q", len(p.attachments), p.draft)
	}
	if !tt.Focused("输入消息") {
		t.Fatal("composer lost focus after removing attachment")
	}
}

func TestMixedImageAndTextRapidConsecutivePastes(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	click(t, tt, "许知夏")
	img1 := sampleImage(t, 90)
	img2 := sampleImage(t, 110)
	a.attach(nil, img1, false)
	a.attach(nil, img2, false)
	mediaIdle(t, a, tt)
	p := a.people["xu"]
	if a.problem != "" || len(p.attachments) != 2 {
		t.Fatalf("expected 2 queued attachments with no error, got att=%d problem=%q", len(p.attachments), a.problem)
	}
}

func TestMixedImageAndTextInstantClearAndContinueTyping(t *testing.T) {
	s := &queuedFile{release: make(chan struct{})}
	s.allow = true
	s.data = sampleImage(t, 100)
	a, tt := connected(t, s)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	click(t, tt, "输入消息")
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, s.data))))
	tt.Key(ui.Cmd, ui.KeyV)
	mediaIdle(t, a, tt)

	tt.Type("第一条配图说明")
	tt.Frame()
	p := a.people[a.active]
	if len(p.attachments) != 1 || p.draft != "第一条配图说明" {
		t.Fatalf("setup failed: att=%d draft=%q", len(p.attachments), p.draft)
	}

	// Press Enter in default Enter-to-send mode.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	// Composer must clear immediately and keep focus while image is still uploading.
	if p.draft != "" || len(p.attachments) != 0 {
		t.Fatalf("composer did not clear immediately: draft=%q att=%d", p.draft, len(p.attachments))
	}
	if !tt.Focused("输入消息") {
		t.Fatal("composer lost focus after Enter send")
	}

	// User can immediately start typing the next message while upload is in flight.
	tt.Type("第二条紧接着输入")
	tt.Frame()
	if p.draft != "第二条紧接着输入" {
		t.Fatalf("next draft dropped during upload: got %q", p.draft)
	}

	// Complete the in-flight upload; image and first caption must be delivered
	// together in a single mixed Post message, while the second draft stays intact.
	close(s.release)
	waitJobs(t, a, tt, 0)
	if s.uploads != 1 || len(s.posts) != 1 || len(s.posts[0].Images) != 1 || s.posts[0].Text != "第一条配图说明" {
		t.Fatalf("mixed image+text post not delivered: uploads=%d posts=%+v", s.uploads, s.posts)
	}
	if len(s.texts) != 0 {
		t.Fatalf("unexpected separate text message: texts=%v", s.texts)
	}
	if p.draft != "第二条紧接着输入" {
		t.Fatalf("second draft overwritten: got %q", p.draft)
	}
}

type failingUploadService struct {
	fakeTransfer
	mu      sync.Mutex
	release chan struct{}
}

func (f *failingUploadService) Upload(_ context.Context, _ protocol.Chat, _ im.Attachment, _ io.Reader) (string, error) {
	<-f.release
	return "", errors.New("network down")
}

func TestMixedUploadFailurePreservesNewDraftAndSavesCaption(t *testing.T) {
	f := &failingUploadService{release: make(chan struct{})}
	f.allow = true
	f.data = sampleImage(t, 100)
	a, tt := connected(t, f)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	a.attach(nil, f.data, false)
	mediaIdle(t, a, tt)
	p := a.people[a.active]
	p.draft = "原配图文案"
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	// User immediately starts typing a new draft before upload fails.
	p.draft = "新写的内容"
	close(f.release)
	waitJobs(t, a, tt, 0)

	if len(p.attachments) != 1 {
		t.Fatalf("failed attachment not restored: %d", len(p.attachments))
	}
	if p.draft != "新写的内容" {
		t.Fatalf("new draft was clobbered: %q", p.draft)
	}
	outbox := a.live.inbox[a.active].outbox
	if len(outbox) != 1 || outbox[0].phase != rejectedText || outbox[0].draft.Text != "原配图文案" {
		t.Fatalf("original caption was lost on upload failure: %+v", outbox)
	}
}
