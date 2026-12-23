package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"finch/internal/account"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/ui"
)

// loginWindow is the native QR handshake. The web login page is not read and
// the session is never handed to a WebView.
type loginWindow struct {
	shell   *shell
	win     *mygo.Window
	cancel  context.CancelFunc
	mu      sync.Mutex
	image   ui.ImageSource
	status  string
	detail  string
	raw     string
	failed  bool
	done    bool
	pending *account.Credentials
}

func (l *loginWindow) open() {
	if l.showExisting() {
		l.refresh()
		return
	}
	l.create()
	l.refresh()
}

// openPending reopens a confirmed session that still lacks the connection key.
// It does not ask for another scan.
func (l *loginWindow) openPending(creds *account.Credentials) {
	if !l.showExisting() {
		l.create()
	}
	l.mu.Lock()
	l.image, l.pending, l.failed, l.done = nil, creds, true, false
	l.status, l.detail, l.raw = "登录已确认，正在读取连接密钥", "上次没有读取到连接密钥，可以重试，不需要重新扫码。", ""
	l.mu.Unlock()
	l.invalidate()
}

func (l *loginWindow) showExisting() bool {
	if l.win == nil || l.win.IsDestroyed() {
		return false
	}
	l.win.Show()
	l.win.Focus()
	return true
}

func (l *loginWindow) create() {
	window := l.shell.window
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "登录飞书 · 扫码", Width: 440, Height: 560, MinWidth: 380, MinHeight: 520,
		TitleBarStyle: mygo.TitleBarDefault, Content: ui.View(l.view),
		Parent: window, Modal: window != nil,
	})
	l.win = w
	w.Show()
	w.Focus()
	w.OnClosed(func() {
		l.stop()
		if l.win == w {
			l.win = nil
		}
	})
}

func (l *loginWindow) refresh() {
	l.stop()
	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	l.mu.Lock()
	l.image, l.detail, l.raw, l.failed, l.done, l.pending = nil, "", "", false, false, nil
	l.status = "正在获取登录二维码…"
	l.mu.Unlock()
	l.invalidate()
	go l.run(ctx)
}

// stop ends the current poll loop; the window can then be reused or closed.
func (l *loginWindow) stop() {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
}

func (l *loginWindow) run(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	login, err := account.NewLogin(l.shell.region)
	if err != nil {
		l.fail(err)
		return
	}
	if err = login.Init(ctx); err != nil {
		l.fail(err)
		return
	}
	l.setQR(login.QR(), "用飞书手机 App 扫码登录")
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				l.fail(errors.New("二维码已过期，请刷新"))
			}
			return
		case <-ticker.C:
		}
		step, err := login.Poll(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			l.setDetail("网络异常，正在重试…")
			continue
		}
		switch {
		case step.LoggedIn || step.NextStep != "" && step.NextStep != "qr_login_polling":
			l.setStatus("手机已确认，正在校验账号…")
			creds, err := login.Finish(ctx)
			if creds == nil {
				l.fail(err)
				return
			}
			if errors.Is(err, account.ErrAppKey) {
				l.keyPending(creds, err)
				return
			}
			if err != nil {
				l.fail(err)
				return
			}
			l.complete(creds)
			return
		case step.Scanned():
			l.setStatus("已扫码，请在手机上确认")
		case step.Expired():
			l.fail(errors.New("二维码已过期，请刷新"))
			return
		default:
			l.setStatus("用飞书手机 App 扫码登录")
		}
	}
}

// keyPending keeps the confirmed session so the user can retry the messenger
// page without scanning another QR code.
func (l *loginWindow) keyPending(creds *account.Credentials, err error) {
	if saveErr := creds.Save(l.shell.accountDir()); saveErr != nil {
		l.fail(saveErr)
		return
	}
	l.mu.Lock()
	l.pending = creds
	l.status, l.failed, l.done = "登录已确认，正在读取连接密钥", true, false
	l.detail = "会话已保存，但网页连接密钥还没准备好。可以重试，不需要重新扫码。"
	l.raw = err.Error()
	l.mu.Unlock()
	l.log(err)
	l.invalidate()
}

func (l *loginWindow) retryKey() {
	l.mu.Lock()
	creds := l.pending
	l.status, l.failed, l.detail, l.raw = "正在重试读取连接密钥…", false, "", ""
	l.mu.Unlock()
	l.invalidate()
	if creds == nil {
		l.refresh()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := creds.Reload(ctx, l.shell.region); err != nil {
			l.mu.Lock()
			l.status, l.failed = "仍然没有读取到连接密钥", true
			l.detail = "可以再次重试；如果一直失败，再重新扫码。"
			l.raw = err.Error()
			l.mu.Unlock()
			l.log(err)
			l.invalidate()
			return
		}
		if err := creds.Save(l.shell.accountDir()); err != nil {
			l.fail(err)
			return
		}
		l.mu.Lock()
		l.pending = nil
		l.mu.Unlock()
		l.complete(creds)
	}()
}

func (l *loginWindow) complete(creds *account.Credentials) {
	l.mu.Lock()
	l.pending = nil
	l.mu.Unlock()
	if err := creds.Save(l.shell.accountDir()); err != nil {
		l.fail(err)
		return
	}
	l.mu.Lock()
	l.done = true
	l.status = "登录成功，正在进入…"
	l.detail = ""
	l.mu.Unlock()
	l.invalidate()
	window := l.shell.window
	if window == nil || window.IsDestroyed() {
		return
	}
	window.Update(func() {
		if err := l.shell.activate(creds); err != nil {
			l.fail(err)
			return
		}
		if w := l.shell.window; w != nil && !w.IsDestroyed() {
			w.SetTitle(l.shell.title())
		}
		l.close()
	})
}

func (l *loginWindow) setQR(png []byte, status string) {
	if len(png) == 0 {
		l.fail(errors.New("二维码生成失败，请刷新"))
		return
	}
	src, err := ui.DecodeBitmap(png)
	if err != nil {
		l.fail(errors.New("二维码生成失败，请刷新"))
		return
	}
	l.mu.Lock()
	l.image, l.status, l.detail, l.raw, l.failed = src, status, "", "", false
	l.mu.Unlock()
	l.invalidate()
}

func (l *loginWindow) setStatus(status string) {
	l.mu.Lock()
	l.status, l.detail, l.raw, l.failed = status, "", "", false
	l.mu.Unlock()
	l.invalidate()
}

func (l *loginWindow) setDetail(detail string) {
	l.mu.Lock()
	l.detail = detail
	l.mu.Unlock()
	l.invalidate()
}

func (l *loginWindow) fail(err error) {
	l.mu.Lock()
	l.status, l.failed = "登录没有完成", true
	l.detail, l.raw = friendlyLoginError(err), err.Error()
	l.mu.Unlock()
	l.log(err)
	l.invalidate()
}

// log keeps the full error out of the narrow sheet but available when a real
// login fails. It never writes cookies.
func (l *loginWindow) log(err error) {
	root, err2 := os.UserConfigDir()
	if err2 != nil {
		return
	}
	dir := filepath.Join(root, "Finch")
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	file, err2 := os.OpenFile(filepath.Join(dir, "login.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err2 != nil {
		return
	}
	defer file.Close()
	fmt.Fprintf(file, "%s %v\n", time.Now().Format(time.RFC3339), err)
}

func (l *loginWindow) invalidate() {
	if w := l.win; w != nil && !w.IsDestroyed() {
		w.Invalidate()
	}
}

func (l *loginWindow) close() {
	l.stop()
	if w := l.win; w != nil && !w.IsDestroyed() {
		w.Destroy()
	}
	l.win = nil
}

func friendlyLoginError(err error) string {
	message := err.Error()
	switch {
	case strings.Contains(message, "stopped after 10 redirects"):
		return "飞书网页没有同步登录状态，请刷新二维码后重试。"
	case strings.Contains(message, "context deadline exceeded"):
		return "登录超时，请刷新二维码后重试。"
	}
	runes := []rune(message)
	if len(runes) > 140 {
		return string(runes[:140]) + "…"
	}
	return message
}

func (l *loginWindow) view(c *ui.Context) {
	if l.shell.app != nil {
		l.shell.applyTheme(c)
	}
	theme := c.Theme()
	l.mu.Lock()
	image, status, detail, raw, failed, done, pending := l.image, l.status, l.detail, l.raw, l.failed, l.done, l.pending != nil
	l.mu.Unlock()
	ui.Column(c).Fill().Background(theme.Background).Padding(28).Gap(16).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "登录飞书").FontSize(20).FontWeight(700).TextColor(theme.Text)
		ui.Text(c, "飞简使用飞书自己的扫码登录，只在本机保存会话").FontSize(12).TextColor(theme.TextMuted).MaxLines(2)
		ui.Box(c).Size(260, 260).Radius(16).Background(theme.Surface).Center().Children(func() {
			if image != nil {
				ui.Image(c, image).Size(244, 244).Radius(10)
				return
			}
			ui.Column(c).Center().Gap(8).Children(func() {
				if pending {
					sfsymbols.Symbol(c, "key.fill").Size(42).Color(theme.TextMuted)
					ui.Text(c, "会话已保存，等待连接密钥").FontSize(12).TextColor(theme.TextMuted).MaxLines(2)
					return
				}
				sfsymbols.Symbol(c, "qrcode").Size(42).Color(theme.TextMuted)
				ui.Text(c, "正在生成二维码…").FontSize(12).TextColor(theme.TextMuted)
			})
		})
		ui.Text(c, status).FontSize(14).FontWeight(550).TextColor(theme.Text).MaxLines(2)
		if detail != "" {
			ui.Text(c, detail).FontSize(11).TextColor(theme.Danger).MaxLines(3).Tooltip(raw)
		}
		ui.Spacer(c)
		if pending {
			b := ui.ButtonBase(c).Label("重试读取连接密钥").Height(34).Radius(8).PaddingX(18).Background(theme.Accent).Center()
			b.Children(func() {
				ui.Text(c, "重试读取连接密钥").FontSize(13).FontWeight(600).TextColor(theme.AccentText)
			})
			if b.Clicked() {
				l.retryKey()
			}
			if !failed {
				return
			}
		}
		if failed {
			label := "刷新二维码"
			if pending {
				label = "重新扫码"
			}
			b := ui.ButtonBase(c).Label(label).Height(34).Radius(8).PaddingX(18).Background(theme.Surface).Center()
			b.Children(func() { ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(theme.Text) })
			if b.Clicked() {
				l.refresh()
			}
			return
		}
		hint := "等待手机确认"
		if done {
			hint = "正在打开真实会话…"
		}
		ui.Text(c, hint).FontSize(11).TextColor(theme.TextMuted)
		ui.Text(c, "关闭此窗口不会退出登录").FontSize(11).TextColor(theme.TextMuted)
	})
}
