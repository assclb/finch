package desktop

import (
	"testing"
)

func TestCacheAndBackground(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	if a.KeepInBackground() {
		t.Fatal("background mode must be opt-in")
	}
	cover := a.media.items["cover"]
	for i := range 21 {
		ref := cover.ref
		ref.Key = "photo-" + number(i)
		f := &localAsset{ref: ref, sample: cover.sample}
		if a.media.thumb(f) == nil {
			t.Fatal("missing thumbnail")
		}
		if a.media.thumbBytes() > thumbBudget {
			t.Fatal("budget exceeded")
		}
	}
	if len(a.media.thumbs) >= 20 || len(a.media.thumbs) == 0 {
		t.Fatal("byte budget not enforced")
	}
	p := a.people[a.active]
	p.draft = "保留草稿"
	p.attachments = []*localAsset{cover}
	before := a.media.used
	click(t, tt, "偏好设置")
	click(t, tt, "开启后台运行")
	if !a.KeepInBackground() {
		t.Fatal("background toggle")
	}
	click(t, tt, "清理图片缓存")
	if a.media.thumbBytes() != 0 || a.media.used != before || p.draft != "保留草稿" || p.attachments[0] != cover || a.media.thumb(cover) == nil {
		t.Fatal("cache clear touched originals")
	}
	a.display.asset = cover
	a.HidePreview()
	if a.display.asset != nil || len(a.media.thumbs) != 0 {
		t.Fatal("retained hidden viewer")
	}
}
func TestNotificationOpensOriginal(t *testing.T) {
	a, tt := screen(t)
	a.prefs.Alerts = true
	var clicks []func()
	a.Notify = func(title, body string, open func()) { clicks = append(clicks, open) }
	a.sampleArrival("lin")
	m := a.chats[0].Last // Pinned shortcuts no longer displace the most recent chat.
	a.sampleArrival("yang")
	if len(clicks) != 2 || m.ChatID != "lin" {
		t.Fatal(len(clicks), m)
	}
	a.selectPanel("偏好设置")
	a.sidebar.query = "不会匹配"
	a.people["studio"].draft = "草稿"
	clicks[0]()
	tt.Frame()
	if a.active != "lin" || a.chat.focused != m.ID || a.sidebar.query != "" || a.pane.name != "" || a.people["studio"].draft != "草稿" {
		t.Fatal("notification opened wrong chat", a.active, a.chat.focused)
	}

}
