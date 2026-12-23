package desktop

import (
	"context"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type batchBService struct {
	batchAService
	accountID   string
	searchCalls int
	results     []protocol.SearchResult
	openedUser  string
	directChat  string
	chatsByID   map[string]protocol.Chat
	msgsByID    map[string]im.Message
	lastDraft   protocol.Draft
}

func (s *batchBService) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	box, err := s.batchAService.List(ctx, expected, token)
	if s.accountID != "" {
		box.Account.ID = s.accountID
		box.Account.Name = "我自己"
		for i := range box.Chats {
			box.Chats[i].SelfID = s.accountID
		}
	}
	return box, err
}

func (s *batchBService) Post(_ context.Context, _ protocol.Chat, d protocol.Draft) (string, error) {
	s.lastDraft = d
	return "om_md_1", nil
}

func (s *batchBService) Search(context.Context, string, int32) ([]protocol.SearchResult, error) {
	s.searchCalls++
	return s.results, nil
}

func (s *batchBService) OpenDirectChat(_ context.Context, userID string) (string, error) {
	s.openedUser = userID
	return s.directChat, nil
}

func (s *batchBService) ChatByID(_ context.Context, id string) (protocol.Chat, error) {
	if ch, ok := s.chatsByID[id]; ok {
		return ch, nil
	}
	return protocol.Chat{ID: id, Name: "远端会话", SelfID: s.accountID, Type: im.Group, Members: 5}, nil
}

func (s *batchBService) MessageByID(_ context.Context, id string) (im.Message, error) {
	return s.msgsByID[id], nil
}

func TestCanMentionSelfInGroup(t *testing.T) {
	svc := &batchBService{
		batchAService: batchAService{
			fakeService: fakeService{allow: true},
			roster:      []protocol.ChatMember{{ID: "10086", Name: "我自己"}, {ID: "201", Name: "张三"}},
		},
		accountID: "10086",
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	click(t, tt, "提及成员")
	waitJobs(t, a, tt, 0)
	if !tt.HasText("我自己") {
		t.Fatal("self should be mentionable in group chat")
	}
	click(t, tt, "@我自己（10086）")
	tt.Frame()
	if got := a.people[a.active].draft; got != "@我自己 " {
		t.Fatalf("draft = %q, want @我自己 ", got)
	}
	if len(a.people[a.active].mentions) != 1 || a.people[a.active].mentions[0].UserID != "10086" {
		t.Fatalf("mentions = %+v", a.people[a.active].mentions)
	}
}

func TestMarkdownAutoAndToggleSend(t *testing.T) {
	svc := &batchBService{
		batchAService: batchAService{fakeService: fakeService{allow: true}},
		accountID:     "10086",
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	a.people[a.active].draft = "- 你好呀\n```js\n111\n```"
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, a, tt, 0)
	if !svc.lastDraft.Markdown {
		t.Fatal("fenced code block should automatically enable Markdown post mode")
	}
	if !tt.HasText("JavaScript") || !tt.HasText("• 你好呀") {
		t.Fatal("optimistic rich bubble should render JavaScript label and bullet point")
	}

	click(t, tt, "富文本编辑（标题 / 代码块 / 列表 / 加粗）")
	tt.Frame()
	if !a.input.markdown || !tt.HasText("代码块") || !tt.HasText("预览") {
		t.Fatal("rich composer toolbar did not open")
	}
	a.people[a.active].title = "周报"
	a.people[a.active].draft = "**加粗通知** `code`"
	click(t, tt, "切换实时效果预览")
	tt.Frame()
	if !tt.HasText("发送效果预览") || !tt.HasText("周报") {
		t.Fatal("live rich preview did not render")
	}
	if err := a.send(time.Now()); err != nil {
		t.Fatal(err)
	}
	waitJobs(t, a, tt, 0)
	if !svc.lastDraft.Markdown || svc.lastDraft.Title != "周报" || svc.lastDraft.Text != "**加粗通知** `code`" {
		t.Fatalf("rich post send failed: %+v", svc.lastDraft)
	}
	if a.input.markdown || a.input.richPreview || a.people[a.active].title != "" {
		t.Fatalf("rich mode did not reset after send: md=%v prev=%v title=%q", a.input.markdown, a.input.richPreview, a.people[a.active].title)
	}
}

func TestUnclosedCodeFencePreventsEnterSend(t *testing.T) {
	if !protocol.HasUnclosedFence("```js\nconst a = 1") {
		t.Fatal("expected unclosed fence")
	}
	if protocol.HasUnclosedFence("```js\nconst a = 1\n```") {
		t.Fatal("closed fence should not report unclosed")
	}
}

func TestRemoteSearchDebouncedAndOpensDirectChat(t *testing.T) {
	svc := &batchBService{
		batchAService: batchAService{fakeService: fakeService{allow: true}},
		accountID:     "10086",
		results: []protocol.SearchResult{
			{ID: "9901", Kind: protocol.SearchUser, Title: "新同事", Summary: "产品部"},
			{ID: "8801", Kind: protocol.SearchGroup, Title: "远端项目群", Summary: "20 人"},
		},
		directChat: "77001",
		chatsByID: map[string]protocol.Chat{
			"77001": {ID: "77001", Name: "", SelfID: "10086", Type: im.Direct, Members: 2},
			"8801":  {ID: "8801", Name: "远端项目群", SelfID: "10086", Type: im.Group, Members: 20},
		},
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	a.sidebar.query = "新同事"
	tt.Frame()
	// Must debounce: no remote search immediately on first frame.
	if svc.searchCalls != 0 {
		t.Fatalf("remote search fired without debounce: %d", svc.searchCalls)
	}
	tt.Advance(remoteSearchDebounce + 50*time.Millisecond)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if svc.searchCalls != 1 || !tt.HasText("飞书联系人") || !tt.HasText("新同事") {
		t.Fatalf("debounced remote search failed: calls=%d", svc.searchCalls)
	}

	// Extra frames with same query must NOT re-trigger remote search.
	tt.Advance(time.Second)
	tt.Frame()
	if svc.searchCalls != 1 {
		t.Fatalf("duplicate remote search fired: %d", svc.searchCalls)
	}

	// Clicking colleague opens direct chat via PutChat.
	click(t, tt, "打开云端 新同事")
	waitJobs(t, a, tt, 0)
	if svc.openedUser != "9901" || a.active != "77001" || a.people["77001"] == nil || a.people["77001"].name != "新同事" {
		t.Fatalf("failed to open direct chat: user=%q active=%q person=%+v", svc.openedUser, a.active, a.people["77001"])
	}
}
