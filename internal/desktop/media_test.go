package desktop

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func mediaIdle(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	limit := time.Now().Add(5 * time.Second)
	tt.Frame()
	for a.media.done != nil || a.media.auto.done != nil {
		if time.Now().After(limit) {
			t.Fatal("media timeout")
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
	if a.problem != "" {
		t.Fatal(a.problem)
	}
}

func TestIncomingAndSave(t *testing.T) {
	a, tt := screen(t)
	click(t, tt, "许知夏")
	if len(a.chat.messages) != 3 || a.chat.messages[1].Direction != "in" || a.chat.messages[1].Attachment == nil || a.chat.messages[2].Attachment.Name != "插画规范.txt" {
		t.Fatal(a.chat.messages)
	}
	snapshot(t, tt, "received")
	dir := t.TempDir()
	a.SaveFile = func(name string) (string, error) { return filepath.Join(dir, name), nil }
	click(t, tt, "查看图片 夏日海岸.png")
	mediaIdle(t, a, tt)
	if a.display.bitmap == nil {
		t.Fatal("no picture")
	}
	snapshot(t, tt, "picture")
	click(t, tt, "另存为")
	mediaIdle(t, a, tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.display.bitmap != nil || a.display.asset != nil {
		t.Fatal("retained large image")
	}
	click(t, tt, "另存 插画规范.txt")
	mediaIdle(t, a, tt)
	for _, f := range a.media.items {
		data, err := os.ReadFile(filepath.Join(dir, f.ref.Name))
		if err != nil || !bytes.Equal(data, f.sample) {
			t.Fatal("saved bytes", err)
		}
	}
}

func TestPasteSendAndRecallImage(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	click(t, tt, "许知夏")
	click(t, tt, "输入消息")
	tt.SetClipboard("保留文字")
	tt.Key(ui.Cmd, ui.KeyV)
	data := sampleImage(t, 120)
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
	tt.Key(ui.Cmd, ui.KeyV)
	mediaIdle(t, a, tt)
	p := a.people["xu"]
	if len(p.attachments) != 1 || p.draft != "保留文字" || len(a.chat.messages) != 3 {
		t.Fatal("bad draft", p)
	}
	snapshot(t, tt, "draft")
	click(t, tt, "陆扬")
	if len(a.people["yang"].attachments) != 0 || !tt.HasText("[附件] 保留文字") {
		t.Fatal("leaked draft")
	}
	click(t, tt, "许知夏")
	f := p.attachments[0]
	click(t, tt, "发送")
	if len(a.chat.messages) != 5 || a.chat.messages[4].Content != "保留文字" || p.draft != "" || len(p.attachments) != 0 {
		t.Fatal("send", a.chat.messages)
	}
	m := a.chat.messages[3]
	if m.Type != 5 || m.Direction != "out" || m.Attachment == nil || m.Attachment.Key != f.ref.Key {
		t.Fatal(m)
	}
	if err := a.recallPreview(m); err != nil {
		t.Fatal(err)
	}
	if !a.chat.messages[3].Removed || a.chat.messages[3].Attachment != nil || a.media.items[f.ref.Key] != nil {
		t.Fatal("recall did not clear media")
	}
	if _, err := os.Stat(f.path); !os.IsNotExist(err) {
		t.Fatal("snapshot not deleted")
	}
}

func TestDropAndPicker(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	click(t, tt, "许知夏")
	dir := t.TempDir()
	src := filepath.Join(dir, "新图.png")
	doc := filepath.Join(dir, "说明.txt")
	cover, _ := sampleCover()
	for path, data := range map[string][]byte{src: cover, doc: []byte("document")} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a.PickFiles = func(images bool) ([]string, error) {
		if !images {
			return []string{doc}, nil
		}
		return []string{src}, nil
	}
	click(t, tt, "发送图片")
	mediaIdle(t, a, tt)
	click(t, tt, "移除附件")
	click(t, tt, "发送文件")
	mediaIdle(t, a, tt)
	click(t, tt, "移除附件")
	if !tt.DropFiles(600, 300, src, doc) {
		t.Fatal("rejected drop")
	}
	mediaIdle(t, a, tt)
	files := a.people["xu"].attachments
	if len(files) != 2 || !files[0].ref.Image || files[1].ref.Image {
		t.Fatal("wrong file types")
	}
	if err := os.WriteFile(doc, nil, 0600); err != nil {
		t.Fatal(err)
	}
	snapshot(t, tt, "queue")
	tt.SetSize(730, 520)
	tt.Frame()
	snapshot(t, tt, "compact")
	tt.SetSize(1050, 730)
	tt.Frame()
	click(t, tt, "发送")
	if len(a.chat.messages) != 5 || a.chat.messages[4].Type != 3 || a.chat.messages[4].Attachment.Name != "说明.txt" {
		t.Fatal(a.chat.messages)
	}
	tt.Frame()
	snapshot(t, tt, "sent")
	out := filepath.Join(dir, "out")
	a.SaveFile = func(string) (string, error) { return out, nil }
	click(t, tt, "另存 说明.txt")
	mediaIdle(t, a, tt)
	if b, err := os.ReadFile(out); err != nil || string(b) != "document" {
		t.Fatal("snapshot changed", err)
	}
	folder := a.media.spool.dir
	a.CloseMedia()
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatal("spool not cleared")
	}
}

func TestMediaBounds(t *testing.T) {
	var a App
	defer a.CloseMedia()
	pic := sampleImage(t, 20)
	binary.BigEndian.PutUint32(pic[16:], 500000)
	binary.BigEndian.PutUint32(pic[29:], crc32.ChecksumIEEE(pic[12:29]))
	for _, b := range [][]byte{pic, []byte("invalid")} {
		if _, err := a.media.spool.importOne("", b, false, 10000); err != errPicture {
			t.Fatal(err)
		}
	}
	if _, err := a.media.spool.importOne("", pic, false, 10); err != errLimit {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(a.media.spool.dir); err != nil || len(files) != 0 {
		t.Fatal("failed imports left files", files, err)
	}
}

func TestCoverExport(t *testing.T) {
	a, tt := screen(t)
	dir := t.TempDir()
	a.SaveFile = func(name string) (string, error) { return filepath.Join(dir, name), nil }
	click(t, tt, "放大封面 1")
	click(t, tt, "另存为")
	mediaIdle(t, a, tt)
	got, err := os.ReadFile(filepath.Join(dir, "夏日海岸-1.png"))
	want, _ := drawCover(0)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("cover export", err)
	}
}

func TestMediaEvictionAndPickAcrossChats(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	pic := sampleImage(t, 10)
	for i := range 25 {
		f, err := a.media.spool.importOne("", pic, false, 10000)
		if err != nil {
			t.Fatal(err)
		}
		f.ref.Key = number(i + 1)
		a.media.add(f)
		if a.media.thumb(f) == nil {
			t.Fatal("no thumb")
		}
	}
	if len(a.media.thumbs) != 20 || a.media.thumbs["1"] != nil || a.media.thumb(a.media.items["1"]) == nil {
		t.Fatal("thumbnail eviction")
	}
	wait := make(chan struct{})
	path := filepath.Join(t.TempDir(), "clip.png")
	if err := os.WriteFile(path, pic, 0600); err != nil {
		t.Fatal(err)
	}
	a.PickFiles = func(bool) ([]string, error) { <-wait; return []string{path}, nil }
	click(t, tt, "发送图片")
	click(t, tt, "陆扬")
	close(wait)
	mediaIdle(t, a, tt)
	if len(a.people["studio"].attachments) != 1 || len(a.people["yang"].attachments) != 0 {
		t.Fatal("picker switched targets")
	}
}
