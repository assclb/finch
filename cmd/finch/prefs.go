package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"

	"finch/internal/account"
	"finch/internal/desktop"
)

type accountReadPrefs struct {
	AutoRead          bool     `json:"AutoRead,omitempty"`
	AutoReadWhitelist []string `json:"AutoReadWhitelist,omitempty"`
}

func (s *shell) prefsPath() string { return filepath.Join(s.root, "preferences.json") }

func (s *shell) loadPrefs() desktop.Preferences {
	if s.prefsLoaded {
		return s.prefs
	}
	prefs := desktop.DefaultPreferences()
	if s.root != "" {
		data, err := os.ReadFile(s.prefsPath())
		if err == nil {
			if unmarshalErr := json.Unmarshal(data, &prefs); unmarshalErr != nil {
				log.Printf("读取偏好设置失败，使用默认设置: %v", unmarshalErr)
				prefs = desktop.DefaultPreferences()
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			log.Printf("读取偏好设置失败，使用默认设置: %v", err)
		}
	}
	s.prefs = prefs
	s.prefsLoaded = true
	return prefs
}

func (s *shell) savePrefs(prefs desktop.Preferences) {
	s.prefs = prefs
	s.prefsLoaded = true
	if s.root == "" {
		return
	}
	if err := writeJSONAtomic(s.prefsPath(), prefs); err != nil {
		log.Printf("保存偏好设置失败: %v", err)
	}
}

func (s *shell) readPrefsPath(creds *account.Credentials) string {
	return filepath.Join(s.liveDirFor(creds), "read_prefs.json")
}

// loadPrefsFor loads global appearance/notification preferences and overlays
// account-scoped auto-read settings so switching accounts never inherits a
// previous account's chat whitelist.
func (s *shell) loadPrefsFor(creds *account.Credentials, migratedLegacy bool) desktop.Preferences {
	prefs := s.loadPrefs()
	if creds == nil || creds.UserID == "" || s.root == "" {
		return prefs
	}
	path := s.readPrefsPath(creds)
	data, err := os.ReadFile(path)
	if err == nil {
		var rp accountReadPrefs
		if json.Unmarshal(data, &rp) == nil {
			prefs.AutoRead = rp.AutoRead
			prefs.AutoReadWhitelist = slices.Clone(rp.AutoReadWhitelist)
			return prefs
		}
	}
	if migratedLegacy {
		// One-time migration: preserve the existing user's read settings.
		_ = writeJSONAtomic(path, accountReadPrefs{
			AutoRead:          prefs.AutoRead,
			AutoReadWhitelist: slices.Clone(prefs.AutoReadWhitelist),
		})
		return prefs
	}
	prefs.AutoRead = false
	prefs.AutoReadWhitelist = nil
	return prefs
}

func (s *shell) savePrefsFor(creds *account.Credentials, prefs desktop.Preferences) {
	if creds == nil || creds.UserID == "" || s.root == "" {
		s.savePrefs(prefs)
		return
	}
	rp := accountReadPrefs{
		AutoRead:          prefs.AutoRead,
		AutoReadWhitelist: slices.Clone(prefs.AutoReadWhitelist),
	}
	if err := writeJSONAtomic(s.readPrefsPath(creds), rp); err != nil {
		log.Printf("保存账号已读设置失败: %v", err)
	}
	// Strip per-account chat whitelist from global preferences.json so another
	// account signing in later never sees chat IDs from this account.
	global := prefs
	global.AutoReadWhitelist = nil
	s.savePrefs(global)
}

func writeJSONAtomic(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	f, err := os.CreateTemp(filepath.Dir(path), ".prefs-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, path)
}
