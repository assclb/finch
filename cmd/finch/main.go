// Command finch is the macOS desktop host for 飞简.
// It opens the last authenticated account when its saved session is valid, and
// otherwise starts in local playback mode with a QR login entry.
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"finch/internal/account"
	"finch/internal/desktop"
	"finch/internal/im/storage"
	"finch/internal/trigger"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type shell struct {
	region account.Region
	root   string

	hotkey, shot, ocr windowHotkey
	window            *mygo.Window
	app               *desktop.App
	db                *storage.Store
	cancel            context.CancelFunc
	creds             *account.Credentials
	session           *account.Session
	login             *loginWindow
	prefs             desktop.Preferences
	prefsLoaded       bool
	themeOff          func()
	events            *eventHub
	triggers          *trigger.Runner

	authMu       sync.Mutex
	authGen      uint64
	notifMu      sync.Mutex
	notifs       []*mygo.Notification
	lastWakeSync time.Time

	restoring bool
	quitting  bool
	once      sync.Once
}

func main() {
	config, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	app := &shell{region: account.Feishu, root: filepath.Join(config, "Finch"), events: newEventHub()}
	app.triggers = trigger.NewRunner(app.root, func() {
		if w := app.window; w != nil && !w.IsDestroyed() {
			w.Invalidate()
		}
	})
	loginOnStart := false
	for _, arg := range os.Args[1:] {
		if arg == "-login" || arg == "--login" {
			loginOnStart = true
		}
	}
	mygo.App.SetName(desktop.AppName)
	mygo.App.WhenReady(func() {
		saved, loadErr := account.Load(app.accountDir())
		app.restoring = !loginOnStart && loadErr == nil && saved.AppKey != ""
		if !app.restoring {
			if err = app.ensurePreview(); err != nil {
				log.Fatal(err)
			}
		}
		if err = app.openWindow(); err != nil {
			log.Fatal(err)
		}
		app.startHotkey()
		app.startCaptureKeys()
		app.startQueries()
		app.applyHostTheme(app.loadPrefs())
		app.themeOff = mygo.Theme.OnUpdated(func() {
			if w := app.window; w != nil && !w.IsDestroyed() {
				w.Invalidate()
			}
		})
		if loginOnStart || loadErr != nil {
			app.showLogin()
		} else {
			app.resume(saved)
		}
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
			app.quitting = true
			if app.triggers != nil {
				app.triggers.Close()
			}
			app.save()
		})
		mygo.App.OnQuitCanceled(func() { app.quitting = false })
		mygo.App.OnMemoryWarning(func() {
			if app.app != nil {
				app.app.TrimImages()
			}
		})
		mygo.App.OnActivate(func(visible bool) {
			if !app.quitting {
				if !visible {
					app.reveal()
				} else {
					app.ensureVisible()
				}
			}
		})
		mygo.App.OnDidBecomeActive(func() {
			if !app.quitting {
				app.ensureVisible()
			}
		})
	})
	if err = mygo.App.Run(); err != nil {
		log.Print(err)
	}
}

func (s *shell) accountDir() string { return filepath.Join(s.root, "Account") }
func (s *shell) previewDir() string { return filepath.Join(s.root, "Preview") }
func (s *shell) liveDir() string    { return filepath.Join(s.root, "Live") }

func (s *shell) ensurePreview() error {
	if s.app != nil {
		return nil
	}
	return s.startPreview()
}

func (s *shell) startPreview() error {
	dir := s.previewDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	db, err := storage.Open(filepath.Join(dir, "chat.sqlite"))
	if err != nil {
		return err
	}
	app, err := desktop.OpenLocal(db, time.Now(), filepath.Join(dir, "Media"))
	if err != nil {
		db.Close()
		return err
	}
	s.db, s.app = db, app
	s.wire(app)
	return nil
}

func (s *shell) View(c *ui.Context) {
	if s.restoring {
		s.applyTheme(c)
		ui.Column(c).Fill().Center().Background(c.Theme().Background).Children(func() {
			ui.Text(c, "正在恢复飞书会话…").FontSize(14).TextColor(c.Theme().TextMuted)
		})
		return
	}
	if s.app != nil {
		if s.window != nil && s.window.IsVisible() && !mygo.App.IsHidden() && !s.window.IsMinimized() {
			s.app.ShowPreview()
		}
		s.app.View(c)
	}
}

func (s *shell) title() string {
	if s.restoring {
		return desktop.AppName + " · 正在连接"
	}
	if s.creds != nil {
		name := s.creds.UserName
		if name == "" {
			name = s.creds.UserID
		}
		return desktop.AppName + " · " + name
	}
	return desktop.AppName + " · 离线预览"
}

func (s *shell) save() {
	if s.app != nil {
		s.savePrefsFor(s.creds, s.app.Preferences())
		if err := s.app.SaveLocal(); err != nil {
			log.Print("保存本地状态失败")
		}
	}
}

func (s *shell) shutdown() {
	s.once.Do(func() {
		s.clearNotifications()
		if s.themeOff != nil {
			s.themeOff()
			s.themeOff = nil
		}
		s.hotkey.stop()
		s.shot.stop()
		s.ocr.stop()
		if s.login != nil {
			s.login.close()
		}
		if s.cancel != nil {
			s.cancel()
		}
		if s.app != nil {
			s.app.CloseMedia()
		}
		if s.session != nil {
			s.session.Close()
		}
		if s.db != nil {
			s.db.Close()
		}
		s.app, s.db, s.session = nil, nil, nil
	})
}
