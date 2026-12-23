package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"finch/internal/im"
)

func sampleAnimatedGIF(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	bounds := image.Rect(0, 0, 16, 16)
	pal := color.Palette{color.Black, color.White}
	f1, f2 := image.NewPaletted(bounds, pal), image.NewPaletted(bounds, pal)
	f2.SetColorIndex(2, 2, 1)
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{f1, f2}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestStickerThreeTierDiskCache(t *testing.T) {
	s := &savedFeed{}
	a, tt := connected(t, s)
	t.Cleanup(a.CloseMedia)
	dir := t.TempDir()
	a.stickers.restore(dir)
	tt.SetSize(960, 645)
	waitJobs(t, a, tt, 0)

	var thumbCalls atomic.Int32
	imgBytes := sampleImage(t, 120)
	a.stickers.previews.client = &http.Client{Transport: avatarTransport(func(r *http.Request) (*http.Response, error) {
		thumbCalls.Add(1)
		return avatarResponse(imgBytes), nil
	})}

	click(t, tt, "表情")
	click(t, tt, "表情包")
	waitJobs(t, a, tt, 0)
	initialCalls := thumbCalls.Load()
	if initialCalls == 0 {
		t.Fatal("expected initial thumbnail fetches")
	}

	// Simulate window hidden -> L1 memory bitmaps cleared -> reopen should hit L2 disk with 0 HTTP calls!
	a.TrimImages()
	if len(a.stickers.previews.entries) != 0 {
		t.Fatal("TrimImages did not clear L1 sticker bitmaps")
	}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if thumbCalls.Load() != initialCalls {
		t.Fatalf("expected 0 HTTP calls after TrimImages due to L2 disk cache, got +%d", thumbCalls.Load()-initialCalls)
	}

	// Verify metadata index persisted for instant restart restore.
	var restored stickerLibrary
	restored.restore(dir)
	if len(restored.remote) != 182 {
		t.Fatalf("expected 182 cached stickers on restart, got %d", len(restored.remote))
	}

	// Raw animation disk cache hits L2 on second decode with 0 extra HTTP requests.
	var rawCalls atomic.Int32
	gifBytes := sampleAnimatedGIF(t)
	rawClient := &http.Client{Transport: avatarTransport(func(r *http.Request) (*http.Response, error) {
		rawCalls.Add(1)
		return avatarResponse(gifBytes), nil
	})}
	rawURL := "https://s1-imfile.feishucdn.com/static-resource/v1/anim1"
	if stickerGIF(t.Context(), localAsset{}, rawURL, a.stickers.rawDir(), rawClient) == nil {
		t.Fatal("first animated decode failed")
	}
	if stickerGIF(t.Context(), localAsset{}, rawURL, a.stickers.rawDir(), rawClient) == nil {
		t.Fatal("second animated decode failed")
	}
	if rawCalls.Load() != 1 {
		t.Fatalf("expected 1 HTTP fetch for cached animation, got %d", rawCalls.Load())
	}

	// Disk cache settings report and clear sticker cache cleanly.
	if a.stickers.diskCacheBytes() == 0 {
		t.Fatal("expected non-zero sticker disk cache bytes")
	}
	if freed := a.stickers.clearDiskCache(); freed == 0 || a.stickers.diskCacheBytes() != 0 {
		t.Fatalf("clearDiskCache failed: freed=%d remaining=%d", freed, a.stickers.diskCacheBytes())
	}
}

func TestTimelineAnimatedStickerLifecycle(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	tt.SetSize(960, 680)

	gifBytes := sampleAnimatedGIF(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "dance.gif")
	if err := os.WriteFile(path, gifBytes, 0600); err != nil {
		t.Fatal(err)
	}
	asset, err := a.media.spool.importOne(path, nil, false, maxSessionBytes)
	if err != nil {
		t.Fatal(err)
	}
	a.media.add(asset)

	m := im.Message{
		ChatID:     a.active,
		ID:         "gif-msg-1",
		Scope:      "chat",
		From:       "me",
		Direction:  "out",
		Created:    time.Now().Unix(),
		Type:       im.StickerMessage,
		Content:    "[表情包]",
		Attachment: &asset.ref,
	}
	if _, err := a.db.Sync([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	if err := a.load(a.active, "", ""); err != nil {
		t.Fatal(err)
	}
	a.bindAsset(m, asset)

	// Render frames until the viewport animation player starts.
	for i := 0; i < 80; i++ {
		tt.Frame()
		if len(a.media.motion.slots) > 0 {
			ready := false
			for _, slot := range a.media.motion.slots {
				if slot.player != nil {
					ready = true
				}
			}
			if ready {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	playing := 0
	for _, slot := range a.media.motion.slots {
		if slot.player != nil && slot.player.Loop() {
			playing++
		}
	}
	if playing != 1 {
		t.Fatalf("expected 1 looping timeline animation player, got %d (slots=%d)", playing, len(a.media.motion.slots))
	}

	// Pausing animations via preference immediately releases players -> 0% idle CPU.
	a.prefs.PauseAnimations = true
	tt.Frame()
	if len(a.media.motion.slots) != 0 {
		t.Fatalf("expected 0 players when PauseAnimations=true, got %d", len(a.media.motion.slots))
	}

	// Re-enabling starts playback again, and HidePreview releases immediately.
	a.prefs.PauseAnimations = false
	for i := 0; i < 80 && len(a.media.motion.slots) == 0; i++ {
		tt.Frame()
		time.Sleep(2 * time.Millisecond)
	}
	a.HidePreview()
	if len(a.media.motion.slots) != 0 {
		t.Fatalf("expected 0 players after HidePreview, got %d", len(a.media.motion.slots))
	}
}

func TestOfficialEmojiCatalogAndUnifiedPanelHeight(t *testing.T) {
	keys := officialEmojiKeys()
	if len(keys) < 150 {
		t.Fatalf("expected full official emoji catalog (>=150), got %d", len(keys))
	}
	a, tt := screen(t)
	tt.SetSize(960, 680)
	click(t, tt, "表情")
	tt.Frame()
	emojiTab, ok1 := tt.Find("常用表情")
	if !ok1 {
		t.Fatal("missing emoji tab")
	}
	inputEmoji, ok2 := tt.Find("输入消息")
	if !ok2 {
		t.Fatal("missing composer in emoji tab")
	}
	click(t, tt, "表情包")
	tt.Frame()
	stickerTab, ok3 := tt.Find("表情包")
	if !ok3 {
		t.Fatal("missing sticker tab")
	}
	inputSticker, ok4 := tt.Find("输入消息")
	if !ok4 {
		t.Fatal("missing composer in sticker tab")
	}
	if emojiTab.Y != stickerTab.Y || inputEmoji.Y != inputSticker.Y {
		t.Fatalf("panel height jumped between tabs: emojiTab.Y=%v stickerTab.Y=%v inputEmoji.Y=%v inputSticker.Y=%v",
			emojiTab.Y, stickerTab.Y, inputEmoji.Y, inputSticker.Y)
	}
	_ = a
}

func TestEmojiWireKeysExactMatchFeishu(t *testing.T) {
	cases := map[string]string{
		"FullMoonFace":              "FullMoonFace",
		"Lark_Emoji_FullMoonFace_0": "FullMoonFace",
		"THANKSFACE":                "ThanksFace",
		"SALUTEFACE":                "SaluteFace",
		"COLDSWEAT":                 "ColdSweat",
		"Partying":                  "Partying",
		"Coffee":                    "Coffee",
		"DONE":                      "Done",
		"Fire":                      "Fire",
		"Hundred":                   "Hundred",
		"SWEAT":                     "Lark_Emoji_Sweat_0",
		"HAUGHTY":                   "Lark_Emoji_haughty_0",
		"BLUSH":                     "Lark_Emoji_Grin_0",
		"XBLUSH":                    "Lark_Emoji_Blush_0",
		"ERROR":                     "Lark_Emoji_Errr_0",
		"APPLAUSE":                  "Lark_Emoji_Applaud_0",
		"MUSCLE":                    "Lark_Emoji_Fighting_0",
	}
	for in, want := range cases {
		if got := im.EmojiWireKey(in); got != want {
			t.Fatalf("EmojiWireKey(%q) = %q, want %q", in, got, want)
		}
	}
	if im.EmojiName("Lark_Emoji_Grin_0") != "BLUSH" || im.EmojiName("Lark_Emoji_Blush_0") != "XBLUSH" || im.EmojiName("Lark_Emoji_Errr_0") != "ERROR" {
		t.Fatal("reverse legacy mapping broken")
	}
	for _, k := range officialEmojiKeys() {
		if k == "Lark_Emoji_FullMoonFace_0" || k == "Lark_Emoji_Partying_0" || k == "Lark_Emoji_Coffee_0" || k == "Lark_Emoji_Done_0" || k == "Lark_Emoji_Fire_0" || k == "Lark_Emoji_Hundred_0" || k == "THANKSFACE" {
			t.Fatalf("catalog emitted broken wire key %q", k)
		}
	}
}
