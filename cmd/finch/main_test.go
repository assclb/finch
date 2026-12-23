package main

import (
	"testing"

	"finch/internal/account"
	"finch/internal/desktop"

	"github.com/egoist/mygo/ui"
)

func TestShellTitle(t *testing.T) {
	s := &shell{}
	if got := s.title(); got != desktop.AppName+" · 离线预览" {
		t.Fatalf("preview title = %q", got)
	}
	s.creds = &account.Credentials{UserName: "张三"}
	if got := s.title(); got != desktop.AppName+" · 张三" {
		t.Fatalf("connected title = %q", got)
	}
	s.creds = &account.Credentials{UserID: "42"}
	if got := s.title(); got != desktop.AppName+" · 42" {
		t.Fatalf("fallback title = %q", got)
	}
}

func TestLoginViewBuilds(t *testing.T) {
	l := &loginWindow{shell: &shell{}, status: "用飞书手机 App 扫码登录"}
	tt := ui.NewTester(l.view, 440, 590)
	tt.Frame()
	if !tt.HasText("登录飞书") || !tt.HasText("用飞书手机 App 扫码登录") {
		t.Fatal("login view is missing its labels")
	}
	l.failed = true
	l.detail = "二维码已过期，请刷新"
	tt.Frame()
	if !tt.HasText("刷新二维码") {
		t.Fatal("failed login has no refresh button")
	}
	l.pending = &account.Credentials{UserID: "42"}
	l.failed = true
	tt.Frame()
	if !tt.HasText("重试读取连接密钥") || !tt.HasText("重新扫码") {
		t.Fatal("pending login has no retry controls")
	}
}

func TestRestoringHidesPreview(t *testing.T) {
	s := &shell{root: t.TempDir(), restoring: true}
	if err := s.startPreview(); err != nil {
		t.Fatal(err)
	}
	defer s.shutdown()
	s.app.SetBadge = nil // The headless tester does not run a macOS Dock event loop.
	tt := ui.NewTester(s.View, 730, 520)
	tt.Frame()
	if _, found := tt.Find("输入消息"); found || !tt.HasText("正在恢复飞书会话") || s.title() != desktop.AppName+" · 正在连接" {
		t.Fatal("preview visible during startup")
	}
	s.restoring = false
	tt.Frame()
	if !tt.HasText("离线预览") {
		t.Fatal("missing preview identity")
	}
}
