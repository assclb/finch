// Account lifecycle management for the desktop host: isolated per-account
// storage directories, session resume, keepalive probes, and clean logout.
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"finch/internal/account"
	"finch/internal/desktop"
	"finch/internal/im/storage"
)

func accountDirKey(region account.Region, creds *account.Credentials) string {
	reg := strings.TrimSpace(region.Name)
	if reg == "" {
		reg = "feishu"
	}
	uid := ""
	if creds != nil {
		uid = strings.TrimSpace(creds.UserID)
	}
	var b strings.Builder
	b.WriteString(reg)
	b.WriteByte('-')
	for i := 0; i < len(uid); i++ {
		c := uid[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	if b.Len() == len(reg)+1 {
		b.WriteString("default")
	}
	return b.String()
}

func (s *shell) liveDirFor(creds *account.Credentials) string {
	return filepath.Join(s.liveDir(), accountDirKey(s.region, creds))
}

// prepareLiveDir returns an account-isolated Live directory, migrating legacy
// shared Live/chat.sqlite + Live/Media exactly once for the first account that
// upgrades so existing drafts, stars and cached media are preserved seamlessly.
func (s *shell) prepareLiveDir(creds *account.Credentials) (dir string, migrated bool, err error) {
	dir = s.liveDirFor(creds)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", false, err
	}
	legacyRoot := s.liveDir()
	legacyDB := filepath.Join(legacyRoot, "chat.sqlite")
	marker := filepath.Join(legacyRoot, ".migrated")
	targetDB := filepath.Join(dir, "chat.sqlite")
	if _, errTarget := os.Stat(targetDB); os.IsNotExist(errTarget) {
		if _, errLegacy := os.Stat(legacyDB); errLegacy == nil {
			if _, errMark := os.Stat(marker); os.IsNotExist(errMark) {
				moved := true
				for _, suffix := range []string{"", "-wal", "-shm"} {
					src := legacyDB + suffix
					if _, e := os.Stat(src); e == nil {
						if rErr := os.Rename(src, targetDB+suffix); rErr != nil {
							moved = false
						}
					}
				}
				legacyMedia := filepath.Join(legacyRoot, "Media")
				if _, e := os.Stat(legacyMedia); e == nil {
					_ = os.Rename(legacyMedia, filepath.Join(dir, "Media"))
				}
				if moved {
					_ = os.WriteFile(marker, []byte(accountDirKey(s.region, creds)+"\n"), 0600)
					migrated = true
				}
			}
		}
	}
	return dir, migrated, nil
}

func (s *shell) currentAuthGen() uint64 {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	return s.authGen
}

// resume validates saved credentials in the background while keeping the
// offline preview hidden until the session check finishes.
func (s *shell) resume(creds *account.Credentials) {
	if creds.AppKey == "" {
		window := s.window
		if window != nil && !window.IsDestroyed() {
			window.Update(func() { s.showLoginPending(creds) })
		}
		return
	}
	window := s.window
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		ok, checkErr := account.Check(ctx, s.region, creds)
		cancel()
		if window.IsDestroyed() {
			return
		}
		window.Update(func() {
			if window.IsDestroyed() || s.quitting || !s.restoring {
				return
			}
			s.restoring = false
			defer func() { window.SetTitle(s.title()); window.Invalidate() }()
			if s.creds != nil {
				return
			}
			if (checkErr == nil && !ok) || errors.Is(checkErr, account.ErrExpired) {
				_ = s.ensurePreview()
				s.showLogin()
				return
			}
			if err := s.activate(creds); err != nil {
				log.Print("恢复飞书连接失败")
				_ = s.ensurePreview()
				s.showLogin()
			}
		})
	}()
}

// activate replaces the current app with a connected one. It runs on the main
// thread because the view may be building at any moment.
func (s *shell) activate(creds *account.Credentials) error {
	// Quiesce and persist the outgoing app first so re-authenticating the same
	// account never races between old SaveLocal and new pruneOrphanMedia.
	oldApp, oldDB, oldCancel, oldSession, oldCreds := s.app, s.db, s.cancel, s.session, s.creds
	if oldApp != nil {
		s.savePrefsFor(oldCreds, oldApp.Preferences())
		if err := oldApp.SaveLocal(); err != nil {
			log.Print("保存本地状态失败")
		}
	}
	s.clearNotifications()

	session, err := account.Open(s.region, creds)
	if err != nil {
		return err
	}
	dir, migrated, err := s.prepareLiveDir(creds)
	if err != nil {
		session.Close()
		return err
	}
	// If re-activating the exact same account directory, close the previous DB
	// handle first so SQLite never holds overlapping handles on the same file.
	sameAccount := oldCreds != nil && accountDirKey(s.region, oldCreds) == accountDirKey(s.region, creds)
	if sameAccount && oldDB != nil {
		oldDB.Close()
		oldDB = nil
	}
	db, err := storage.Open(filepath.Join(dir, "chat.sqlite"))
	if err != nil {
		session.Close()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	app := desktop.NewReconnectingSession(ctx, db, session.Client, session.Dial)
	if err = app.UseMediaDir(filepath.Join(dir, "Media")); err == nil {
		err = app.RestoreLocal()
	}
	if err != nil {
		cancel()
		db.Close()
		session.Close()
		return err
	}
	s.wireFor(app, creds, migrated)
	app.ReportInbox = s.logInbox
	app.AuthExpired = func() {
		if s.app != app {
			return
		}
		s.notify("飞书登录已失效", "请重新扫码登录", func() { s.reveal() })
		if w := s.window; w != nil && !w.IsDestroyed() {
			w.Update(func() {
				if s.app == app {
					s.reveal()
					s.showLogin()
				}
			})
		}
	}

	s.authMu.Lock()
	s.authGen++
	gen := s.authGen
	s.app, s.db, s.cancel, s.creds, s.session = app, db, cancel, creds, session
	s.lastWakeSync = time.Now()
	s.authMu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	if oldSession != nil {
		oldSession.Close()
	}
	if oldApp != nil {
		oldApp.CloseMedia()
	}
	if oldDB != nil {
		oldDB.Close()
	}
	go s.keepalive(ctx, session, creds, gen)
	if w := s.window; w != nil && !w.IsDestroyed() {
		w.SetTitle(s.title())
		w.Invalidate()
	}
	return nil
}

// keepalive refreshes the browser cookies and probes the session every four
// hours, matching standard browser-session maintenance.
func (s *shell) keepalive(ctx context.Context, session *account.Session, creds *account.Credentials, gen uint64) {
	auth := time.NewTicker(4 * time.Hour)
	feed := time.NewTicker(5 * time.Minute)
	defer auth.Stop()
	defer feed.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-feed.C:
			if w := s.window; w != nil && !w.IsDestroyed() {
				w.Update(func() {
					if s.currentAuthGen() == gen && s.app != nil {
						s.app.RefreshInbox()
					}
				})
			}
		case <-auth.C:
			probe, cancel := context.WithTimeout(ctx, time.Minute)
			err := session.Keepalive(probe)
			cancel()
			if err != nil {
				log.Print("保持飞书登录失败: ", err)
				if errors.Is(err, account.ErrExpired) {
					if w := s.window; w != nil && !w.IsDestroyed() {
						w.Update(func() {
							if s.currentAuthGen() == gen && s.app != nil && s.app.AuthExpired != nil {
								s.app.AuthExpired()
							}
						})
					}
					return
				}
				continue
			}
			s.authMu.Lock()
			stillActive := s.authGen == gen && ctx.Err() == nil
			if stillActive {
				if err := creds.Save(s.accountDir()); err != nil {
					log.Print("保存登录凭证失败: ", err)
				}
			}
			s.authMu.Unlock()
		}
	}
}

func (s *shell) logout() {
	s.save()
	s.clearNotifications()
	s.authMu.Lock()
	s.authGen++
	oldApp, oldDB, oldCancel, oldSession := s.app, s.db, s.cancel, s.session
	s.app, s.db, s.cancel, s.creds, s.session, s.restoring = nil, nil, nil, nil, nil, false
	if oldCancel != nil {
		oldCancel()
	}
	if err := account.Remove(s.accountDir()); err != nil {
		log.Printf("清除登录凭证失败: %v", err)
	}
	s.authMu.Unlock()

	if oldSession != nil {
		oldSession.Close()
	}
	if oldApp != nil {
		oldApp.CloseMedia()
	}
	if oldDB != nil {
		oldDB.Close()
	}
	if err := s.startPreview(); err != nil {
		log.Printf("退出登录后初始化预览失败: %v", err)
	}
	if w := s.window; w != nil && !w.IsDestroyed() {
		w.SetTitle(s.title())
		w.Invalidate()
	}
	s.showLogin()
}

func (s *shell) showLogin() {
	if s.login == nil {
		s.login = &loginWindow{shell: s}
	}
	s.login.open()
}

func (s *shell) showLoginPending(creds *account.Credentials) {
	if s.login == nil {
		s.login = &loginWindow{shell: s}
	}
	s.login.openPending(creds)
}
