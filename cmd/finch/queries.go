package main

import (
	"context"
	"errors"
	"log"

	"finch/internal/desktop"
	"finch/internal/localapi"
	"finch/internal/query"
	"finch/internal/screenshot"

	"github.com/egoist/mygo"
)

func (s *shell) startQueries() {
	window := s.window
	if s.events == nil {
		s.events = newEventHub()
	}
	listener, err := localapi.ListenWithStream(s.root, func(ctx context.Context, q localapi.Request) localapi.Reply {
		if q.Command == "reply" {
			return s.handleBotReply(ctx, q)
		}
		if q.Command == "react" {
			return s.handleBotReact(ctx, q)
		}
		if q.Command == "trigger_reload" {
			if s.triggers == nil {
				return localapi.Fail("unsupported", "当前飞简实例未启用触发器")
			}
			if err := s.triggers.Reload(); err != nil {
				return localapi.Fail("invalid_request", err.Error())
			}
			cfg := s.triggers.Config()
			return localapi.Reply{
				OK:    true,
				Scope: "desktop",
				Data: map[string]any{
					"enabled": cfg.Enabled,
					"rules":   len(cfg.Rules),
				},
			}
		}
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
	}, func(ctx context.Context, q localapi.Request, emit func(localapi.Event) error) {
		var mode string
		var gateOpen bool
		mygo.RunOnMain(func() {
			if s.quitting || s.app == nil || window.IsDestroyed() || s.restoring {
				return
			}
			gateOpen = s.app.BotReplyGate()
			snap := s.app.QuerySnapshot("status")
			mode = snap.Mode
		})
		if err := emit(localapi.Event{Type: "ready", Mode: mode, GateOpen: gateOpen}); err != nil {
			return
		}
		ch, unsub := s.events.Subscribe()
		defer unsub()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				if !matchesWatchFilter(q, ev) {
					continue
				}
				if err := emit(ev); err != nil {
					return
				}
			}
		}
	})
	if err != nil {
		log.Print("本机 CLI 暂不可用，请检查是否打开了多个飞简实例")
		return
	}
	window.OnClosed(func() { listener.Close() })
}

func (s *shell) handleBotReply(ctx context.Context, q localapi.Request) localapi.Reply {
	window := s.window
	var sendErr error
	ready := false
	mygo.RunOnMain(func() {
		if ctx.Err() != nil || s.quitting || s.app == nil || window.IsDestroyed() || s.restoring {
			return
		}
		ready = true
		sendErr = s.app.SendBotReply(q.Chat, q.ReplyTo, q.Root, q.InThread, q.Text)
		if sendErr == nil {
			window.Invalidate()
		}
	})
	if ctx.Err() != nil {
		return localapi.Fail("timeout", "等待桌面发送超时")
	}
	if !ready {
		return localapi.Fail("not_ready", "飞简正在恢复连接或退出")
	}
	if sendErr != nil {
		switch {
		case errors.Is(sendErr, desktop.ErrBotGateClosed):
			return localapi.Fail("gate_closed", sendErr.Error())
		case errors.Is(sendErr, desktop.ErrBotNotLive):
			return localapi.Fail("not_live", sendErr.Error())
		case errors.Is(sendErr, desktop.ErrBotUnknownChat):
			return localapi.Fail("unknown_chat", sendErr.Error())
		case errors.Is(sendErr, desktop.ErrBotCannotSend):
			return localapi.Fail("write_blocked", sendErr.Error())
		default:
			return localapi.Fail("invalid_request", sendErr.Error())
		}
	}
	return localapi.Reply{
		OK:    true,
		Mode:  "live",
		Scope: "desktop",
		Data: map[string]any{
			"queued":    true,
			"chat_id":   q.Chat,
			"reply_to":  q.ReplyTo,
			"root_id":   q.Root,
			"in_thread": q.InThread,
		},
	}
}

func (s *shell) handleBotReact(ctx context.Context, q localapi.Request) localapi.Reply {
	window := s.window
	var reactErr error
	ready := false
	mygo.RunOnMain(func() {
		if ctx.Err() != nil || s.quitting || s.app == nil || window.IsDestroyed() || s.restoring {
			return
		}
		ready = true
		reactErr = s.app.SendBotReaction(q.Chat, q.ID, q.Emoji, q.Remove)
		if reactErr == nil {
			window.Invalidate()
		}
	})
	if ctx.Err() != nil {
		return localapi.Fail("timeout", "等待桌面回应超时")
	}
	if !ready {
		return localapi.Fail("not_ready", "飞简正在恢复连接或退出")
	}
	if reactErr != nil {
		switch {
		case errors.Is(reactErr, desktop.ErrBotGateClosed):
			return localapi.Fail("gate_closed", reactErr.Error())
		case errors.Is(reactErr, desktop.ErrBotNotLive):
			return localapi.Fail("not_live", reactErr.Error())
		case errors.Is(reactErr, desktop.ErrBotUnknownChat):
			return localapi.Fail("unknown_chat", reactErr.Error())
		case errors.Is(reactErr, desktop.ErrBotCannotSend):
			return localapi.Fail("write_blocked", reactErr.Error())
		default:
			return localapi.Fail("invalid_request", reactErr.Error())
		}
	}
	return localapi.Reply{
		OK:    true,
		Mode:  "live",
		Scope: "desktop",
		Data: map[string]any{
			"queued":     true,
			"chat_id":    q.Chat,
			"message_id": q.ID,
			"emoji":      q.Emoji,
			"remove":     q.Remove,
		},
	}
}
