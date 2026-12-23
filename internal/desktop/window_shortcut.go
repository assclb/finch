package desktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

const DefaultShotShortcut = "Cmd+Shift+A"
const DefaultOCRShortcut = "Ctrl+Alt+T"
const DefaultWindowShortcut = "Cmd+Shift+W"

type WindowShortcut struct {
	Current, Notice string
	Change          func(string)
}

// Require a chord so typing in other apps and single-modifier shortcuts
// (including Cmd+W and Cmd+Q) stay available.
var shortcutChords = []struct {
	mods          ui.Modifiers
	prefix, label string
}{
	{ui.Super | ui.Shift, "Cmd+Shift+", "⌘⇧"},
	{ui.Ctrl | ui.Alt, "Ctrl+Alt+", "⌃⌥"},
	{ui.Ctrl | ui.Super, "Ctrl+Cmd+", "⌃⌘"},
	{ui.Alt | ui.Super, "Alt+Cmd+", "⌥⌘"},
	{ui.Alt | ui.Shift, "Alt+Shift+", "⌥⇧"},
	{ui.Ctrl | ui.Shift, "Ctrl+Shift+", "⌃⇧"},
	{ui.Ctrl | ui.Alt | ui.Super, "Ctrl+Alt+Cmd+", "⌃⌥⌘"},
	{ui.Ctrl | ui.Alt | ui.Shift, "Ctrl+Alt+Shift+", "⌃⌥⇧"},
	{ui.Ctrl | ui.Super | ui.Shift, "Ctrl+Cmd+Shift+", "⌃⌘⇧"},
	{ui.Alt | ui.Super | ui.Shift, "Alt+Cmd+Shift+", "⌥⌘⇧"},
	{ui.Ctrl | ui.Alt | ui.Super | ui.Shift, "Ctrl+Alt+Cmd+Shift+", "⌃⌥⌘⇧"},
}

func windowShortcutLabel(key string) string {
	for _, chord := range shortcutChords {
		s, ok := strings.CutPrefix(key, chord.prefix)
		if ok && len(s) == 1 && (s[0] >= 'A' && s[0] <= 'Z' || s[0] >= '0' && s[0] <= '9') {
			return chord.label + s
		}
	}
	return ""
}

func ValidWindowShortcut(key string) bool { return windowShortcutLabel(key) != "" }

func captureWindowShortcut(c *ui.Context) string {
	for _, chord := range shortcutChords {
		if chord.mods != c.Modifiers() {
			continue
		}
		for k := ui.KeyA; k <= ui.KeyZ; k++ {
			if c.Shortcut(chord.mods, k) {
				return chord.prefix + string(rune('A'+k-ui.KeyA))
			}
		}
		for k := ui.Key0; k <= ui.Key9; k++ {
			if c.Shortcut(chord.mods, k) {
				return chord.prefix + string(rune('0'+k-ui.Key0))
			}
		}
	}
	return ""
}

func (a *App) windowShortcutRow(c *ui.Context) {
	a.shortcutRow(c, a.WindowShortcut, "显示/隐藏飞简", DefaultWindowShortcut)
	a.shortcutRow(c, a.ShotShortcut, "截图与贴图", DefaultShotShortcut)
	a.shortcutRow(c, a.OCRShortcut, "截图提取文字", DefaultOCRShortcut)
}

func (a *App) shortcutRow(c *ui.Context, h *WindowShortcut, title, def string) {
	if h == nil || h.Change == nil {
		return
	}
	pal := colors(c)
	p := a.pane
	if p.recordingShortcut && p.shortcutTitle == title {
		if key := captureWindowShortcut(c); key != "" {
			p.recordingShortcut = false
			h.Change(key)
		}
	}
	box := ui.Column(c.Key(title)).Gap(5)
	if c.Theme().Dark {
		box.PaddingY(8).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule)
	}
	box.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(14).TextColor(pal.ink)
			ui.Spacer(c)
			if p.recordingShortcut && p.shortcutTitle == title {
				if action(c, "取消录制") {
					p.recordingShortcut = false
				}
				return
			}
			label := windowShortcutLabel(h.Current)
			if label == "" {
				label = "设置快捷键"
			}
			if action(c, label) {
				p.recordingShortcut = true
				p.shortcutTitle = title
			}
			if h.Current != def && tool(c, "恢复默认快捷键", "arrow.counterclockwise", false) {
				h.Change(def)
			}
			if h.Current != "" && tool(c, "关闭全局快捷键", "xmark", false) {
				h.Change("")
			}
		})
		hint, col := "全局快捷键，点击键位可修改", pal.muted
		switch {
		case p.recordingShortcut && p.shortcutTitle == title:
			hint = "请按至少两个修饰键和一个字母或数字，Esc 取消"
		case h.Notice != "":
			hint, col = h.Notice, pal.draft
		case h.Current == "":
			hint = "全局快捷键已关闭"
		}
		ui.Text(c, hint).FontSize(12).TextColor(col)
	})
}
