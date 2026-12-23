package desktop

import (
	"bytes"
	"context"
	"errors"
	"finch/internal/attachment"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxAvatarBytes = 1 << 20
	avatarEdge     = 96
	avatarLimit    = 96
)

func publicAvatar(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"feishu.cn", "feishucdn.com", "larksuite.com", "larkoffice.com", "byteimg.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// Avatar requests do not share a session, cookies or authorization with IM.
var imageClient = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 3 || !publicAvatar(r.URL.String()) {
		return http.ErrUseLastResponse
	}
	return nil
}}

func loadAvatar(ctx context.Context, client *http.Client, raw string) (*image.RGBA, error) {
	return loadThumbnail(ctx, client, raw, false)
}

func loadThumbnail(ctx context.Context, client *http.Client, raw string, sticker bool) (*image.RGBA, error) {
	limit := int64(maxAvatarBytes)
	if sticker {
		limit = 8 << 20
	}
	data, err := imageBytes(ctx, client, raw, limit)
	if err != nil {
		return nil, err
	}
	if sticker {
		return attachment.StickerPreview(bytes.NewReader(data))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1536 || cfg.Height > 1536 {
		return nil, errors.New("invalid avatar dimensions")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	origin := b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	dst := image.NewRGBA(image.Rect(0, 0, avatarEdge, avatarEdge))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, image.Rectangle{Min: origin, Max: origin.Add(image.Pt(side, side))}, draw.Src, nil)
	return dst, nil
}

type thumbnail struct {
	bitmap  *ui.Bitmap
	pending bool
	used    uint64
	retry   time.Time
}

type thumbnails struct {
	entries       map[string]*thumbnail
	serial        uint64
	loading       int
	client        *http.Client
	diskDir       string
	maxConcurrent int
	limit         int
}

// The UI owns the map. Workers return decoded pixels without touching UI state.
func (a *App) thumbnail(raw string) *ui.Bitmap {
	return a.icons.get(a.live, raw, false)
}

func (cache *thumbnails) get(l *connection, raw string, sticker bool) *ui.Bitmap {
	if l == nil || raw == "" {
		return nil
	}
	if cache.entries == nil {
		cache.entries = make(map[string]*thumbnail)
	}
	cache.serial++
	v := cache.entries[raw]
	if v != nil {
		v.used = cache.serial
		if v.bitmap != nil || v.pending || time.Now().Before(v.retry) {
			return v.bitmap
		}
	}
	maxConc := cache.maxConcurrent
	if maxConc <= 0 {
		maxConc = 3
	}
	if cache.loading >= maxConc {
		return nil
	}
	capLimit := cache.limit
	if capLimit <= 0 {
		capLimit = avatarLimit
	}
	if v == nil {
		if len(cache.entries) >= capLimit {
			var oldest string
			least := cache.serial
			for key, item := range cache.entries {
				if !item.pending && item.used < least {
					least, oldest = item.used, key
				}
			}
			if oldest == "" {
				return nil
			}
			delete(cache.entries, oldest)
		}
		v = &thumbnail{used: cache.serial}
		cache.entries[raw] = v
	}
	v.pending = true
	cache.loading++
	client := cache.client
	if client == nil {
		client = imageClient
	}
	diskDir := cache.diskDir
	l.job(func() func() {
		if pixels, ok := readDiskThumb(diskDir, raw); ok {
			return func() {
				cache.loading--
				v.pending = false
				v.bitmap = ui.NewBitmap(pixels)
			}
		}
		pixels, err := loadThumbnail(l.ctx, client, raw, sticker)
		if err == nil && diskDir != "" {
			writeDiskThumb(diskDir, raw, pixels)
		}
		return func() {
			cache.loading--
			v.pending = false
			if err != nil {
				v.retry = time.Now().Add(time.Minute)
				return
			}
			v.bitmap = ui.NewBitmap(pixels)
		}
	})
	return nil
}

func imageBytes(ctx context.Context, client *http.Client, raw string, limit int64) ([]byte, error) {
	if !publicAvatar(raw) {
		return nil, errors.New("unsupported avatar source")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		return nil, errors.New("thumbnail unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("invalid avatar size")
	}
	return data, nil
}
