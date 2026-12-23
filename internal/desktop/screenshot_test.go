package desktop

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestShotGoesOnlyToOriginDraft(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	var insert func([]byte) bool
	a.Capture = func(hide, ocr bool, finish func([]byte) bool) {
		if hide || ocr {
			t.Fatal("wrong mode")
		}
		insert = finish
	}
	click(t, tt, "许知夏")
	click(t, tt, "截图")
	data := sampleImage(t, 120)
	if insert == nil || !insert(data) {
		t.Fatal("missing callback")
	}
	mediaIdle(t, a, tt)
	if len(a.people["xu"].attachments) != 1 || len(a.chat.messages) != 3 {
		t.Fatal("expected unsent draft")
	}
	click(t, tt, "截图")
	click(t, tt, "陆扬")
	if insert(data) || len(a.people["yang"].attachments) != 0 {
		t.Fatal("wrong chat")
	}
}
func TestCaptureShortcuts(t *testing.T) {
	a, tt := screen(t)
	h := &WindowShortcut{Current: DefaultShotShortcut}
	h.Change = func(s string) { h.Current = s }
	a.ShotShortcut = h
	a.WindowShortcut = &WindowShortcut{Current: DefaultWindowShortcut, Change: func(string) { t.Fatal("changed show/hide") }}
	a.OCRShortcut = &WindowShortcut{Current: DefaultOCRShortcut, Change: func(string) { t.Fatal("changed OCR") }}
	click(t, tt, "偏好设置")
	click(t, tt, "⌘⇧A")
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyD)
	tt.Frame()
	if a.pane.recordingShortcut || h.Current != "Ctrl+Alt+D" {
		t.Fatal(h.Current)
	}
}
