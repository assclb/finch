package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"finch/internal/attachment"
	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

const (
	maxRecentStickers    = 16
	maxStickerRawBytes   = 40 << 20
	stickerSyncInterval  = 10 * time.Minute
	stickerThumbMemLimit = 80
)

type stickerIndex struct {
	Updated     int64              `json:"updated,omitempty"`
	Remote      []protocol.Sticker `json:"remote,omitempty"`
	Recent      []string           `json:"recent,omitempty"`
	RecentEmoji []string           `json:"recent_emoji,omitempty"`
}

func stickerCacheName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

func (s *stickerLibrary) thumbsDir() string {
	if s.cacheDir == "" {
		return ""
	}
	return filepath.Join(s.cacheDir, "thumbs")
}

func (s *stickerLibrary) rawDir() string {
	if s.cacheDir == "" {
		return ""
	}
	return filepath.Join(s.cacheDir, "raw")
}

func (s *stickerLibrary) indexPath() string {
	if s.cacheDir == "" {
		return ""
	}
	return filepath.Join(s.cacheDir, "index.json")
}

func (s *stickerLibrary) loadIndex() {
	path := s.indexPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var idx stickerIndex
	if json.Unmarshal(data, &idx) != nil {
		return
	}
	if len(idx.Remote) > 0 {
		s.remote = idx.Remote
	}
	if len(idx.Recent) > 0 {
		if len(idx.Recent) > maxRecentStickers {
			idx.Recent = idx.Recent[:maxRecentStickers]
		}
		s.recent = idx.Recent
	}
	if len(idx.RecentEmoji) > 0 {
		if len(idx.RecentEmoji) > maxRecentStickers {
			idx.RecentEmoji = idx.RecentEmoji[:maxRecentStickers]
		}
		healed := make([]string, 0, len(idx.RecentEmoji))
		for _, k := range idx.RecentEmoji {
			w := im.EmojiWireKey(k)
			if w != "" && !slices.Contains(healed, w) {
				healed = append(healed, w)
			}
		}
		s.recentEmoji = healed
	}
	if idx.Updated > 0 {
		s.cachedAt = time.Unix(idx.Updated, 0)
	}
}

func (s *stickerLibrary) saveIndex() {
	path := s.indexPath()
	if path == "" {
		return
	}
	if os.MkdirAll(s.cacheDir, 0700) != nil {
		return
	}
	idx := stickerIndex{
		Updated:     s.cachedAt.Unix(),
		Remote:      s.remote,
		Recent:      s.recent,
		RecentEmoji: s.recentEmoji,
	}
	data, err := json.Marshal(idx)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0600) != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func (s *stickerLibrary) rememberRecent(key string) {
	if key == "" {
		return
	}
	s.recent = slices.DeleteFunc(s.recent, func(v string) bool { return v == key })
	s.recent = append([]string{key}, s.recent...)
	if len(s.recent) > maxRecentStickers {
		s.recent = s.recent[:maxRecentStickers]
	}
	s.saveIndex()
}

func (s *stickerLibrary) rememberRecentEmoji(key string) {
	if key == "" {
		return
	}
	s.recentEmoji = slices.DeleteFunc(s.recentEmoji, func(v string) bool { return v == key })
	s.recentEmoji = append([]string{key}, s.recentEmoji...)
	if len(s.recentEmoji) > maxRecentStickers {
		s.recentEmoji = s.recentEmoji[:maxRecentStickers]
	}
	s.saveIndex()
}

func readDiskThumb(dir, raw string) (*image.RGBA, bool) {
	if dir == "" || raw == "" {
		return nil, false
	}
	path := filepath.Join(dir, stickerCacheName(raw)+".png")
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		_ = os.Remove(path)
		return nil, false
	}
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba, true
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dst.Set(x-b.Min.X, y-b.Min.Y, img.At(x, y))
		}
	}
	return dst, true
}

func writeDiskThumb(dir, raw string, img *image.RGBA) {
	if dir == "" || raw == "" || img == nil {
		return
	}
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	dest := filepath.Join(dir, stickerCacheName(raw)+".png")
	tmp, err := os.CreateTemp(dir, ".thumb-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	err = enc.Encode(tmp, img)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if os.Rename(tmpName, dest) != nil {
		_ = os.Remove(tmpName)
	}
}

func readStickerRaw(dir, rawURL string) ([]byte, bool) {
	if dir == "" || rawURL == "" {
		return nil, false
	}
	path := filepath.Join(dir, stickerCacheName(rawURL))
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > autoImageLimit {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	if time.Since(info.ModTime()) > 10*time.Minute {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
	return data, true
}

func writeStickerRaw(dir, rawURL string, data []byte) {
	if dir == "" || rawURL == "" || len(data) == 0 || len(data) > autoImageLimit {
		return
	}
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	dest := filepath.Join(dir, stickerCacheName(rawURL))
	tmp, err := os.CreateTemp(dir, ".raw-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	_, err = tmp.Write(data)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if os.Rename(tmpName, dest) != nil {
		_ = os.Remove(tmpName)
		return
	}
	pruneStickerRawDir(dir, maxStickerRawBytes)
}

func pruneStickerRawDir(dir string, budget int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		size int64
		mod  time.Time
	}
	var files []item
	var total int64
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, item{path: filepath.Join(dir, e.Name()), size: info.Size(), mod: info.ModTime()})
		total += info.Size()
	}
	if total <= budget {
		return
	}
	slices.SortFunc(files, func(a, b item) int {
		if a.mod.Before(b.mod) {
			return -1
		}
		if a.mod.After(b.mod) {
			return 1
		}
		return 0
	})
	for _, f := range files {
		if total <= budget {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

func dirFilesBytes(dir string) int64 {
	if dir == "" {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var total int64
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if info, err := e.Info(); err == nil {
			total += info.Size()
		}
	}
	return total
}

func clearDirFiles(dir string) int64 {
	if dir == "" {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var freed int64
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		var sz int64
		if info, err := e.Info(); err == nil {
			sz = info.Size()
		}
		if os.Remove(filepath.Join(dir, e.Name())) == nil {
			freed += sz
		}
	}
	return freed
}

func (s *stickerLibrary) diskCacheBytes() int64 {
	return dirFilesBytes(s.thumbsDir()) + dirFilesBytes(s.rawDir())
}

func (s *stickerLibrary) clearDiskCache() int64 {
	return clearDirFiles(s.thumbsDir()) + clearDirFiles(s.rawDir())
}

// webpVideoAdapter adapts attachment.WebPAnimation to ui.VideoDecoder.
type webpVideoAdapter struct {
	anim *attachment.WebPAnimation
}

func (w webpVideoAdapter) Next() (ui.VideoFrame, error) {
	f, err := w.anim.Next()
	if err != nil {
		return ui.VideoFrame{}, err
	}
	return ui.VideoFrame{Image: f.Image, Duration: f.Duration}, nil
}

func (w webpVideoAdapter) Rewind() error { return w.anim.Rewind() }

func (w webpVideoAdapter) Close() error {
	if w.anim == nil {
		return nil
	}
	return w.anim.Close()
}

func closeVideoDecoder(dec ui.VideoDecoder) {
	if closer, ok := dec.(interface{ Close() error }); ok && closer != nil {
		_ = closer.Close()
	}
}

// decodeAnimation returns a ui.VideoDecoder for GIF, APNG, or Animated WebP bytes.
// maxEdge caps decoded WebP frame size to keep memory bounded.
func decodeAnimation(data []byte, maxEdge int) ui.VideoDecoder {
	switch {
	case attachment.AnimatedGIF(data):
		dec, err := ui.NewGIFDecoder(data)
		if err == nil {
			return dec
		}
	case attachment.AnimatedPNG(data):
		dec, err := ui.NewAPNGDecoder(data)
		if err == nil {
			return dec
		}
	case attachment.AnimatedWebP(data):
		anim, err := attachment.OpenAnimatedWebP(data, maxEdge)
		if err == nil {
			return webpVideoAdapter{anim: anim}
		}
	}
	return nil
}
