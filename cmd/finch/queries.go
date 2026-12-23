package main

import (
	"context"
	"log"

	"finch/internal/localapi"
	"finch/internal/query"
	"finch/internal/screenshot"

	"github.com/egoist/mygo"
)

func (s *shell) startQueries() {
	window := s.window
	listener, err := localapi.Listen(s.root, func(ctx context.Context, q localapi.Request) localapi.Reply {
		var snap query.Snapshot
		// Merely reading state must not schedule a frame or wake a hidden window.
		mygo.RunOnMain(func() {
			if ctx.Err() != nil || s.quitting || s.app == nil || window.IsDestroyed() || s.restoring {
				return
			}
			snap = s.app.QuerySnapshot(q.Command)
			if q.Command == "status" {
				snap.Status["window_visible"] = !mygo.App.IsHidden() && window.IsVisible() && !window.IsMinimized()
				snap.Status["window_focused"] = window.IsFocused()
				snap.Status["window_shortcut"] = s.hotkey.Current
				if screenshot.Available {
					snap.Status["screenshot_shortcut"] = s.shot.Current
					snap.Status["ocr_shortcut"] = s.ocr.Current
					snap.Status["screenshot_active"], snap.Status["pinned_images"], snap.Status["screen_capture_allowed"] = screenshot.State()
				}
			}
		})
		if ctx.Err() != nil {
			return localapi.Fail("timeout", "等待桌面状态超时")
		}
		if snap.Store == nil {
			return localapi.Fail("not_ready", "飞简正在恢复连接或退出")
		}
		return snap.Run(q)
	})
	if err != nil {
		log.Print("本机 CLI 暂不可用，请检查是否打开了多个飞简实例")
		return
	}
	window.OnClosed(func() { listener.Close() })
}
