package desktop

import (
	"context"
	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/proto"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

type selfChatService struct{ fakeService }

func (*selfChatService) List(context.Context, string, string) (protocol.Inbox, error) {
	return protocol.Inbox{Account: protocol.Account{ID: "me", Name: "小安", CanSend: true}, Chats: []protocol.Chat{{ID: "12348339", Name: "12348339", SelfID: "me", Type: 1, Members: 1}}}, nil
}
func TestSelfChatPresentation(t *testing.T) {
	a, tt := connected(t, &selfChatService{})
	waitJobs(t, a, tt, 0)
	if got := a.people[a.active].name; got != "小安" || tt.HasText("单聊 · 8339") {
		t.Fatal("self shown as", got)
	}
}
func TestStickerPicker(t *testing.T) {
	_, tt := screen(t)
	click(t, tt, "表情")
	if _, ok := tt.Find("表情包"); !ok {
		t.Fatal("no sticker picker")
	}
}
func TestReactionShortcut(t *testing.T) {
	a, tt := actionWindow(t, true, func(*pb.Packet) proto.Message { return &pb.ReactionReceipt{Count: 1} })
	m := a.chat.messages[0]
	click(t, tt, "回应 "+m.ID)
	tt.Frame()
	click(t, tt, "回应 👍")
	waitJobs(t, a, tt, 0)
	if !a.reacted(m, "THUMBSUP") {
		t.Fatal("missing reaction")
	}
	click(t, tt, "回应 "+m.ID)
	tt.Frame()
	click(t, tt, "回应 🌚")
	waitJobs(t, a, tt, 0)
	if !a.reacted(m, "BLACKFACE") || !a.reacted(m, "THUMBSUP") {
		t.Fatal("reaction replaced another emoji")
	}
	click(t, tt, "取消回应 👍")
	waitJobs(t, a, tt, 0)
	if a.reacted(m, "THUMBSUP") || !a.reacted(m, "BLACKFACE") {
		t.Fatal("cancel changed unrelated reaction")
	}
}

type emojiFeed struct {
	selfChatService
	messageActions
	post []protocol.Draft
}

func (s *emojiFeed) History(ctx context.Context, c protocol.Chat, token string) (protocol.HistoryPage, error) {
	return protocol.HistoryPage{Messages: []im.Message{
		{ChatID: c.ID, ID: "note", Created: 1, Type: 4, From: "me", Content: "记得把最后一版海报发给设计组。", Direction: "out", Scope: "chat"},
		{ChatID: c.ID, ID: "dog", Created: 301, Type: 4, From: "me", Content: "🐺", Fragments: []im.Fragment{{End: len("🐺"), Emotion: "Lark_Emoji_Glance_0"}}, Direction: "out", Scope: "chat"},
	}}, nil
}
func (s *emojiFeed) Reactions(ctx context.Context, c protocol.Chat, ids []string) (map[string][]protocol.Reaction, error) {
	return map[string][]protocol.Reaction{"dog": {{Kind: "BLACKFACE", Count: 1, Mine: true, People: []string{"me"}}, {Kind: "THUMBSUP", Count: 2}}}, nil
}
func (s *emojiFeed) Stickers(ctx context.Context) ([]protocol.Sticker, error) {
	return []protocol.Sticker{{Key: "test", Title: "好呀", SetID: "set", ID: "sticker"}}, nil
}
func (s *emojiFeed) Post(ctx context.Context, chat protocol.Chat, d protocol.Draft) (string, error) {
	s.post = append(s.post, d)
	return "sent", nil
}

func TestExistingReactionOnOpen(t *testing.T) {
	s := &emojiFeed{}
	a, tt := connected(t, s)
	tt.SetSize(960, 645)
	waitJobs(t, a, tt, 0)
	if _, ok := tt.Find("取消回应 🌚"); !ok {
		t.Fatal("missing account reaction")
	}
	if _, ok := tt.Find("添加回应 👍"); !ok || !tt.HasText("2") {
		t.Fatal("missing group reaction")
	}
	a.prefs.Dark = true
	tt.Frame()
	click(t, tt, "回应 dog")
	tt.Frame()
	snapshot(t, tt, "reply-emojis")
	if _, ok := tt.Find("回应 👌"); !ok {
		t.Fatal("picker not visible")
	}
	click(t, tt, "回应 dog")
	a.people[a.active].draft = "未发送草稿"
	click(t, tt, "表情")
	click(t, tt, "表情包")
	waitJobs(t, a, tt, 0)
	// Single click sends the sticker immediately without clobbering the draft.
	click(t, tt, "好呀")
	waitJobs(t, a, tt, 0)
	if len(s.post) != 1 || s.post[0].Sticker.Key != "test" || s.post[0].Text != "" || a.people[a.active].draft != "未发送草稿" {
		t.Fatal("sticker send clobbered draft", s.post, a.people[a.active].draft)
	}
	if a.input.picker != "" {
		t.Fatal("picker should close after sending sticker")
	}
}

func TestLocalStickerCopy(t *testing.T) {
	a, tt := screen(t)
	tt.SetSize(980, 670)
	dir := t.TempDir()
	a.stickers.restore(dir)
	image, err := sampleCover()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "图.png")
	if err = os.WriteFile(path, image, 0600); err != nil {
		t.Fatal(err)
	}
	a.PickFiles = func(bool) ([]string, error) { return []string{path}, nil }
	click(t, tt, "表情")
	click(t, tt, "表情包")
	click(t, tt, "添加本机表情")
	mediaIdle(t, a, tt)
	if len(a.stickers.local) != 1 {
		t.Fatal("missing sticker")
	}
	var restored stickerLibrary
	restored.restore(dir)
	if len(restored.local) != 1 {
		t.Fatal("sticker lost on restart")
	}
	snapshot(t, tt, "local-sticker")
	// In offline preview mode, clicking a local sticker attaches an independent copy.
	click(t, tt, "本机表情 1")
	mediaIdle(t, a, tt)
	a.removeSticker(a.stickers.local[0])
	p := a.people[a.active]
	if len(p.attachments) != 1 || !p.attachments[0].ref.Image {
		t.Fatal("missing independent image draft")
	}
	for _, n := range []string{path, p.attachments[0].path} {
		if _, e := os.Stat(n); e != nil {
			t.Fatal(e)
		}
	}
}

type savedFeed struct{ emojiFeed }

func (s *savedFeed) Stickers(ctx context.Context) ([]protocol.Sticker, error) {
	list := make([]protocol.Sticker, 182)
	for i := range list {
		list[i] = protocol.Sticker{Key: number(i), Thumbnail: "https://s1-imfile.feishucdn.com/static-resource/v1/" + number(i)}
	}
	return list, nil
}

func TestSavedStickerThumbnails(t *testing.T) {
	s := &savedFeed{}
	a, tt := connected(t, s)
	tt.SetSize(960, 645)
	waitJobs(t, a, tt, 0)
	var calls atomic.Int32
	var seenMu sync.Mutex
	seen := map[string]int{}
	data := sampleImage(t, 120)
	a.stickers.previews.client = &http.Client{Transport: avatarTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		seenMu.Lock()
		seen[r.URL.String()]++
		seenMu.Unlock()
		return avatarResponse(data), nil
	})}
	click(t, tt, "表情")
	click(t, tt, "表情包")
	for {
		waitJobs(t, a, tt, 0)
		if a.live.pending == 0 {
			break
		}
	}
	first := calls.Load()
	if first == 0 || first >= 90 || !tt.HasText("飞书收藏 182") {
		t.Fatal("expected only visible items", first)
	}
	if _, ok := tt.Find("飞书表情 1"); !ok {
		t.Fatal("first cloud sticker missing")
	}
	snapshot(t, tt, "cloud-stickers")
	// Switching tabs and reopening does not re-fetch any already cached thumbnail.
	click(t, tt, "常用表情")
	tt.Frame()
	click(t, tt, "表情包")
	for {
		waitJobs(t, a, tt, 0)
		if a.live.pending == 0 {
			break
		}
	}
	seenMu.Lock()
	dups := 0
	for _, n := range seen {
		if n > 1 {
			dups++
		}
	}
	seenMu.Unlock()
	if dups != 0 || len(s.post) != 0 {
		t.Fatal("unexpected refetch or accidental send", dups, calls.Load(), first, len(s.post))
	}
	tt.SetSize(730, 520)
	tt.Frame()
	tt.Frame()
	snapshot(t, tt, "cloud-compact")
	img, err := loadThumbnail(t.Context(), a.stickers.previews.client, "https://s1-imfile.feishucdn.com/static-resource/v1/0", true)
	if err != nil || img.Bounds().Dx() != 2*img.Bounds().Dy() {
		t.Fatal("sticker cropped", err)
	}
}

func TestOfficialEmojiSheet(t *testing.T) {
	if readEmojiSheet(t.TempDir()).icon("GLANCE") != nil {
		t.Fatal("missing fallback")
	}
	if _, err := os.Stat(emojiDir); os.IsNotExist(err) {
		t.Skip("Feishu not installed")
	}
	s := readEmojiSheet(emojiDir)
	if s.icon("GLANCE") == nil || s.icon("Lark_Emoji_Glance_0") != s.icon("GLANCE") || s.icon("HUSKY") == s.icon("GLANCE") || s.icon("BLACKFACE") == nil || s.icon("FullMoonFace") == nil {
		t.Fatal("wrong artwork")
	}
}
