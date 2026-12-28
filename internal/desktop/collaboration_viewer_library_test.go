package desktop

import (
	"context"
	"image"
	"sync"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type topNoticeFakeService struct {
	mu          sync.Mutex
	allow       bool
	chats       []protocol.Chat
	pages       map[string][]im.Message
	notice      protocol.TopNotice
	msgByID     map[string]im.Message
	searchPages map[string]protocol.ChatSearchPage
	sent        []struct{ chatID, text string }
	forwards    []struct {
		chatID string
		ids    []string
		merge  bool
	}
}

func (f *topNoticeFakeService) List(_ context.Context, _, _ string) (protocol.Inbox, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	chats := make([]protocol.Chat, len(f.chats))
	for i, c := range f.chats {
		if c.SelfID == "" {
			c.SelfID = "me"
		}
		chats[i] = c
	}
	return protocol.Inbox{
		Account: protocol.Account{ID: "me", Name: "我", CanSend: f.allow},
		Chats:   chats,
	}, nil
}

func (f *topNoticeFakeService) History(_ context.Context, c protocol.Chat, _ string) (protocol.HistoryPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	msgs := append([]im.Message(nil), f.pages[c.ID]...)
	return protocol.HistoryPage{Messages: msgs}, nil
}

func (f *topNoticeFakeService) ChatTopNotice(_ context.Context, chatID string) (protocol.TopNotice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.notice
	if n.ChatID == "" || n.ChatID == chatID {
		return n, nil
	}
	return protocol.TopNotice{ChatID: chatID}, nil
}

func (f *topNoticeFakeService) MessageByID(_ context.Context, id string) (im.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.msgByID[id], nil
}

func (f *topNoticeFakeService) SearchChatMessages(_ context.Context, filter protocol.ChatSearchFilter) (protocol.ChatSearchPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.searchPages == nil {
		return protocol.ChatSearchPage{}, nil
	}
	return f.searchPages[filter.PageToken], nil
}

func (f *topNoticeFakeService) Send(_ context.Context, chat protocol.Chat, _, _ string, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, struct{ chatID, text string }{chat.ID, text})
	return "sent-comment-1", nil
}

func (f *topNoticeFakeService) Recall(context.Context, im.Message) error { return nil }
func (f *topNoticeFakeService) React(context.Context, protocol.Chat, string, string, bool) error {
	return nil
}
func (f *topNoticeFakeService) ReadThrough(context.Context, protocol.Chat, int32, []string) (int, error) {
	return 0, nil
}
func (f *topNoticeFakeService) ForwardWithKeys(_ context.Context, chat protocol.Chat, ids []string, merge bool, _ []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forwards = append(f.forwards, struct {
		chatID string
		ids    []string
		merge  bool
	}{chat.ID, append([]string(nil), ids...), merge})
	return []string{"fwd-1"}, nil
}

func TestTopNoticeBannerAndExternalBadge(t *testing.T) {
	pinnedMsg := im.Message{
		ID: "m-pin", ChatID: "g1", ChatName: "外部合作群", ChatType: im.Group,
		From: "u2", SenderName: "合作方", Direction: "in", Type: 4, Position: 1,
		Created: 1000, Scope: "chat", Content: "本周五封板发布，请按时验收",
	}
	svc := &topNoticeFakeService{
		allow: true,
		chats: []protocol.Chat{{
			ID: "g1", Name: "外部合作群", Type: im.Group, Members: 8, External: true, Position: 2,
			Last: im.Message{ID: "m2", ChatID: "g1", Type: 4, Content: "收到", Created: 1005, Position: 2},
		}},
		pages: map[string][]im.Message{
			"g1": {
				pinnedMsg,
				{ID: "m2", ChatID: "g1", ChatName: "外部合作群", ChatType: im.Group, From: "u2", Direction: "in", Type: 4, Position: 2, Created: 1005, Scope: "chat", Content: "收到"},
			},
		},
		notice: protocol.TopNotice{
			ChatID: "g1", Kind: protocol.TopNoticeMessage, MessageID: "m-pin", NoticeVersion: 3,
		},
		msgByID: map[string]im.Message{"m-pin": pinnedMsg},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	tt.Frame()

	if !tt.HasText("外部") {
		t.Fatal("expected external chat badge to render")
	}
	if !tt.HasText("置顶消息") || !tt.HasText("本周五封板发布，请按时验收") {
		t.Fatal("expected group top notice banner to render pinned message preview")
	}
	click(t, tt, "查看置顶内容")
	tt.Frame()
	if a.chat.focused != "m-pin" {
		t.Fatalf("expected clicking top notice to focus m-pin, got %q", a.chat.focused)
	}
	click(t, tt, "收起置顶栏")
	tt.Frame()
	if tt.HasText("置顶消息") {
		t.Fatal("expected top notice banner to hide after dismiss")
	}
}

func TestMultiTargetForwardWithComment(t *testing.T) {
	svc := &topNoticeFakeService{
		allow: true,
		chats: []protocol.Chat{
			{ID: "c1", Name: "产品讨论", Type: im.Group, Members: 5, Position: 1},
			{ID: "c2", Name: "研发同步", Type: im.Group, Members: 6, Position: 1},
			{ID: "c3", Name: "测试群", Type: im.Group, Members: 4, Position: 1},
		},
		pages: map[string][]im.Message{
			"c1": {{
				ID: "m1", ChatID: "c1", ChatName: "产品讨论", ChatType: im.Group,
				From: "u2", SenderName: "林小满", Direction: "in", Type: 4, Position: 1, Created: 1000, Scope: "chat", Content: "需要同步的重要结论",
			}},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	a.forwardOne(a.chat.messages[0])
	tt.Frame()
	click(t, tt, "多选转发 c2")
	click(t, tt, "多选转发 c3")
	tt.Frame()
	click(t, tt, "下一步转发")
	tt.Frame()
	if a.pane.forward == nil || len(a.pane.forward.dests) != 2 {
		t.Fatalf("expected 2 forward targets, got %+v", a.pane.forward)
	}
	a.pane.forward.comment = "顺便请这两边都确认下"
	tt.Frame()
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)

	svc.mu.Lock()
	defer svc.mu.Unlock()
	if len(svc.forwards) != 2 {
		t.Fatalf("expected 2 forward deliveries, got %+v", svc.forwards)
	}
	if len(svc.sent) != 2 || svc.sent[0].text != "顺便请这两边都确认下" || svc.sent[1].text != "顺便请这两边都确认下" {
		t.Fatalf("expected comment sent to both targets, got %+v", svc.sent)
	}
}

func TestMentionFilterJumpNextUnreadAndLiveMarkUnread(t *testing.T) {
	svc := &topNoticeFakeService{
		allow: true,
		chats: []protocol.Chat{
			{ID: "c1", Name: "当前群", Type: im.Group, Members: 3, Position: 1, Unread: 0},
			{ID: "c2", Name: "免打扰群", Type: im.Group, Members: 3, Position: 2, Unread: 2, Muted: true, MutedKnown: true},
			{ID: "c3", Name: "普通未读群", Type: im.Group, Members: 3, Position: 2, Unread: 1},
			{ID: "c4", Name: "艾特我的群", Type: im.Group, Members: 3, Position: 2, Unread: 1},
		},
		pages: map[string][]im.Message{
			"c1": {{ID: "m1", ChatID: "c1", Type: 4, Content: "ok", Position: 1, Created: 1000, Scope: "chat"}},
			"c4": {{ID: "m4", ChatID: "c4", Type: 4, Content: "@我 看一下", Position: 2, Created: 1002, Scope: "chat", Mentioned: true}},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	a.prefs.AutoRead = true
	a.WindowFocused = func() bool { return true }
	waitJobs(t, a, tt, 0)

	a.people["c4"].notices = []notice{{ID: "m4", Mention: true}}
	tt.Frame()

	// @我 filter tab appears when a mention notice is active.
	if !tt.HasText("@我") {
		t.Fatal("expected @我 filter tab when mention exists")
	}
	click(t, tt, "@我")
	tt.Frame()
	vis := a.visible()
	if len(vis) != 1 || vis[0].ID != "c4" {
		t.Fatalf("expected only c4 in @我 filter, got %+v", vis)
	}

	// Alt+Down jumps to @我 chat first.
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Frame()
	if a.active != "c4" {
		t.Fatalf("expected Alt+Down to jump to @me chat c4, got %q", a.active)
	}
	// Clear c4 mention/unread, next Alt+Down jumps to unmuted unread c3 before muted c2.
	a.people["c4"].notices = nil
	a.people["c4"].setUnread(0)
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Frame()
	if a.active != "c3" {
		t.Fatalf("expected Alt+Down to jump to unmuted unread c3, got %q", a.active)
	}
	// Clear c3 unread, next Alt+Down falls back to muted unread c2.
	a.people["c3"].setUnread(0)
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Frame()
	if a.active != "c2" {
		t.Fatalf("expected Alt+Down to jump to muted unread c2, got %q", a.active)
	}

	// Mark active chat unread manually in live mode: AutoRead must NOT wipe it immediately.
	a.people["c2"].setUnread(0)
	a.live.inbox["c2"].loaded = true
	menuChoice(t, tt, "免打扰群", "标记未读")
	tt.Frame()
	if a.people["c2"].unread != 1 || !a.live.inbox["c2"].manualUnread {
		t.Fatalf("expected manual unread to persist on active chat, unread=%d manual=%v", a.people["c2"].unread, a.live.inbox["c2"].manualUnread)
	}
}

func TestFollowSystemThemeAndLogoutConfirmation(t *testing.T) {
	svc := &topNoticeFakeService{
		allow: true,
		chats: []protocol.Chat{{ID: "c1", Name: "研发群", Type: im.Group, Members: 3, Position: 1}},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	sysDark := false
	a.SystemDark = func() bool { return sysDark }
	loggedOut := false
	a.Logout = func() { loggedOut = true }
	waitJobs(t, a, tt, 0)

	click(t, tt, "偏好设置")
	tt.Frame()
	click(t, tt, "外观跟随系统")
	tt.Frame()
	if !a.prefs.FollowSystemTheme || a.effectiveDark() {
		t.Fatalf("expected follow system light, prefs=%+v", a.prefs)
	}
	sysDark = true
	tt.Frame()
	if !a.effectiveDark() {
		t.Fatal("expected effectiveDark to track SystemDark=true")
	}

	// Scroll down to bottom of preferences to reach account logout section.
	tt.Scroll(600, 400, 0, 600)
	tt.Frame()

	// Two-step logout confirmation.
	click(t, tt, "退出登录 / 切换账号")
	tt.Frame()
	if loggedOut {
		t.Fatal("first click must ask for confirmation, not logout immediately")
	}
	click(t, tt, "确认退出账号")
	tt.Frame()
	if !loggedOut {
		t.Fatal("confirming logout must invoke App.Logout")
	}
}

func TestImageViewerRotateAndZoomShortcuts(t *testing.T) {
	a, tt := screen(t)
	t.Cleanup(a.CloseMedia)
	a.showAsset(a.media.items["cover"])
	mediaIdle(t, a, tt)
	tt.Frame()

	click(t, tt, "旋转 90°")
	tt.Frame()
	if a.display.rotate != 90 {
		t.Fatalf("expected rotate=90, got %d", a.display.rotate)
	}
	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Frame()
	if a.display.zoom != 1.25 {
		t.Fatalf("expected Cmd+= zoom=1.25, got %v", a.display.zoom)
	}
	tt.Key(ui.Cmd, ui.KeyMinus)
	tt.Frame()
	if a.display.zoom != 1.0 {
		t.Fatalf("expected Cmd+- zoom=1.0, got %v", a.display.zoom)
	}
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if a.display.zoom != 1.0 || a.display.rotate != 0 {
		t.Fatalf("expected Cmd+0 to reset zoom and rotate, got zoom=%v rotate=%d", a.display.zoom, a.display.rotate)
	}

	var ocrBytes, pinBytes []byte
	a.RecognizeImage = func(b []byte) { ocrBytes = append([]byte(nil), b...) }
	a.PinImage = func(b []byte) { pinBytes = append([]byte(nil), b...) }
	tt.Frame()

	click(t, tt, "提取文字")
	mediaIdle(t, a, tt)
	if len(ocrBytes) == 0 {
		t.Fatal("expected RecognizeImage callback to receive PNG bytes")
	}

	click(t, tt, "独立悬浮窗")
	mediaIdle(t, a, tt)
	if len(pinBytes) == 0 {
		t.Fatal("expected PinImage callback to receive PNG bytes")
	}
	if a.display.asset != nil {
		t.Fatal("expected opening independent floating window to close inline viewer")
	}

	// High-res tall screenshot (1520 x 4728 -> 760 x 2364 Retina DIPs): verify
	// 1:1 starts flush with stage top, dragging reaches exact stage bottom with
	// zero truncation, wheel zooms smoothly, and double-click toggles fit/1:1.
	a.display.asset = a.media.items["cover"]
	a.display.zoom = 1
	a.display.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1520, 4728)))
	tt.Frame()
	stageRect, ok := tt.Find("图片画布")
	if !ok {
		t.Fatal("expected 图片画布 stage element")
	}

	click(t, tt, "1:1")
	tt.Frame()
	if a.display.zoom <= 3.0 || a.display.offset.Y <= 0 {
		t.Fatalf("expected 1:1 zoom on tall screenshot to zoom in and align to top, got zoom=%v offset=%+v", a.display.zoom, a.display.offset)
	}
	imgTopRect, ok := tt.Find("预览图片")
	if !ok {
		t.Fatal("expected 预览图片 element at 1:1")
	}
	if diff := imgTopRect.Y - stageRect.Y; diff < -1 || diff > 1 {
		t.Fatalf("expected tall 1:1 image top to align with stage top (stage.Y=%v, img.Y=%v)", stageRect.Y, imgTopRect.Y)
	}

	// Drag image far upward to reveal the very bottom of the 2364-DIP image.
	cx, cy := stageRect.X+stageRect.W/2, stageRect.Y+stageRect.H/2
	tt.Press(cx, cy)
	tt.Move(cx, cy-3000)
	tt.Release(cx, cy-3000)
	tt.Frame()
	imgBottomRect, ok := tt.Find("预览图片")
	if !ok {
		t.Fatal("expected 预览图片 element after drag")
	}
	if diff := (imgBottomRect.Y + imgBottomRect.H) - (stageRect.Y + stageRect.H); diff < -1 || diff > 1 {
		t.Fatalf("expected dragging down to reveal exact image bottom without truncation (stage bottom=%v, img bottom=%v, offset=%+v)",
			stageRect.Y+stageRect.H, imgBottomRect.Y+imgBottomRect.H, a.display.offset)
	}

	// Trackpad two-finger scroll pans back upward smoothly.
	bottomOff := a.display.offset.Y
	tt.Scroll(cx, cy, 0, -200)
	tt.Frame()
	if a.display.offset.Y <= bottomOff {
		t.Fatalf("expected two-finger scroll up to pan toward top (before=%v, after=%v)", bottomOff, a.display.offset.Y)
	}

	// Reset to fit, then verify mouse wheel zooms in smoothly and double-click toggles.
	click(t, tt, "适应窗口")
	tt.Frame()
	if a.display.zoom != 1 || a.display.offset != (ui.Point{}) {
		t.Fatalf("expected fit toggle to reset zoom and offset, got zoom=%v offset=%+v", a.display.zoom, a.display.offset)
	}
	tt.Wheel(cx, cy, 0, -40)
	tt.Frame()
	if a.display.zoom <= 1.05 {
		t.Fatalf("expected mouse wheel up to zoom in, got zoom=%v", a.display.zoom)
	}
	// Double-click while zoomed resets back to 100%; double-click at 100% jumps to 1:1.
	tt.ClickAt(cx, cy)
	tt.ClickAt(cx, cy)
	tt.Frame()
	if a.display.zoom != 1 {
		t.Fatalf("expected double-click while zoomed to reset to fit, got zoom=%v", a.display.zoom)
	}
	tt.Advance(600 * time.Millisecond)
	tt.ClickAt(cx, cy)
	tt.ClickAt(cx, cy)
	tt.Frame()
	if a.display.zoom <= 3.0 {
		t.Fatalf("expected double-click at fit to zoom to 1:1 on tall screenshot, got zoom=%v", a.display.zoom)
	}
}

func TestCloudLibraryHydrationAndImageGrid(t *testing.T) {
	cloudPhoto := im.Message{
		ID: "cloud-img-1", ChatID: "g1", ChatName: "素材群", ChatType: im.Group,
		From: "u2", SenderName: "设计师", Direction: "in", Type: im.ImageMessage,
		Created: 1700000000, Position: 5, Scope: "chat", Content: "[图片]",
		Attachment: &im.Attachment{Key: "img-remote-1", Name: "首页设计稿.png", Image: true, Size: 20480},
	}
	cloudFile := im.Message{
		ID: "cloud-file-1", ChatID: "g1", ChatName: "素材群", ChatType: im.Group,
		From: "u2", SenderName: "设计师", Direction: "in", Type: im.FileMessage,
		Created: 1699999000, Position: 4, Scope: "chat", Content: "[文件] 规范.pdf",
		Attachment: &im.Attachment{Key: "file-remote-1", Name: "规范.pdf", Image: false, Size: 51200},
	}
	svc := &topNoticeFakeService{
		allow: true,
		chats: []protocol.Chat{{
			ID: "g1", Name: "素材群", Type: im.Group, Members: 5, Position: 10,
		}},
		pages: map[string][]im.Message{
			"g1": {{ID: "m10", ChatID: "g1", Type: 4, Content: "最新文字消息", Position: 10, Created: 1700001000, Scope: "chat"}},
		},
		msgByID: map[string]im.Message{
			"cloud-img-1":  cloudPhoto,
			"cloud-file-1": cloudFile,
		},
		searchPages: map[string]protocol.ChatSearchPage{
			"": {
				Hits: []protocol.ChatSearchHit{
					{MessageID: "cloud-img-1", ChatID: "g1", SenderName: "设计师", Created: 1700000000, MsgType: im.ImageMessage},
				},
				HasMore:   true,
				NextToken: "page-2",
			},
			"page-2": {
				Hits: []protocol.ChatSearchHit{
					{MessageID: "cloud-file-1", ChatID: "g1", SenderName: "设计师", Created: 1699999000, MsgType: im.FileMessage},
				},
				HasMore: false,
			},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	click(t, tt, "会话附件")
	tt.Frame()
	click(t, tt, "加载云端历史")
	waitJobs(t, a, tt, 0)
	tt.Frame()

	if !tt.HasText("首页设计稿.png") {
		t.Fatal("expected cloud image attachment hydrated in library")
	}
	click(t, tt, "加载更多云端附件")
	waitJobs(t, a, tt, 0)
	tt.Frame()
	if !tt.HasText("规范.pdf") {
		t.Fatal("expected second page cloud file attachment loaded")
	}

	// Switch to 图片 tab: defaults to grid mode and loads cloud images on demand.
	click(t, tt, "图片")
	tt.Frame()
	click(t, tt, "加载云端历史")
	waitJobs(t, a, tt, 0)
	tt.Frame()
	if !a.pane.library.grid || !tt.HasText("首页设计稿.png") || !tt.HasText("点击下载") {
		t.Fatalf("expected image grid mode with remote image card, grid=%v", a.pane.library.grid)
	}
	click(t, tt, "列表视图")
	tt.Frame()
	if a.pane.library.grid {
		t.Fatal("expected toggling back to list view")
	}
}
