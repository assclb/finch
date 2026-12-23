package desktop

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type fakeTransfer struct {
	fakeService
	data          []byte
	uploads       int
	posts         []protocol.Draft
	blockDownload chan struct{}
}

func (f *fakeTransfer) Upload(_ context.Context, chat protocol.Chat, ref im.Attachment, source io.Reader) (string, error) {
	f.uploads++
	got, err := io.ReadAll(source)
	if err != nil || chat.ID != "a" || ref.Key != "" || !bytes.Equal(got, f.data) {
		return "", errors.New("bad upload")
	}
	return "uploaded", nil
}
func (f *fakeTransfer) Post(_ context.Context, chat protocol.Chat, d protocol.Draft) (string, error) {
	f.posts = append(f.posts, d)
	if len(f.posts) == 1 || chat.ID != "a" {
		return "", errors.New("timeout")
	}
	return "confirmed", nil
}
func (f *fakeTransfer) Download(ctx context.Context, m im.Message) (io.ReadCloser, error) {
	if f.blockDownload != nil {
		select {
		case <-f.blockDownload:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return io.NopCloser(bytes.NewReader(f.data)), nil
}

func TestTransferDraftRetry(t *testing.T) {
	f := &fakeTransfer{fakeService: fakeService{allow: true}, data: sampleImage(t, 100)}
	a, tt := connected(t, f)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	a.attach(nil, f.data, false)
	mediaIdle(t, a, tt)
	p := a.people["a"]
	p.reply = a.chat.messages[0]
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, a, tt, 0)
	if len(p.attachments) != 1 || f.uploads != 1 || len(f.posts) != 1 || a.live.inbox["a"].warning == "" {
		t.Fatal("missing retained draft")
	}
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, a, tt, 0)
	if f.uploads != 1 || len(f.posts) != 2 || f.posts[0].Key != f.posts[1].Key || f.posts[1].Attachment.Key != "uploaded" || f.posts[1].Parent != "msga" {
		t.Fatal("retry did not reuse upload", f.posts)
	}
	if len(p.attachments) != 0 || len(a.chat.messages) != 2 || a.chat.messages[1].ID != "confirmed" || a.media.remote[messageRef{"a", "confirmed"}] == nil {
		t.Fatal("receipt", a.chat.messages)
	}
}

func TestTransferDownloadRecall(t *testing.T) {
	f := &fakeTransfer{data: sampleImage(t, 100)}
	a, tt := connected(t, f)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	if a.canAttach() {
		t.Fatal("read-only send enabled")
	}
	m := a.chat.messages[0]
	m.Type = im.ImageMessage
	m.Content = "[图片]"
	m.Attachment = &im.Attachment{Image: true, Key: "same", Size: int64(len(f.data)), Name: "../unsafe.png"}
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mediaIdle(t, a, tt)
	if a.display.asset != nil {
		t.Fatal("auto preview opened viewer")
	}
	click(t, tt, "查看图片 附件.png")
	mediaIdle(t, a, tt)
	if a.display.asset == nil || a.display.asset.ref.Name != "附件.png" || a.display.bitmap == nil {
		t.Fatal("bad preview")
	}
	m.Removed = true
	m.Type = im.SystemMessage
	m.Attachment = nil
	m.Content = "[消息已撤回]"
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.display.asset != nil || a.display.bitmap != nil || len(a.media.remote) != 0 || a.media.used != 0 {
		t.Fatal("retained recalled media")
	}
}
func TestTransferLateDownload(t *testing.T) {
	f := &fakeTransfer{data: sampleImage(t, 100), blockDownload: make(chan struct{})}
	a, tt := connected(t, f)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	m := a.chat.messages[0]
	m.Attachment = &im.Attachment{Image: true, Key: "k"}
	a.download(f, m)
	m.Removed = true
	a.forgetRemoved([]im.Message{m})
	close(f.blockDownload)
	mediaIdle(t, a, tt)
	if a.media.used != 0 || len(a.media.items) > 0 || a.display.asset != nil {
		t.Fatal("late result restored removed message")
	}
}

func TestInlineImagesRetryAndRecall(t *testing.T) {
	f := &fakeTransfer{data: []byte("not a picture")}
	a, tt := connected(t, f)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	m := a.chat.messages[0]
	m.Type, m.Content, m.Updated = 2, "[图片][图片]", 50
	n := len("[图片]")
	for i, key := range []string{"first", "second"} {
		m.Fragments = append(m.Fragments, im.Fragment{Start: i * n, End: (i + 1) * n, Photo: &im.Attachment{Image: true, Key: key}})
	}
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mediaIdle(t, a, tt)
	if a.media.used != 0 || len(a.media.auto.failed) != 2 {
		t.Fatal("invalid pictures should fall back to manual download")
	}
	f.data = sampleImage(t, 65)
	click(t, tt, "下载并查看 内嵌图片 1")
	mediaIdle(t, a, tt)
	first := a.display.asset
	if first == nil || first != a.media.remote[ref(m)]["first"] {
		t.Fatal("first image")
	}
	a.closeViewer()
	tt.Frame()
	f.data = sampleImage(t, 79)
	click(t, tt, "下载并查看 内嵌图片 2")
	mediaIdle(t, a, tt)
	second := a.display.asset
	if second == nil || first == second || second != a.media.remote[ref(m)]["second"] {
		t.Fatal("second image")
	}
	a.gallery(second, -1)
	mediaIdle(t, a, tt)
	if a.display.asset != first {
		t.Fatal("previous image")
	}
	m.Removed, m.Fragments, m.Type = true, nil, im.SystemMessage
	if err := a.applyPush([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	if len(a.media.remote) != 0 || a.media.used != 0 || a.display.asset != nil {
		t.Fatal("recalled images retained")
	}
}
