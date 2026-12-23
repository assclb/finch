package desktop

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

type avatarTransport func(*http.Request) (*http.Response, error)

func (f avatarTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func sampleImage(t *testing.T, width int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, 60))
	for y := range 60 {
		for x := range width {
			c := color.RGBA{R: 240, A: 255}
			if x >= 30 && x < 90 {
				c = color.RGBA{G: 190, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func avatarResponse(data []byte) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data))}
}

func TestAvatarDecode(t *testing.T) {
	data := sampleImage(t, 120)
	calls := 0
	cl := &http.Client{Transport: avatarTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("credentials on avatar request")
		}
		return avatarResponse(data), nil
	})}
	for _, raw := range []string{"http://cdn.feishu.cn/a", "https://feishu.cn.other.com/a", "https://user@feishu.cn/a", "https://localhost/img", "file:///tmp/a", "https://foo.feishu.cn:1234/img"} {
		if _, e := loadAvatar(t.Context(), cl, raw); e == nil {
			t.Fatal(raw)
		}
	}
	if calls != 0 {
		t.Fatal(calls)
	}
	const raw = "https://img.feishu.cn/test"
	pixels, e := loadAvatar(t.Context(), cl, raw)
	if e != nil || pixels.Bounds().Dx() != 96 || pixels.Bounds().Dy() != 96 || pixels.RGBAAt(2, 2).G != 190 {
		t.Fatal(e, "center crop")
	}
	for _, invalid := range [][]byte{[]byte("bad image"), sampleImage(t, 1550), make([]byte, maxAvatarBytes+1)} {
		data = invalid
		if _, e := loadAvatar(t.Context(), cl, raw); e == nil {
			t.Fatal("bad avatar accepted")
		}
	}
}

type profileService struct{ fakeService }

func (f *profileService) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	box, e := f.fakeService.List(ctx, expected, token)
	box.Chats[0].AvatarURL = "https://img.feishu.cn/group"
	return box, e
}
func (f *profileService) History(ctx context.Context, c protocol.Chat, token string) (protocol.HistoryPage, error) {
	var page protocol.HistoryPage
	for i, id := range []string{"one", "two", "one"} {
		page.Messages = append(page.Messages, im.Message{ChatID: c.ID, ID: number(i + 1), From: id, SenderName: id, Content: "你好", Created: int64(i + 1), Type: 4, Direction: "in", Scope: "chat"})
	}
	return page, nil
}
func (f *profileService) Profiles(ctx context.Context, ids []string) (map[string]protocol.Profile, error) {
	result := map[string]protocol.Profile{}
	for _, id := range ids {
		result[id] = protocol.Profile{Name: "同名", AvatarURL: "https://img.feishu.cn/" + id}
	}
	return result, nil
}

func TestAvatarWindow(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	data := sampleImage(t, 120)
	var calls atomic.Int32
	a := NewConnected(t.Context(), db, &profileService{})
	a.icons.client = &http.Client{Transport: avatarTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return avatarResponse(data), nil
	})}
	tt := ui.NewTester(a.View, 1050, 730)
	waitJobs(t, a, tt, 0)
	if calls.Load() != 4 || len(a.icons.entries) != 4 {
		t.Fatal(calls.Load(), len(a.icons.entries))
	}
	for _, id := range []string{"one", "two", "group", "me"} {
		v := a.icons.entries["https://img.feishu.cn/"+id]
		if v == nil || v.bitmap == nil {
			t.Fatal(id)
		}
	}
	if !tt.HasText("同名") || a.members.people["one"].AvatarURL == a.members.people["two"].AvatarURL {
		t.Fatal("wrong user profile")
	}
	for range 8 {
		tt.Frame()
	}
	if calls.Load() != 4 {
		t.Fatal("downloaded on redraw")
	}
}

func TestThumbnailCacheBound(t *testing.T) {
	data := sampleImage(t, 120)
	l := &connection{ctx: t.Context(), done: make(chan func(), 10)}
	a := &App{live: l}
	a.icons.client = &http.Client{Transport: avatarTransport(func(r *http.Request) (*http.Response, error) { return avatarResponse(data), nil })}
	for i := range avatarLimit + 2 {
		a.thumbnail(fmt.Sprintf("https://img.feishu.cn/%d", i))
		select {
		case apply := <-l.done:
			l.pending--
			apply()
		case <-time.After(3 * time.Second):
			t.Fatal("timed out")
		}
	}
	if len(a.icons.entries) != avatarLimit || a.icons.entries["https://img.feishu.cn/0"] != nil {
		t.Fatal("cache size")
	}
}

func TestProfileLayout(t *testing.T) {
	a, tt := screen(t)
	opened := 0
	a.OpenLogin = func() { opened++ }
	for _, size := range [][2]int{{1050, 730}, {730, 520}} {
		tt.SetSize(size[0], size[1])
		tt.Frame()
		tt.Frame()
		for _, label := range []string{"登录飞书", "产品设计组的头像", "我的头像", "输入消息"} {
			r, ok := tt.Find(label)
			if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0])+1 || r.Y+r.H > float32(size[1])+1 {
				t.Errorf("%s %v", label, r)
			}
		}
		snapshot(t, tt, "avatars-"+number(size[0]))
	}
	click(t, tt, "登录飞书")
	if opened != 1 {
		t.Fatal(opened)
	}
	click(t, tt, "林小满")
	if _, ok := tt.Find("林小满的头像"); !ok {
		t.Fatal("direct avatar")
	}
}

func TestAvatarLoadLimitAndFailureCooldown(t *testing.T) {
	l := &connection{ctx: t.Context(), done: make(chan func(), 8)}
	a := &App{live: l}
	var calls atomic.Int32
	a.icons.client = &http.Client{Transport: avatarTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return avatarResponse([]byte("invalid")), nil
	})}
	const prefix = "https://img.feishu.cn/"
	for i := range 6 {
		a.thumbnail(prefix + number(i))
	}
	if l.pending != 3 || a.icons.loading != 3 {
		t.Fatal("unbounded work", l.pending)
	}
	for l.pending > 0 {
		select {
		case apply := <-l.done:
			l.pending--
			apply()
		case <-time.After(3 * time.Second):
			t.Fatal("timed out")
		}
	}
	for range 10 {
		a.thumbnail(prefix + "0")
	}
	if calls.Load() != 3 || l.pending != 0 || a.icons.loading != 0 {
		t.Fatal("no cooldown", calls.Load(), l.pending)
	}
}

type directNameService struct{ fakeService }

type summaryFeed struct{ fakeService }

func (f *summaryFeed) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	box, err := f.fakeService.List(ctx, expected, token)
	box.Chats[1] = protocol.Chat{ID: "b", Type: 2, Name: "未打开的群", Unread: 5, SelfID: "me",
		Last: im.Message{ChatID: "b", ID: "1", From: "201", SenderName: "201", Direction: "in", Type: 4, Content: "进度如何", Created: 20}}
	return box, err
}

func (f *summaryFeed) Profiles(_ context.Context, ids []string) (map[string]protocol.Profile, error) {
	result := make(map[string]protocol.Profile)
	for _, id := range ids {
		switch id {
		case "201":
			result[id] = protocol.Profile{Name: "小安"}
		case "202":
			result[id] = protocol.Profile{Name: "小周"}
		}
	}
	return result, nil
}

func TestUnopenedGroupSender(t *testing.T) {
	a, tt := connected(t, &summaryFeed{})
	tt.SetSize(1050, 730)
	waitJobs(t, a, tt, 0)
	waitJobs(t, a, tt, 0)
	thread := a.live.inbox["b"]
	if !tt.HasText("小安：进度如何") || thread.loaded || a.people["b"].unread != 5 {
		t.Fatal("missing sender on unopened chat or unread state changed")
	}
	next := thread.last
	next.ID, next.From, next.SenderName, next.Content, next.Created = "2", "202", "202", "已完成", 30
	if err := a.applyPush([]im.Message{next}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if !tt.HasText("小周：已完成") || thread.loaded || a.active != "a" || a.people["b"].unread != 6 {
		t.Fatal("push did not update the unopened chat sender")
	}
	snapshot(t, tt, "preview-sender")
	next.From, next.SenderName = "303", "303"
	a.previewLast(thread, next)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if !tt.HasText("已完成") {
		t.Fatal("unresolved profile should show only the message")
	}
}

func (f *directNameService) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	return protocol.Inbox{Account: protocol.Account{ID: "me", Name: "本人", CanSend: true}, Chats: []protocol.Chat{{
		ID: "dm", Type: 1, SelfID: "me", Members: 0,
		Last: im.Message{ID: "m1", ChatID: "dm", From: "partner", Direction: "in", Type: 4, Content: "你好", Created: 20, Scope: "chat"},
	}}}, nil
}

func (f *directNameService) History(ctx context.Context, c protocol.Chat, token string) (protocol.HistoryPage, error) {
	return protocol.HistoryPage{}, nil
}

func (f *directNameService) Profiles(ctx context.Context, ids []string) (map[string]protocol.Profile, error) {
	result := map[string]protocol.Profile{}
	for _, id := range ids {
		if id == "partner" {
			result[id] = protocol.Profile{Name: "陈一宁"}
		}
	}
	return result, nil
}

func TestDirectChatNameFromPartnerProfile(t *testing.T) {
	a, tt := connected(t, &directNameService{})
	waitJobs(t, a, tt, 0)
	deadline := time.Now().Add(3 * time.Second)
	for a.people["dm"] == nil || a.people["dm"].name != "陈一宁" {
		if time.Now().After(deadline) {
			t.Fatalf("name = %q", a.people["dm"].name)
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("陈一宁") {
		t.Fatal("sidebar did not show the partner name")
	}
}

type incompleteProfileService struct {
	directNameService
	lookups int
}

func (s *incompleteProfileService) Profiles(ctx context.Context, ids []string) (map[string]protocol.Profile, error) {
	s.lookups++
	if s.lookups != 2 {
		return nil, nil
	}
	return s.directNameService.Profiles(ctx, ids)
}

func TestPartialProfileRefresh(t *testing.T) {
	svc := &incompleteProfileService{}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	if svc.lookups != 1 || tt.HasText("陈一宁") {
		t.Fatal("unexpected initial result")
	}
	click(t, tt, "刷新会话")
	waitJobs(t, a, tt, 0)
	if !tt.HasText("陈一宁") {
		t.Fatal("an incomplete profile blocked recovery")
	}
	click(t, tt, "刷新会话")
	waitJobs(t, a, tt, 0)
	if !tt.HasText("陈一宁") || svc.lookups != 3 {
		t.Fatal("refresh discarded a working name or retried per frame", svc.lookups)
	}
}
