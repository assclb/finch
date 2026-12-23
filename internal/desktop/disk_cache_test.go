package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"finch/internal/im"
)

func TestDiskCacheRebuild(t *testing.T) {
	a, tt := screen(t)
	defer a.CloseMedia()
	img := sampleImage(t, 110)
	var assets []*localAsset
	for i := 0; i < 2; i++ {
		f, e := a.media.spool.importOne("", img, false, maxSessionBytes)
		if e != nil {
			t.Fatal(e)
		}
		assets = append(assets, f)
		a.media.add(f)
		a.people[a.active].attachments = []*localAsset{f}
		if i == 0 {
			if err := a.send(time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	saved := filepath.Join(t.TempDir(), "原件.png")
	if e := assets[0].save(saved); e != nil {
		t.Fatal(e)
	}
	tt.Frame()
	click(t, tt, "偏好设置")
	if a.diskCacheBytes() == 0 {
		t.Fatal("empty cache")
	}
	snapshot(t, tt, "storage")
	click(t, tt, "清理附件缓存")
	if a.diskCacheBytes() != 0 || len(a.people[a.active].attachments) != 1 {
		t.Fatal("unexpected cleanup")
	}
	for _, file := range []string{saved, assets[0].path, assets[1].path} {
		if data, e := os.ReadFile(file); e != nil || !bytes.Equal(data, img) {
			t.Fatal("lost file", file, e)
		}
	}
	click(t, tt, "关闭面板")
	deadline := time.Now().Add(4 * time.Second)
	for a.media.rebuilding != nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	for _, f := range assets {
		if f.thumbSize == 0 || a.media.thumb(f) == nil {
			t.Fatal("missing rebuilt thumbnail")
		}
	}
}

func TestDiskCacheDownload(t *testing.T) {
	service := &fakeTransfer{data: []byte("test")}
	a, tt := connected(t, service)
	defer a.CloseMedia()
	waitJobs(t, a, tt, 0)
	m := a.chat.messages[0]
	m.Attachment = &im.Attachment{Key: "download", Name: "test.txt", Size: 4}
	a.download(service, m)
	mediaIdle(t, a, tt)
	f := a.asset(m)
	if f == nil || a.diskCacheBytes() != 4 {
		t.Fatal("download not cached")
	}
	a.clearDiskCache()
	if a.asset(m) != f {
		t.Fatal("removed visible download")
	}
	a.closeViewer()
	a.clearDiskCache()
	if a.asset(m) != nil || a.media.used != 0 || a.diskCacheBytes() != 0 {
		t.Fatal("download not cleared")
	}
	if _, err := os.Stat(f.path); !os.IsNotExist(err) {
		t.Fatal("file not removed")
	}
	a.download(service, m)
	mediaIdle(t, a, tt)
	if a.asset(m) == nil {
		t.Fatal("cannot download again")
	}
}

func TestLiveRestorePrunesOrphanMedia(t *testing.T) {
	dir := t.TempDir()
	mediaDir := filepath.Join(dir, "Media")
	stickerDir := filepath.Join(mediaDir, "Stickers")
	if err := os.MkdirAll(stickerDir, 0700); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(mediaDir, "item-123456")
	orphanThumb := orphan + ".png"
	keptSticker := filepath.Join(stickerDir, "item-999999")
	keptOther := filepath.Join(mediaDir, "keep.txt")
	for _, p := range []string{orphan, orphanThumb, keptSticker, keptOther} {
		if err := os.WriteFile(p, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	a, _ := connected(t, &fakeService{})
	defer a.CloseMedia()
	if err := a.UseMediaDir(mediaDir); err != nil {
		t.Fatal(err)
	}
	if err := a.RestoreLocal(); err != nil {
		t.Fatal(err)
	}
	for _, removed := range []string{orphan, orphanThumb} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Fatalf("orphan file not pruned: %s", removed)
		}
	}
	for _, kept := range []string{keptSticker, keptOther} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("non-orphan file should stay: %s (%v)", kept, err)
		}
	}
}
