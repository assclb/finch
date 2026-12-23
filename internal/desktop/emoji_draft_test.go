package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

func TestEmojiComposition(t *testing.T) {
	a, tt := screen(t)
	tt.SetSize(900, 630)
	click(t, tt, "提及成员")
	click(t, tt, "@林小满")
	for _, key := range []string{"🐺", "🌚", "🌝"} {
		click(t, tt, "表情")
		click(t, tt, key)
	}
	tt.Frame()
	p := a.people[a.active]
	if len(p.emoji.runs) != 3 {
		t.Fatal("selection metadata missing", p.emoji)
	}
	snapshot(t, tt, "emoji-draft")
	click(t, tt, "发送")
	tt.Frame()
	m := a.chat.messages[len(a.chat.messages)-1]
	if m.Content != "@林小满 🐺🌚🌝" || len(m.Fragments) != 4 || m.Fragments[0].MentionID == "" || m.Fragments[1].Emotion != "Lark_Emoji_Glance_0" || m.Fragments[3].Emotion != "FullMoonFace" {
		t.Fatalf("bad round trip %q %+v", m.Content, m.Fragments)
	}
	if len(p.emoji.runs) != 0 {
		t.Fatal("stale markers")
	}
	for _, chat := range a.chats {
		if chat.ID == a.active && len(chat.Last.Fragments) != 3 {
			t.Fatal("lost preview markers")
		}
	}
	snapshot(t, tt, "emoji-sent")
}

func TestEmojiEdits(t *testing.T) {
	p := contact{draft: "前🐺后"}
	p.emoji.text = "前后"
	p.emoji.change(p.draft, len("前"), len("前"), "Lark_Emoji_Glance_0")
	p.draft = "   你好前🐺后  "
	// Reconcile edits in the order performed by the editor.
	p.emoji.sync("   你好前🐺后")
	r := p.pickedEmoji()
	if len(r) != 1 || r[0].Start != len("你好前") {
		t.Fatal("wrong trim", r)
	}
	p.draft = "你好前后"
	if len(p.pickedEmoji()) != 0 {
		t.Fatal("deleted marker")
	}
	p.draft = "你好前🐺后"
	if len(p.pickedEmoji()) != 0 {
		t.Fatal("converted system emoji")
	}
	var attempt sendAttempt
	a := attempt.prepare(protocol.Draft{Text: "🐺"})
	b := attempt.prepare(protocol.Draft{Text: "🐺", Emotions: []im.Fragment{{End: 4, Emotion: "Lark_Emoji_Glance_0"}}})
	if a.Key == b.Key {
		t.Fatal("reused a different send attempt")
	}
}

func TestStickerMovie(t *testing.T) {
	var buf bytes.Buffer
	bounds := image.Rect(0, 0, 12, 8)
	pal := color.Palette{color.Black, color.White}
	one, two := image.NewPaletted(bounds, pal), image.NewPaletted(bounds, pal)
	two.SetColorIndex(1, 1, 1)
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{one, two}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: avatarTransport(func(r *http.Request) (*http.Response, error) { return avatarResponse(buf.Bytes()), nil })}
	rawDir := t.TempDir()
	if stickerGIF(t.Context(), localAsset{}, "https://s1-imfile.feishucdn.com/static-resource/v1/test", rawDir, client) == nil {
		t.Fatal("cloud animation")
	}
	a, tt := screen(t)
	a.stickers.restore(t.TempDir())
	path := filepath.Join(t.TempDir(), "test.gif")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	a.PickFiles = func(bool) ([]string, error) { return []string{path}, nil }
	click(t, tt, "表情")
	click(t, tt, "表情包")
	click(t, tt, "添加本机表情")
	mediaIdle(t, a, tt)
	if len(a.stickers.local) != 1 {
		t.Fatal("expected local sticker")
	}
	// Hovering over the sticker triggers the enlarged animated preview after hover delay.
	b, ok := tt.Find("本机表情 1")
	if !ok {
		t.Fatal("missing local sticker button")
	}
	tt.Move(b.X+10, b.Y+10)
	tt.Frame()
	a.stickers.hoverSince = time.Now().Add(-time.Second)
	tt.Frame()
	for i := 0; i < 100 && a.stickers.motion.player == nil; i++ {
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	if a.stickers.motion.player == nil || !a.stickers.motion.player.Loop() {
		t.Fatal("missing loop")
	}
	click(t, tt, "关闭表情")
	tt.Frame()
	if a.stickers.motion.player != nil || a.stickers.motion.key != "" {
		t.Fatal("animation not released")
	}
}
