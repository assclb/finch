package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"finch/internal/im"
)

const maxLocalStickers = 36

// Only user-selected copies live here. Clearing the chat download cache
// or removing a sticker cannot invalidate a draft, which has its own copy.
func (s *stickerLibrary) restore(dir string) {
	s.shelf.dir = filepath.Join(dir, "Stickers")
	s.shelf.persistent = true
	s.cacheDir = filepath.Join(dir, "StickerCache")
	s.previews.diskDir = s.thumbsDir()
	s.previews.maxConcurrent = 6
	s.previews.limit = stickerThumbMemLimit
	s.loadIndex()
	files, _ := os.ReadDir(s.shelf.dir)
	for _, entry := range files {
		name := entry.Name()
		if !strings.HasPrefix(name, "item-") || strings.Contains(name, ".") || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(s.shelf.dir, name)
		info, err := entry.Info()
		if err != nil || info.Size() <= 0 || info.Size() > autoImageLimit {
			continue
		}
		thumb, err := os.Lstat(path + ".png")
		if err != nil || !thumb.Mode().IsRegular() {
			continue
		}
		s.local = append(s.local, &localAsset{path: path, ref: im.Attachment{Key: name, Name: "表情包", Size: info.Size(), Image: true}})
		if len(s.local) >= maxLocalStickers {
			break
		}
	}
}

func (a *App) addSticker(source *localAsset) {
	s := &a.stickers
	if len(s.local) >= maxLocalStickers {
		a.problem = "本机表情已满，请先移除不常用的表情"
		return
	}
	pick := a.PickFiles
	var copyOfFile localAsset
	if source != nil {
		copyOfFile = *source
	}
	a.mediaJob("正在添加表情…", func() func() {
		fail := func() func() { return func() { a.problem = "请选用不超过 8 MiB 的图片或 GIF" } }
		if source == nil {
			if pick == nil {
				return fail()
			}
			paths, err := pick(true)
			if err != nil {
				return fail()
			}
			if len(paths) == 0 {
				return func() {}
			}
			if len(paths) > 1 {
				return func() { a.problem = "每次请选择一张表情图片" }
			}
			info, err := os.Stat(paths[0])
			if err != nil || !info.Mode().IsRegular() || info.Size() > autoImageLimit {
				return fail()
			}
			copyOfFile.path = paths[0]
		}
		in, err := copyOfFile.open()
		if err != nil {
			return fail()
		}
		defer in.Close()
		if s.shelf.persistent && os.MkdirAll(s.shelf.dir, 0700) != nil {
			return fail()
		}
		f, err := s.shelf.snapshot("表情包.png", in, false, autoImageLimit)
		if err != nil {
			return fail()
		}
		f.ref.Key = filepath.Base(f.path)
		return func() {
			s.local = append([]*localAsset{f}, s.local...)
			a.input.stickerPage = 0
			a.input.stickerKey = "local-" + f.ref.Key
		}
	})
}

func (a *App) removeSticker(f *localAsset) {
	s := &a.stickers
	if index := slices.Index(s.local, f); index >= 0 {
		s.local = slices.Delete(s.local, index, index+1)
		s.recent = slices.DeleteFunc(s.recent, func(v string) bool { return v == "local-"+f.ref.Key })
		s.saveIndex()
		f.discard()
		delete(a.media.thumbs, f.ref.Key)
		a.media.order = slices.DeleteFunc(a.media.order, func(key string) bool { return key == f.ref.Key })
		a.input.stickerKey = ""
	}
}
