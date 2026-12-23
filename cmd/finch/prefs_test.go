package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"finch/internal/desktop"
)

func TestShellPrefsRoundTripAndDefault(t *testing.T) {
	dir := t.TempDir()
	s := &shell{root: dir}
	def := s.loadPrefs()
	if !def.Alerts || def.AutoRead {
		t.Fatal("default prefs should enable system notifications and disable global auto-read")
	}

	want := desktop.Preferences{
		Alerts:            true,
		GroupMentionsOnly: true,
		AutoRead:          false,
		AutoReadWhitelist: []string{"chat-1", "chat-2"},
		Background:        true,
		Compact:           true,
		Dark:              true,
		Font:              2,
	}
	s.savePrefs(want)

	restarted := &shell{root: dir}
	if got := restarted.loadPrefs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reloaded prefs = %+v, want %+v", got, want)
	}

	// Corrupted file falls back safely to defaults.
	if err := os.WriteFile(filepath.Join(dir, "preferences.json"), []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	fallback := &shell{root: dir}
	if got := fallback.loadPrefs(); !reflect.DeepEqual(got, desktop.DefaultPreferences()) {
		t.Fatalf("corrupted fallback = %+v, want %+v", got, desktop.DefaultPreferences())
	}
}
