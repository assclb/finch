package desktop

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

type forwardAuditService struct {
	mu               sync.Mutex
	chats            []protocol.Chat
	pages            map[string][]im.Message
	searchResults    []protocol.SearchResult
	openedDirectChat map[string]string
	chatsByID        map[string]protocol.Chat
	profiles         map[string]protocol.Profile
	historyPositions []int32

	forwardCalls []struct {
		chat  protocol.Chat
		ids   []string
		merge bool
		keys  []string
	}
	sendCalls []struct {
		chatID string
		key    string
		text   string
	}

	failCommentOnce bool
	partialOnceChat string
	partialFailed   bool
}

func (s *forwardAuditService) List(_ context.Context, _, _ string) (protocol.Inbox, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	chats := make([]protocol.Chat, len(s.chats))
	for i, c := range s.chats {
		if c.SelfID == "" {
			c.SelfID = "me"
		}
		chats[i] = c
	}
	return protocol.Inbox{
		Account: protocol.Account{ID: "me", Name: "我", CanSend: true},
		Chats:   chats,
	}, nil
}

func (s *forwardAuditService) History(_ context.Context, c protocol.Chat, _ string) (protocol.HistoryPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.historyPositions = append(s.historyPositions, c.Position)
	return protocol.HistoryPage{Messages: append([]im.Message(nil), s.pages[c.ID]...)}, nil
}

func (s *forwardAuditService) ChatByID(_ context.Context, id string) (protocol.Chat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.chatsByID[id]; ok {
		if c.SelfID == "" {
			c.SelfID = "me"
		}
		return c, nil
	}
	return protocol.Chat{}, errors.New("not found")
}

func (s *forwardAuditService) Profiles(_ context.Context, ids []string) (map[string]protocol.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]protocol.Profile, len(ids))
	for _, id := range ids {
		if p, ok := s.profiles[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func (s *forwardAuditService) Search(_ context.Context, _ string, _ int32) ([]protocol.SearchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.searchResults), nil
}

func (s *forwardAuditService) OpenDirectChat(_ context.Context, userID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cid := s.openedDirectChat[userID]; cid != "" {
		return cid, nil
	}
	return "dm-" + userID, nil
}

func (s *forwardAuditService) Recall(context.Context, im.Message) error                     { return nil }
func (s *forwardAuditService) React(context.Context, protocol.Chat, string, string, bool) error { return nil }
func (s *forwardAuditService) ReadThrough(context.Context, protocol.Chat, int32, []string) (int, error) {
	return 0, nil
}

func (s *forwardAuditService) ForwardWithKeys(_ context.Context, chat protocol.Chat, ids []string, merge bool, keys []string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forwardCalls = append(s.forwardCalls, struct {
		chat  protocol.Chat
		ids   []string
		merge bool
		keys  []string
	}{chat, slices.Clone(ids), merge, slices.Clone(keys)})
	if !merge && s.partialOnceChat == chat.ID && !s.partialFailed && len(ids) >= 2 {
		s.partialFailed = true
		return []string{"ok-" + ids[0]}, errors.New("temporary failure on second message")
	}
	out := make([]string, len(keys))
	for i := range keys {
		out[i] = "fwd-" + chat.ID + "-" + keys[i]
	}
	return out, nil
}

func (s *forwardAuditService) Send(_ context.Context, chat protocol.Chat, key, _, text string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sendCalls = append(s.sendCalls, struct {
		chatID string
		key    string
		text   string
	}{chat.ID, key, text})
	if s.failCommentOnce {
		s.failCommentOnce = false
		return "", errors.New("temporary comment error")
	}
	return "sent-" + key, nil
}

func TestForwardOneWhileForwardPanelAlreadyOpen(t *testing.T) {
	svc := &forwardAuditService{
		chats: []protocol.Chat{
			{ID: "c1", Name: "研发群", Type: im.Group, Members: 4, Position: 2},
			{ID: "c2", Name: "测试群", Type: im.Group, Members: 3, Position: 1},
		},
		pages: map[string][]im.Message{
			"c1": {
				{ID: "m1", ChatID: "c1", Type: 4, Direction: "in", Scope: "chat", Position: 1, Created: 100, Content: "第一条消息"},
				{ID: "m2", ChatID: "c1", Type: 4, Direction: "in", Scope: "chat", Position: 2, Created: 101, Content: "第二条消息"},
			},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	// Open forward panel for m1, then switch directly to forwarding m2.
	a.forwardOne(a.chat.messages[0])
	tt.Frame()
	a.forwardOne(a.chat.messages[1])
	tt.Frame()

	if len(a.selection.rows) != 1 || a.selection.rows[0].ID != "m2" {
		t.Fatalf("expected selection to switch to m2 without clearing, got %+v", a.selection.rows)
	}
	click(t, tt, "转发给 测试群")
	tt.Frame()
	if a.pane.forward == nil || len(a.pane.forward.rows) != 1 || a.pane.forward.rows[0].ID != "m2" {
		t.Fatalf("expected confirm forward for m2, got %+v", a.pane.forward)
	}
}

func TestForwardRemoteGroupAndPeerDeduplication(t *testing.T) {
	svc := &forwardAuditService{
		chats: []protocol.Chat{
			{ID: "c1", Name: "源群", Type: im.Group, Members: 4, Position: 1},
			{ID: "dm-existing", Name: "张三", Type: im.Direct, PeerID: "u-zs", Members: 2, Position: 1},
		},
		pages: map[string][]im.Message{
			"c1": {
				{ID: "m1", ChatID: "c1", Type: 4, Direction: "in", Scope: "chat", Position: 1, Created: 100, Content: "同步给远端群"},
			},
		},
		searchResults: []protocol.SearchResult{
			{ID: "u-zs", Kind: protocol.SearchUser, Title: "张三", Summary: "已存在本地私聊应去重"},
			{ID: "remote-grp-9", Kind: protocol.SearchGroup, Title: "远端攻坚群", Summary: "18 人"},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	a.toggleSelection(a.chat.messages[0])
	a.selectPanel("转发")
	a.pane.query = "远端"
	tt.Frame()
	tt.Advance(450 * time.Millisecond)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	tt.Frame()

	// Existing direct chat peer must be deduplicated from remote results.
	if _, dup := tt.Find("远端转发 张三"); dup {
		t.Fatal("existing direct chat peer appeared duplicated in remote search results")
	}

	click(t, tt, "远端转发 远端攻坚群")
	tt.Frame()
	if a.pane.forward == nil || len(a.pane.forward.dests) != 1 || a.pane.forward.dests[0].chatID != "remote-grp-9" {
		t.Fatalf("clicking remote group failed to open confirmation: %+v", a.pane.forward)
	}
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)
	tt.Frame()

	svc.mu.Lock()
	defer svc.mu.Unlock()
	if len(svc.forwardCalls) != 1 {
		t.Fatalf("expected 1 forward call, got %+v", svc.forwardCalls)
	}
	if svc.forwardCalls[0].chat.ID != "remote-grp-9" || svc.forwardCalls[0].chat.Type != im.Group {
		t.Fatalf("expected remote group chat with Type=Group, got %+v", svc.forwardCalls[0].chat)
	}
	if a.selection.multi || len(a.selection.rows) != 0 {
		t.Fatalf("expected multi-selection cleared after remote forward, got multi=%v rows=%d", a.selection.multi, len(a.selection.rows))
	}
}

func TestForwardIgnoresMetadataOnlyUpdates(t *testing.T) {
	svc := &forwardAuditService{
		chats: []protocol.Chat{
			{ID: "c1", Name: "源群", Type: im.Group, Members: 4, Position: 1},
			{ID: "c2", Name: "目标群", Type: im.Group, Members: 3, Position: 1},
		},
		pages: map[string][]im.Message{
			"c1": {
				{ID: "m1", ChatID: "c1", Type: 4, Direction: "in", Scope: "chat", Position: 1, Created: 100, Content: "稳定正文"},
			},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	a.forwardOne(a.chat.messages[0])
	tt.Frame()
	click(t, tt, "转发给 目标群")
	tt.Frame()

	// Simulate background metadata sync (e.g., someone replied in topic, incrementing ThreadReplies).
	updated := a.chat.messages[0]
	updated.ThreadReplies = 3
	updated.SenderName = "补全昵称"
	if err := a.applyPush([]im.Message{updated}); err != nil {
		t.Fatal(err)
	}

	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)

	svc.mu.Lock()
	defer svc.mu.Unlock()
	if len(svc.forwardCalls) != 1 || a.active != "c2" {
		t.Fatalf("metadata-only update falsely blocked forward: calls=%d active=%q", len(svc.forwardCalls), a.active)
	}
}

func TestSingleTargetForwardCommentRetryDoesNotResendMessage(t *testing.T) {
	svc := &forwardAuditService{
		chats: []protocol.Chat{
			{ID: "c1", Name: "源群", Type: im.Group, Members: 4, Position: 1},
			{ID: "c2", Name: "目标群", Type: im.Group, Members: 3, Position: 1},
		},
		pages: map[string][]im.Message{
			"c1": {
				{ID: "m1", ChatID: "c1", Type: 4, Direction: "in", Scope: "chat", Position: 1, Created: 100, Content: "重要公告"},
			},
		},
		failCommentOnce: true,
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	a.forwardOne(a.chat.messages[0])
	tt.Frame()
	click(t, tt, "转发给 目标群")
	tt.Frame()
	a.pane.forward.comment = "请查收"
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)
	tt.Frame()

	if a.pane.forward == nil || a.live.retryForward == nil || !a.pane.forward.messagesSent {
		t.Fatalf("expected retryable comment failure state, forward=%+v retry=%+v", a.pane.forward, a.live.retryForward)
	}
	if _, hasChange := tt.Find("更换会话"); hasChange {
		t.Fatal("更换会话 must be hidden after forwarding has started")
	}

	click(t, tt, "重试未确认消息")
	waitJobs(t, a, tt, 0)

	svc.mu.Lock()
	defer svc.mu.Unlock()
	if len(svc.forwardCalls) != 1 {
		t.Fatalf("expected message forwarded only once, got %d calls", len(svc.forwardCalls))
	}
	if len(svc.sendCalls) != 2 || svc.sendCalls[0].key != svc.sendCalls[1].key {
		t.Fatalf("expected comment retried once with same idempotent key, got %+v", svc.sendCalls)
	}
	if a.active != "c2" || a.live.retryForward != nil {
		t.Fatalf("expected navigation to c2 and cleared retry state, active=%q retry=%v", a.active, a.live.retryForward)
	}
}

func TestMultiTargetPartialMessageRetryAdvancesPrefix(t *testing.T) {
	svc := &forwardAuditService{
		chats: []protocol.Chat{
			{ID: "c1", Name: "源群", Type: im.Group, Members: 4, Position: 2},
			{ID: "c2", Name: "目标A", Type: im.Group, Members: 3, Position: 1},
			{ID: "c3", Name: "目标B", Type: im.Group, Members: 3, Position: 1},
		},
		pages: map[string][]im.Message{
			"c1": {
				{ID: "m1", ChatID: "c1", Type: 4, Direction: "in", Scope: "chat", Position: 1, Created: 100, Content: "消息一"},
				{ID: "m2", ChatID: "c1", Type: 4, Direction: "in", Scope: "chat", Position: 2, Created: 101, Content: "消息二"},
			},
		},
		partialOnceChat: "c3",
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	a.toggleSelection(a.chat.messages[0])
	a.toggleSelection(a.chat.messages[1])
	a.selectPanel("转发")
	tt.Frame()
	click(t, tt, "多选转发 c2")
	click(t, tt, "多选转发 c3")
	tt.Frame()
	click(t, tt, "下一步转发")
	tt.Frame()
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)
	tt.Frame()

	// Must keep retryForward so closing the panel still surfaces the retry banner.
	if a.live.retryForward == nil {
		t.Fatal("expected retryForward set after partial multi-target failure")
	}
	if _, hasChange := tt.Find("更换会话"); hasChange {
		t.Fatal("更换会话 must be hidden after multi-target partial failure")
	}

	// Retry: c2 skipped, c3 only retries m2 with the original second CID.
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)

	svc.mu.Lock()
	defer svc.mu.Unlock()
	if len(svc.forwardCalls) != 3 {
		t.Fatalf("expected 3 total forward calls (c2, c3 partial, c3 suffix), got %+v", svc.forwardCalls)
	}
	c3First := svc.forwardCalls[1]
	c3Retry := svc.forwardCalls[2]
	if !slices.Equal(c3Retry.ids, []string{"m2"}) {
		t.Fatalf("expected c3 retry to send only unconfirmed suffix [m2], got %v", c3Retry.ids)
	}
	if len(c3First.keys) != 2 || len(c3Retry.keys) != 1 || c3Retry.keys[0] != c3First.keys[1] {
		t.Fatalf("expected c3 retry to reuse original second key, first=%v retry=%v", c3First.keys, c3Retry.keys)
	}
}

func TestLocalPreviewMultiTargetForward(t *testing.T) {
	a, tt := screen(t)
	a.forwardOne(a.chat.messages[0])
	tt.Frame()
	click(t, tt, "多选转发 lin")
	click(t, tt, "多选转发 yang")
	tt.Frame()
	click(t, tt, "下一步转发")
	tt.Frame()
	a.pane.forward.comment = "同步一下"
	click(t, tt, "确认转发")
	tt.Frame()

	if a.pane.forward != nil {
		t.Fatalf("local multi-target forward failed: warning=%q", a.pane.forward.warning)
	}
	linPage, err := a.db.Page(storage.Timeline{ChatID: "lin"}, nil, 5)
	if err != nil || len(linPage.Messages) == 0 || linPage.Messages[len(linPage.Messages)-1].Content != "同步一下" {
		t.Fatalf("expected forwarded message and comment in lin, got err=%v msgs=%+v", err, linPage.Messages)
	}
	yangPage, err := a.db.Page(storage.Timeline{ChatID: "yang"}, nil, 5)
	if err != nil || len(yangPage.Messages) == 0 || yangPage.Messages[len(yangPage.Messages)-1].Content != "同步一下" {
		t.Fatalf("expected forwarded message and comment in yang, got err=%v msgs=%+v", err, yangPage.Messages)
	}
}

func TestForwardRefreshesTargetPositionBeforeOpening(t *testing.T) {
	svc := &forwardAuditService{
		chats: []protocol.Chat{
			{ID: "c1", Name: "源群", Type: im.Group, Members: 4, Position: 1},
		},
		pages: map[string][]im.Message{
			"c1": {{ID: "m1", ChatID: "c1", Type: 4, Direction: "in", Scope: "chat", Position: 1, Created: 100, Content: "转发到远端新群"}},
			"remote-grp-9": {
				{ID: "m-new", ChatID: "remote-grp-9", Type: 4, Direction: "out", Scope: "chat", Position: 88, Created: 105, Content: "转发到远端新群"},
			},
		},
		searchResults: []protocol.SearchResult{
			{ID: "remote-grp-9", Kind: protocol.SearchGroup, Title: "远端新群"},
		},
		chatsByID: map[string]protocol.Chat{
			"remote-grp-9": {ID: "remote-grp-9", Name: "远端新群", Type: im.Group, Members: 9, Position: 88, HasMessages: true},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	a.forwardOne(a.chat.messages[0])
	a.pane.query = "远端新群"
	tt.Frame()
	tt.Advance(450 * time.Millisecond)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	tt.Frame()

	click(t, tt, "远端转发 远端新群")
	tt.Frame()
	click(t, tt, "确认转发")
	waitJobs(t, a, tt, 0)
	tt.Frame()

	if a.active != "remote-grp-9" {
		t.Fatalf("expected navigation to remote-grp-9, got %q", a.active)
	}
	if a.live.inbox["remote-grp-9"].chat.Position != 88 {
		t.Fatalf("expected hydrated Position=88 before fetch, got %d", a.live.inbox["remote-grp-9"].chat.Position)
	}
	if !tt.HasText("转发到远端新群") {
		t.Fatal("expected freshly forwarded message visible immediately in remote target chat")
	}
}

func TestNestedRecordLoadsProfilesAndEscapePopsStack(t *testing.T) {
	inner := im.Transcript("内层小组", []im.Message{
		{From: "777001", SenderName: "777001", Content: "内层结论", Created: 100},
	}, false)
	outer := im.Transcript("外层大群", []im.Message{inner}, false)
	outer.ID = "mf-outer"
	outer.ChatID = "c1"
	outer.Scope = "chat"
	outer.Direction = "in"
	outer.Created = 200
	outer.Position = 1

	svc := &forwardAuditService{
		chats: []protocol.Chat{{ID: "c1", Name: "主群", Type: im.Group, Members: 5, Position: 1}},
		pages: map[string][]im.Message{"c1": {outer}},
		profiles: map[string]protocol.Profile{
			"777001": {Name: "内层同学"},
		},
	}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	tt.Frame()

	click(t, tt, "查看聊天记录 mf-outer")
	tt.Frame()
	click(t, tt, "展开嵌套记录 内层小组的聊天记录")
	tt.Frame()
	waitJobs(t, a, tt, 0)
	tt.Frame()

	if !tt.HasText("内层同学") {
		t.Fatalf("expected nested transcript sender profile resolved, texts=%v", tt.Texts())
	}

	// Escape pops one level back to outer transcript instead of closing the whole panel.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pane.name != "聊天记录" || len(a.pane.record.stack) != 0 {
		t.Fatalf("expected Escape to pop nested record stack, pane=%q depth=%d", a.pane.name, len(a.pane.record.stack))
	}

	// System messages must not be selectable or forwardable.
	sys := im.Message{ID: "sys-1", ChatID: "c1", Type: im.SystemMessage, Content: "张三加入了群聊"}
	a.toggleSelection(sys)
	a.forwardOne(sys)
	if len(a.selection.rows) != 0 || a.pane.name == "转发" {
		t.Fatalf("system message should not enter selection or forward panel: rows=%d pane=%q", len(a.selection.rows), a.pane.name)
	}
}

func TestRecordMultipleVoiceItemsHaveIndependentPlayState(t *testing.T) {
	a, _ := screen(t)
	v1 := im.Message{
		ID: "mf-voice", ChatID: a.active, Type: im.AudioMessage,
		Attachment: &im.Attachment{Key: "aud-1", Duration: 3000},
	}
	v2 := im.Message{
		ID: "mf-voice", ChatID: a.active, Type: im.AudioMessage,
		Attachment: &im.Attachment{Key: "aud-2", Duration: 5000},
	}
	k1, k2 := voiceKeyFor(v1), voiceKeyFor(v2)
	if k1 == k2 {
		t.Fatalf("expected distinct voice keys for multiple audio items in one transcript: %+v", k1)
	}
	a.voice.mu.Lock()
	a.voice.key = k1
	a.voice.playing = true
	a.voice.mu.Unlock()

	_, p1, _ := a.voice.stateFor(k1)
	_, p2, _ := a.voice.stateFor(k2)
	if !p1 || p2 {
		t.Fatalf("expected only first voice item playing, got p1=%v p2=%v", p1, p2)
	}
	if !a.voice.activeForMessage(messageRef{Chat: a.active, ID: "mf-voice"}) {
		t.Fatal("expected activeForMessage to match outer transcript message for recall cleanup")
	}
	a.forgetRemoved([]im.Message{{ID: "mf-voice", ChatID: a.active, Removed: true}})
	if a.voice.activeForMessage(messageRef{Chat: a.active, ID: "mf-voice"}) {
		t.Fatal("expected outer transcript recall to stop playing inner voice item")
	}
}
