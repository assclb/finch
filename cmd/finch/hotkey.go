package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"

	"finch/internal/desktop"
	"github.com/egoist/mygo"
)

const alternateHotkey = "Ctrl+Alt+W"

// The shell owns the registration across preview, login and account changes.
type windowHotkey struct {
	desktop.WindowShortcut
	path       string
	register   func(string, func()) error
	unregister func(string)
	toggle     func()
}

func (s *shell) startHotkey() {
	s.hotkey = windowHotkey{
		path:       filepath.Join(s.root, "window-shortcut"),
		register:   mygo.GlobalShortcut.Register,
		unregister: mygo.GlobalShortcut.Unregister,
		toggle:     s.toggleWindow,
	}
	s.hotkey.start()
	log.Printf("显示/隐藏飞简 %s %s", s.hotkey.Current, s.hotkey.Notice)
}

func (h *windowHotkey) start() {
	h.startWith(desktop.DefaultWindowShortcut, alternateHotkey)
}

func (h *windowHotkey) startWith(def, alternate string) {
	h.Change = h.change
	key := def
	if data, err := os.ReadFile(h.path); err == nil {
		key = strings.TrimSpace(string(data))
		if key == "off" {
			return
		}
		if !desktop.ValidWindowShortcut(key) {
			h.Notice = "快捷键设置无效，请重新设置"
			return
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		h.Notice = "无法读取快捷键设置"
		return
	}
	if h.register(key, h.toggle) == nil {
		h.Current = key
		return
	}
	if key == def && alternate != "" && h.register(alternate, h.toggle) == nil {
		h.Current = alternate
		h.Notice = "默认快捷键不可用，暂用备用键位。释放原键位后可点恢复默认。"
		return
	}
	h.Notice = "快捷键不可用，请检查其他应用的设置或换一组键"
}

// Bind first, then persist. A conflict or disk error leaves the old binding usable.
func (h *windowHotkey) change(key string) {
	if key != "" && !desktop.ValidWindowShortcut(key) {
		h.Notice = "请使用两个以上修饰键和一个字母或数字"
		return
	}
	changed := key != "" && key != h.Current
	if changed && h.register(key, h.toggle) != nil {
		h.Notice = "快捷键不可用，请检查其他应用的设置或换一组键"
		return
	}
	value := key
	if value == "" {
		value = "off"
	}
	if err := h.save(value); err != nil {
		if changed {
			h.unregister(key)
		}
		h.Notice = "无法保存快捷键，已保留原设置"
		return
	}
	if h.Current != "" && h.Current != key {
		h.unregister(h.Current)
	}
	h.Current, h.Notice = key, ""
}

func (h *windowHotkey) save(value string) error {
	f, err := os.CreateTemp(filepath.Dir(h.path), ".window-shortcut-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(value + "\n")
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), h.path)
}

func (h *windowHotkey) stop() {
	if h.Current != "" {
		h.unregister(h.Current)
		h.Current = ""
	}
}

func (s *shell) toggleWindow() {
	w := s.window
	if s.quitting || w == nil || w.IsDestroyed() {
		return
	}
	if mygo.App.IsActive() && !mygo.App.IsHidden() && w.IsVisible() && !w.IsMinimized() {
		// AppKit hides the whole app, including any attached sheet, and
		// gives focus back to the previous application without closing us.
		s.save()
		if s.app != nil {
			s.app.HidePreview()
		}
		mygo.App.Hide()
		return
	}
	s.reveal()
}
