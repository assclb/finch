package desktop

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestWindowShortcutSettings(t *testing.T) {
	a, tt := screen(t)
	h := &WindowShortcut{Current: DefaultWindowShortcut}
	h.Change = func(v string) { h.Current = v }
	a.WindowShortcut = h
	click(t, tt, "偏好设置")
	if !tt.HasText("显示/隐藏飞简") {
		t.Fatal("missing window shortcut")
	}
	snapshot(t, tt, "shortcut")
	click(t, tt, "⌘⇧W")
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if !a.pane.recordingShortcut || h.Current != DefaultWindowShortcut {
		t.Fatal("accepted a single modifier")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pane.recordingShortcut || a.pane.name != "偏好设置" {
		t.Fatal("escape closed settings")
	}
	click(t, tt, "⌘⇧W")
	tt.Key(ui.Alt|ui.Ctrl, ui.KeyJ)
	tt.Frame()
	if h.Current != "Ctrl+Alt+J" {
		t.Fatal(h.Current)
	}
	click(t, tt, "关闭全局快捷键")
	if h.Current != "" {
		t.Fatal("still registered")
	}
	click(t, tt, "设置快捷键")
	tt.Key(ui.Super|ui.Shift, ui.Key3)
	tt.Frame()
	if h.Current != "Cmd+Shift+3" {
		t.Fatal(h.Current)
	}
	click(t, tt, "恢复默认快捷键")
	if h.Current != DefaultWindowShortcut {
		t.Fatal(h.Current)
	}
	a.prefs.Dark = true
	h.Current, h.Notice = "Ctrl+Alt+W", "⌘⇧W 不可用，暂用 ⌃⌥W。释放原键位后可点恢复默认。"
	tt.Frame()
	snapshot(t, tt, "shortcut-conflict")
}
