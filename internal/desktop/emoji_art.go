package desktop

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

// Read the installed application's public artwork only. Keep the metadata and
// only the decoded glyphs actually drawn; release the 12 MB sprite sheet once
// idle so it does not stay resident in memory.
const emojiDir = "/Applications/Lark.app/Contents/Frameworks/Lark Framework.framework/Versions/Current/Resources/assets/emoji"

func defaultEmojiDirs() []string {
	dirs := []string{
		emojiDir,
		"/Applications/Feishu.app/Contents/Frameworks/Lark Framework.framework/Versions/Current/Resources/assets/emoji",
		"/Applications/Feishu.app/Contents/Frameworks/Feishu Framework.framework/Versions/Current/Resources/assets/emoji",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs,
			filepath.Join(home, "Applications/Lark.app/Contents/Frameworks/Lark Framework.framework/Versions/Current/Resources/assets/emoji"),
			filepath.Join(home, "Applications/Feishu.app/Contents/Frameworks/Lark Framework.framework/Versions/Current/Resources/assets/emoji"),
		)
	}
	return dirs
}

func readInstalledEmoji() *emojiSheet {
	for _, dir := range defaultEmojiDirs() {
		if s := readEmojiSheet(dir); s != nil {
			return s
		}
	}
	return nil
}

type subImager interface {
	SubImage(image.Rectangle) image.Image
	Bounds() image.Rectangle
}

type emojiSheet struct {
	spritePath string
	mu         sync.Mutex
	image      subImager
	dropTimer  *time.Timer
	keys       []string
	rects      map[string]image.Rectangle
	exactKeys  map[string]string
	labels     map[string]string
	icons      map[string]*ui.Bitmap
}

var installedEmoji = sync.OnceValue(readInstalledEmoji)

func readEmojiSheet(dir string) *emojiSheet {
	meta, err := os.ReadFile(filepath.Join(dir, "sprite-meta.json"))
	var index struct {
		KeyMap map[string]string
		Coords map[string]struct{ X, Y, Width, Height int }
	}
	if err != nil || json.Unmarshal(meta, &index) != nil {
		return nil
	}
	spritePath := filepath.Join(dir, "sprite-min.png")
	file, err := os.Open(spritePath)
	if err != nil {
		return nil
	}
	cfg, err := png.DecodeConfig(file)
	file.Close()
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil
	}
	bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
	s := &emojiSheet{
		spritePath: spritePath,
		rects:      map[string]image.Rectangle{},
		exactKeys:  map[string]string{},
		labels:     map[string]string{},
		icons:      map[string]*ui.Bitmap{},
	}
	for key, name := range index.KeyMap {
		r := index.Coords[name]
		rect := image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height)
		if !rect.Empty() && rect.In(bounds) {
			s.keys = append(s.keys, key)
			upper := strings.ToUpper(key)
			s.rects[upper] = rect
			s.exactKeys[upper] = key
		}
	}
	if rawI18n, err := os.ReadFile(filepath.Join(dir, "emojiKeyToI18n.json")); err == nil {
		var i18n map[string]map[string]string
		if json.Unmarshal(rawI18n, &i18n) == nil {
			for key, langs := range i18n {
				if zh := strings.TrimSpace(langs["zh-CN"]); zh != "" {
					s.labels[strings.ToUpper(key)] = zh
				}
			}
		}
	}
	return s
}

func (s *emojiSheet) label(key string) string {
	if s == nil {
		return ""
	}
	return s.labels[strings.ToUpper(im.EmojiName(key))]
}

func (s *emojiSheet) loadSheetLocked() subImager {
	if s.image != nil {
		return s.image
	}
	file, err := os.Open(s.spritePath)
	if err != nil {
		return nil
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		return nil
	}
	sheet, ok := img.(subImager)
	if !ok {
		return nil
	}
	s.image = sheet
	return sheet
}

func (s *emojiSheet) releaseSheet() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.dropTimer != nil {
		s.dropTimer.Stop()
		s.dropTimer = nil
	}
	s.image = nil
	s.mu.Unlock()
}

// Called on the UI thread. Unknown keys retain the searchable text fallback.
func (s *emojiSheet) icon(key string) *ui.Bitmap {
	if s == nil {
		return nil
	}
	k := strings.ToUpper(im.EmojiName(key))
	if img := s.icons[k]; img != nil {
		return img
	}
	r, ok := s.rects[k]
	if !ok {
		return nil
	}
	s.mu.Lock()
	sheet := s.loadSheetLocked()
	var sub image.Image
	if sheet != nil && r.In(sheet.Bounds()) {
		sub = sheet.SubImage(r)
	}
	if s.dropTimer != nil {
		s.dropTimer.Reset(3 * time.Second)
	} else if sheet != nil {
		s.dropTimer = time.AfterFunc(3*time.Second, s.releaseSheet)
	}
	s.mu.Unlock()
	if sub == nil {
		return nil
	}
	s.icons[k] = ui.NewBitmap(sub)
	return s.icons[k]
}

func drawEmoji(c *ui.Context, key string, size float32) {
	if img := installedEmoji().icon(key); img != nil {
		ui.Image(c, img).Size(size, size).Fit(ui.Contain).Label(im.Emoji(key))
	} else {
		ui.Text(c, im.Emoji(key)).FontSize(size * 0.87).MaxLines(1).MaxWidth(80)
	}
}

// Keep adjoining text, mentions and emoji in a single bubble. Leave code, media and
// link handling to the structured body renderer.
func (a *App) emojiLine(c *ui.Context, m im.Message, bg ui.Color, width float32) bool {
	at := 0
	hasEmoji := false
	for _, r := range m.Fragments {
		if (r.Emotion == "" && r.MentionID == "") || r.Start < at || r.End <= r.Start || r.End > len(m.Content) {
			return false
		}
		if r.Emotion != "" {
			hasEmoji = true
		}
		at = r.End
	}
	if !hasEmoji || strings.Contains(m.Content, "http") || strings.Contains(m.Content, "`") {
		return false
	}
	pal := colors(c)
	font := float32(15 + a.prefs.Font)
	row := ui.Row(c).AlignItems(ui.Center).Wrap().MaxWidth(width).Padding(8, 13).Radius(10).Background(bg).ContextMenu(a.menuFor(c, m))
	if a.topicRoot(m) || m.Type == im.CardMessage {
		row.Padding(0)
	}
	row.Children(func() {
		text := func(s string) {
			if s != "" {
				ui.Text(c, s).FontSize(font).LineHeight(1.4).MaxWidth(width - 26).Selectable().TextColor(pal.ink)
			}
		}
		at := 0
		for idx, r := range m.Fragments {
			text(m.Content[at:r.Start])
			if r.Emotion != "" {
				a.drawEmoji(c.Key(r.Start), r.Emotion, font+6)
			} else if r.MentionID != "" {
				el, key := a.mentionSpan(c, m, m.Content[r.Start:r.End], r.MentionID, idx)
				if key != "" && a.profileCard.anchorKey == key {
					a.attachProfilePopover(c, el, key)
				}
			}
			at = r.End
		}
		text(m.Content[at:])
	})
	return true
}

// Small previews use inline objects so truncation and line wrapping include
// the exact space taken by each icon, including after a sender prefix.
func emojiPreview(c *ui.Context, text string, m im.Message) ui.Element {
	text = strings.ReplaceAll(text, "\n", " ")
	if len(m.Fragments) == 0 {
		return ui.Text(c, text)
	}
	body := strings.ReplaceAll(previewText(m.Content), "\n", " ")
	if !strings.HasSuffix(text, body) {
		return ui.Text(c, text)
	}
	prefix := len(text) - len(body)
	var spans []ui.Span
	icons := map[int]*ui.Bitmap{}
	pos, at := 0, 0
	for _, r := range m.Fragments {
		if r.Emotion == "" || r.Start < 0 || r.Start > len(body) || r.Start+prefix < pos || r.End > len(body) || r.End <= r.Start {
			continue
		}
		img := installedEmoji().icon(r.Emotion)
		if img == nil {
			continue
		}
		before := text[pos : prefix+r.Start]
		spans = append(spans, ui.Span{Text: before}, ui.Span{Text: "\uFFFC", ObjectWidth: 16, ObjectHeight: 13, ObjectDescent: 3})
		at += utf8.RuneCountInString(before)
		icons[at] = img
		at++
		pos = prefix + r.End
	}
	if len(icons) == 0 {
		return ui.Text(c, text)
	}
	spans = append(spans, ui.Span{Text: text[pos:]})
	return ui.RichText(c, spans...).DrawObjects(func(p *ui.Painter, i int, r ui.Rect) {
		if img := icons[i]; img != nil {
			p.Image(img, r, ui.Contain)
		}
	})
}
