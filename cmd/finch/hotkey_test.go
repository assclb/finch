package main

import (
	"errors"
	"path/filepath"
	"testing"

	"finch/internal/desktop"
)

func TestWindowHotkeyConflictAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-shortcut")
	const def = desktop.DefaultWindowShortcut
	bound := map[string]bool{def: true}
	start := func() *windowHotkey {
		h := &windowHotkey{path: path, register: func(key string, _ func()) error {
			if bound[key] {
				return errors.New("busy")
			}
			bound[key] = true
			return nil
		}, unregister: func(key string) { delete(bound, key) }}
		h.start()
		return h
	}
	h := start()
	if h.Current != alternateHotkey || h.Notice == "" || !bound[alternateHotkey] {
		t.Fatal("did not fall back", h)
	}
	h.change(def)
	if !bound[def] || !bound[alternateHotkey] || h.Current != alternateHotkey || h.Notice == "" {
		t.Fatal("lost binding on conflict")
	}
	h.change("Cmd+W")
	if bound["Cmd+W"] || h.Current != alternateHotkey {
		t.Fatal("single modifier accepted")
	}
	delete(bound, def)
	h.change(def)
	if !bound[def] || bound[alternateHotkey] || h.Notice != "" {
		t.Fatal("reset did not switch keys")
	}
	h.change("Ctrl+Alt+J")
	h.stop()
	if len(bound) != 0 {
		t.Fatal("quit left bindings", bound)
	}
	h = start()
	if h.Current != "Ctrl+Alt+J" || !bound[h.Current] {
		t.Fatal("lost custom shortcut")
	}
	h.path = filepath.Join(path, "not-a-directory")
	h.change(def)
	if bound[def] || !bound["Ctrl+Alt+J"] || h.Notice == "" {
		t.Fatal("disk error lost previous key")
	}
	h.path = path
	h.change("")
	h = start()
	if h.Current != "" || len(bound) != 0 {
		t.Fatal("did not persist disabled state")
	}
}
