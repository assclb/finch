package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

func TestNestedRecordBackDoesNotPanicWhenChildLongerThanParent(t *testing.T) {
	a, tt := screen(t)
	inner := im.Transcript("内层长记录", []im.Message{
		{From: "lin", SenderName: "林小满", Created: 100, Type: 4, Content: "第 1 条"},
		{From: "lin", SenderName: "林小满", Created: 101, Type: 4, Content: "第 2 条"},
		{From: "lin", SenderName: "林小满", Created: 102, Type: 4, Content: "第 3 条"},
	}, false)
	outer := im.Transcript("外层短记录", []im.Message{inner}, false)
	outer.ID = "rec-short-outer"
	outer.ChatID = "studio"
	outer.ChatName = "产品设计组"
	outer.ChatType = im.Group
	outer.Direction = "in"
	outer.Scope = "chat"
	outer.Created = 9999999996
	outer.Position = 96

	if _, err := a.db.Save([]im.Message{outer}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click(t, tt, "查看聊天记录 rec-short-outer")
	tt.Frame()
	click(t, tt, "展开嵌套记录 内层长记录的聊天记录")
	tt.Frame()
	// Returning from 3-row child to 1-row parent must not panic on next frames.
	click(t, tt, "返回上一层记录")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("外层短记录的聊天记录") {
		t.Fatal("expected parent record restored cleanly without panic")
	}
}

func TestSendAttemptPrepareDistinguishesSyncToChat(t *testing.T) {
	var attempt sendAttempt
	first := attempt.prepare(protocol.Draft{Root: "r1", Parent: "r1", InThread: true, SyncToChat: true, Text: "同步回复"})
	second := attempt.prepare(protocol.Draft{Root: "r1", Parent: "r1", InThread: true, SyncToChat: false, Text: "同步回复"})
	if first.Key == second.Key || second.SyncToChat {
		t.Fatalf("expected SyncToChat change to produce a new draft without SyncToChat: first=%+v second=%+v", first, second)
	}
}

func TestHideActiveGroupWithOpenTopicDoesNotPanic(t *testing.T) {
	svc := &topNoticeFakeService{
		allow: true,
		chats: []protocol.Chat{
			{ID: "g1", Name: "待隐藏群", Type: im.Group, Members: 4, Position: 1},
			{ID: "g2", Name: "保留群", Type: im.Group, Members: 3, Position: 1},
		},
		pages: map[string][]im.Message{
			"g1": {{ID: "m1", ChatID: "g1", ChatName: "待隐藏群", ChatType: im.Group, From: "u2", Direction: "in", Type: 4, Content: "话题根消息", Position: 1, Created: 1000, Scope: "chat"}},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	a.openTopic(a.chat.messages[0])
	tt.Frame()

	// Removing the active group while its topic panel is open must not dereference nil contact.
	a.removeChatLocally("g1")
	tt.Frame()
	if a.active != "g2" {
		t.Fatalf("expected fallback to g2, got %q", a.active)
	}
}

func TestCloudLibraryTabSwitchDoesNotDeadlockBusy(t *testing.T) {
	block := make(chan struct{})
	svc := &blockingSearchService{
		topNoticeFakeService: topNoticeFakeService{
			allow: true,
			chats: []protocol.Chat{{ID: "g1", Name: "素材群", Type: im.Group, Members: 5, Position: 1}},
			msgByID: map[string]im.Message{
				"f1": {
					ID: "f1", ChatID: "g1", Type: im.FileMessage, Created: 1700000000, Scope: "chat",
					Attachment: &im.Attachment{Key: "fk1", Name: "需求.pdf", Size: 1024},
				},
			},
			searchPages: map[string]protocol.ChatSearchPage{
				"": {Hits: []protocol.ChatSearchHit{{MessageID: "f1", ChatID: "g1", MsgType: im.FileMessage}}},
			},
		},
		blockFirst: block,
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	click(t, tt, "会话附件")
	tt.Frame()
	click(t, tt, "加载云端历史")
	tt.Frame()
	// Switch to 文件 tab while first request is still blocked, then unblock.
	click(t, tt, "文件")
	tt.Frame()
	close(block)
	waitJobs(t, a, tt, 0)
	tt.Frame()
	if a.pane.library.cloudBusy {
		t.Fatal("cloudBusy remained stuck after tab switch")
	}
	click(t, tt, "加载云端历史")
	waitJobs(t, a, tt, 0)
	tt.Frame()
	if !tt.HasText("需求.pdf") {
		t.Fatal("expected new tab to load cloud history cleanly after tab switch")
	}
}

type blockingSearchService struct {
	topNoticeFakeService
	blockFirst chan struct{}
	calls      int
}

func (b *blockingSearchService) SearchChatMessages(ctx context.Context, filter protocol.ChatSearchFilter) (protocol.ChatSearchPage, error) {
	b.mu.Lock()
	b.calls++
	n := b.calls
	b.mu.Unlock()
	if n == 1 && b.blockFirst != nil {
		<-b.blockFirst
	}
	return b.topNoticeFakeService.SearchChatMessages(ctx, filter)
}

func TestCodeHighlightLinearOnLargeBlock(t *testing.T) {
	large := strings.Repeat("x+", 6000) + "y"
	spans := highlightCodeSpans(large, "go", false, ui.Color{})
	if len(spans) != 1 || spans[0].Text != large {
		t.Fatalf("expected single coalesced plain span, got %d spans", len(spans))
	}
}

func TestComplexRichPostIsNotLossyEditable(t *testing.T) {
	postWithCode := im.Message{
		ID: "p1", ChatID: "c1", Direction: "out", Type: 2,
		Content:   "标题\nfmt.Println(1)",
		Fragments: []im.Fragment{{Start: 0, End: 6, Heading: true}, {Start: 7, End: 21, Code: true}},
	}
	if editable(postWithCode) {
		t.Fatal("Post with code block must not be lossy-editable")
	}
	simplePost := im.Message{
		ID: "p2", ChatID: "c1", Direction: "out", Type: 2,
		Content:   "标题\n普通正文",
		Fragments: []im.Fragment{{Start: 0, End: 6, Heading: true}},
	}
	if !editable(simplePost) {
		t.Fatal("simple Post with heading + plain text should remain editable")
	}
}

func TestMultiTargetForwardRetrySkipsSucceededDestinations(t *testing.T) {
	svc := &partialForwardService{
		topNoticeFakeService: topNoticeFakeService{
			allow: true,
			chats: []protocol.Chat{
				{ID: "c1", Name: "源群", Type: im.Group, Members: 4, Position: 1},
				{ID: "c2", Name: "目标A", Type: im.Group, Members: 4, Position: 1},
				{ID: "c3", Name: "目标B", Type: im.Group, Members: 4, Position: 1},
			},
			pages: map[string][]im.Message{
				"c1": {{ID: "m1", ChatID: "c1", ChatName: "源群", ChatType: im.Group, From: "u2", Direction: "in", Type: 4, Content: "消息正文", Position: 1, Created: 1000, Scope: "chat"}},
			},
		},
		failOnceChat: "c3",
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
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)
	tt.Frame()

	// Retry: must NOT re-send to c2, only retry c3 with the exact same CID key.
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)
	tt.Frame()

	svc.mu.Lock()
	defer svc.mu.Unlock()
	if svc.counts["c2"] != 1 || svc.counts["c3"] != 2 {
		t.Fatalf("expected c2 sent once and c3 attempted twice, got %+v", svc.counts)
	}
	if len(svc.c3Keys) != 2 || svc.c3Keys[0] != svc.c3Keys[1] {
		t.Fatalf("expected stable CID on retry for c3, got %v", svc.c3Keys)
	}
}

type partialForwardService struct {
	topNoticeFakeService
	failOnceChat string
	counts       map[string]int
	c3Keys       []string
}

func (p *partialForwardService) ForwardWithKeys(_ context.Context, chat protocol.Chat, ids []string, merge bool, keys []string) ([]string, error) {
	p.mu.Lock()
	if p.counts == nil {
		p.counts = map[string]int{}
	}
	p.counts[chat.ID]++
	n := p.counts[chat.ID]
	if chat.ID == "c3" && len(keys) > 0 {
		p.c3Keys = append(p.c3Keys, keys[0])
	}
	p.mu.Unlock()
	if chat.ID == p.failOnceChat && n == 1 {
		return nil, errors.New("temporary timeout")
	}
	return []string{"fwd-" + chat.ID}, nil
}
