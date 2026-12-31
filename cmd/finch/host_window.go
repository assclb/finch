// Native macOS window lifecycle, appearance sync, system notifications, and
// host hook wiring between the shell and internal/desktop.App.
package main

import (
	"log"
	"time"

	"finch/internal/account"
	"finch/internal/desktop"
	"finch/internal/localapi"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (s *shell) openWindow() error {
	window := mygo.NewWindow(mygo.WindowOptions{
		Title: s.title(), Width: 1050, Height: 730, MinWidth: 730, MinHeight: 520,
		TitleBarStyle: mygo.TitleBarHiddenInset, TitleBarHeight: 52, Content: ui.View(s.View),
	})
	s.window = window
	window.OnShow(func() { s.ensureVisible() })
	window.OnFocus(func() { s.ensureVisible() })
	window.OnRestore(func() { s.ensureVisible() })
	window.OnClose(func(e *mygo.CloseEvent) {
		keepBg := s.loadPrefs().Background
		if s.app != nil {
			keepBg = s.app.KeepInBackground()
		}
		if !s.quitting && keepBg {
			e.PreventDefault()
			s.save()
			if s.app != nil {
				s.app.HidePreview()
			}
			window.Hide()
		}
	})
	window.OnClosed(func() {
		s.save()
		s.shutdown()
	})
	return nil
}

func (s *shell) applyTheme(c *ui.Context) {
	if s.app != nil {
		s.app.ApplyTheme(c)
		return
	}
	desktop.ApplyPrefsTheme(c, s.loadPrefs(), mygo.Theme.IsDark)
}

func (s *shell) applyHostTheme(p desktop.Preferences) {
	switch {
	case p.FollowSystemTheme:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	case p.Dark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeLight)
	}
}

func (s *shell) clearNotifications() {
	s.notifMu.Lock()
	old := s.notifs
	s.notifs = nil
	s.notifMu.Unlock()
	for _, n := range old {
		if n != nil {
			n.Close()
		}
	}
}

func (s *shell) notify(title, body string, open func()) {
	gen := s.currentAuthGen()
	n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body})
	n.OnClick(func() {
		if s.currentAuthGen() != gen {
			return
		}
		if s.window != nil && !s.window.IsDestroyed() {
			if open != nil {
				open()
			}
			s.reveal()
		}
	})
	s.notifMu.Lock()
	s.notifs = append(s.notifs, n)
	var evicted []*mygo.Notification
	if len(s.notifs) > 8 {
		evicted = append(evicted, s.notifs[:len(s.notifs)-8]...)
		s.notifs = s.notifs[len(s.notifs)-8:]
	}
	s.notifMu.Unlock()
	for _, old := range evicted {
		old.Close()
	}
	go func() {
		if err := n.Show(); err != nil {
			log.Printf("系统通知不可用: %v", err)
		}
	}()
}

func (s *shell) windowFocused() bool {
	w := s.window
	return w != nil && !w.IsDestroyed() && mygo.App.IsActive() && !mygo.App.IsHidden() && w.IsVisible() && !w.IsMinimized() && w.IsFocused()
}

func (s *shell) wire(app *desktop.App) {
	s.wireFor(app, nil, false)
}

func (s *shell) wireFor(app *desktop.App, creds *account.Credentials, migratedLegacy bool) {
	s.wireCapture(app)
	app.ApplyPreferences(s.loadPrefsFor(creds, migratedLegacy))
	app.SystemDark = mygo.Theme.IsDark
	app.SavePreferences = func(p desktop.Preferences) {
		s.savePrefsFor(creds, p)
		s.applyHostTheme(p)
	}
	app.WindowFocused = s.windowFocused
	app.SetWake(func(fn func()) {
		if w := s.window; w != nil && !w.IsDestroyed() {
			w.Update(func() {
				if s.app == app && !s.quitting {
					fn()
				}
			})
		}
	})
	app.WindowShortcut = &s.hotkey.WindowShortcut
	app.Notify = s.notify
	app.PickFiles = func(images bool) ([]string, error) {
		opts := mygo.OpenDialogOptions{Title: "选择文件", ButtonLabel: "添加", Multiple: true, Parent: s.window}
		if images {
			opts.Title = "选择图片"
			opts.Filters = []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp"}}}
		}
		return mygo.Dialog.Open(opts)
	}
	app.SaveFile = func(name string) (string, error) {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: s.window, Title: "另存为", DefaultPath: name, ButtonLabel: "保存", CreateDirectories: true})
	}
	app.SetBadge = mygo.App.SetBadgeCount
	app.OnIncomingMessage = func(ev desktop.IncomingEvent) {
		localEv := incomingToLocalEvent(ev)
		if s.events != nil {
			s.events.Publish(localEv)
		}
		if s.triggers != nil {
			s.triggers.Dispatch(localEv, app.BotReplyGate())
		}
	}
	app.OnBotGateChanged = func(open bool) {
		if s.events != nil {
			s.events.Publish(localapi.Event{Type: "gate", GateOpen: open})
		}
	}
	if s.triggers != nil {
		app.LoadTriggers = s.triggers.Config
		app.SaveTriggers = s.triggers.SaveConfig
		app.TriggerLogs = s.triggers.Logs
	}
	app.OpenLogin = s.showLogin
	app.Logout = func() {
		if w := s.window; w != nil && !w.IsDestroyed() {
			w.Update(s.logout)
		} else {
			s.logout()
		}
	}
}

func (s *shell) syncOnWake() {
	if s.app == nil || s.creds == nil || s.restoring || s.quitting {
		return
	}
	now := time.Now()
	if !s.lastWakeSync.IsZero() && now.Sub(s.lastWakeSync) < 45*time.Second {
		return
	}
	s.lastWakeSync = now
	s.app.WakeSync()
}

func (s *shell) ensureVisible() {
	if s.app == nil || s.window == nil || s.window.IsDestroyed() {
		return
	}
	if !mygo.App.IsHidden() && s.window.IsVisible() && !s.window.IsMinimized() {
		s.app.ShowPreview()
		s.syncOnWake()
		s.window.Invalidate()
	}
}

func (s *shell) reveal() {
	if s.window == nil || s.window.IsDestroyed() {
		return
	}
	if s.app != nil {
		s.app.ShowPreview()
		s.syncOnWake()
	}
	if mygo.App.IsHidden() {
		mygo.App.Show()
	}
	if s.window.IsMinimized() {
		s.window.Restore()
	}
	s.window.Show()
	if s.login != nil && s.login.win != nil && !s.login.win.IsDestroyed() {
		s.login.win.Focus()
	} else {
		s.window.Focus()
	}
	s.window.Invalidate()
}
