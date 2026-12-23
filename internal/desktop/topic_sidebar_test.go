package desktop

import (
	"context"
	"slices"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

type discussionService struct {
	fakeService
	pins []string
	fail bool
	gate chan struct{}
}

func (s *discussionService) Post(context.Context, protocol.Chat, protocol.Draft) (string, error) {
	panic("unexpected send")
}
func (s *discussionService) Shortcuts(context.Context) ([]string, error) {
	if s.fail {
		return nil, context.DeadlineExceeded
	}
	return slices.Clone(s.pins), nil
}
func (s *discussionService) History(ctx context.Context, c protocol.Chat, token string) (protocol.HistoryPage, error) {
	page, err := s.fakeService.History(ctx, c, token)
	if c.ID == "a" {
		m := &page.Messages[0]
		m.Scope, m.ThreadID, m.Anchor, m.ThreadReplies = "topic", "demo-topic", m.ID, 2
		m.SenderName, m.Content = "陈可", "发布前还需要补哪几项检查？"
	}
	return page, err
}
func (s *discussionService) TopicReplies(ctx context.Context, c protocol.Chat, m im.Message) ([]im.Message, error) {
	if s.gate != nil {
		select {
		case <-s.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	var rows []im.Message
	for i, body := range []string{"验证消息列表的阅读位置。", "我来确认深色模式。"} {
		rows = append(rows, im.Message{ChatID: c.ID, ChatType: c.Type, ID: "reply-" + number(i), Type: 4, Direction: "in", SenderName: "陈可", Root: m.ID, Parent: m.ID, Scope: "topic", ThreadOnly: true, Anchor: m.ThreadID, Content: body, Created: 21 + int64(i)})
	}
	return rows, nil
}

func TestRemotePinsAndDiscussion(t *testing.T) {
	s := &discussionService{fakeService: fakeService{allow: true}, pins: []string{"b", "a"}}
	a, tt := connected(t, s)
	tt.SetSize(1120, 730)
	waitJobs(t, a, tt, 0)
	if !slices.Equal(a.pinIDs(), s.pins) || a.people["a"].pinned {
		t.Fatal("remote rank leaked into local state")
	}
	a.people["b"].togglePin()
	s.fail = true
	a.refreshShortcuts()
	waitJobs(t, a, tt, 0)
	if !slices.Equal(a.pinIDs(), s.pins) || !a.live.shortcuts.failed {
		t.Fatal("refresh erased pins")
	}
	s.fail = false
	s.pins = []string{"a"}
	a.refreshShortcuts()
	waitJobs(t, a, tt, 0)
	if !slices.Equal(a.pinIDs(), []string{"a", "b"}) {
		t.Fatal("lost local pin")
	}
	a.people["a"].draft = "会话草稿"
	click(t, tt, "2 条回复")
	waitJobs(t, a, tt, 0)
	tt.Frame()
	if len(a.chat.rows) != 1 || len(a.chat.messages) != 1 || len(a.pane.topic.page.Messages) != 2 || len(a.chat.previews["msga"]) != 2 || !tt.HasText("回复话题") {
		t.Fatal("side panel or preview missing")
	}
	if _, ok := tt.Find("输入消息"); !ok {
		t.Fatal("chat composer missing")
	}
	click(t, tt, "话题回复输入框")
	tt.Type("话题草稿")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pane.name != "" || a.people["a"].draft != "会话草稿" || a.people["a"].topicDrafts["msga"].Text != "话题草稿" {
		t.Fatal("draft isolation failed")
	}
}

func TestCloseDiscussionWhileLoading(t *testing.T) {
	s := &discussionService{gate: make(chan struct{})}
	a, tt := connected(t, s)
	waitJobs(t, a, tt, 0)
	click(t, tt, "2 条回复")
	click(t, tt, "关闭面板")
	close(s.gate)
	waitJobs(t, a, tt, 0)
	if a.pane.name != "" || a.chat.replyCounts["msga"] != 0 {
		t.Fatal("closed topic received stale results")
	}
}

func TestLongGroupTopic(t *testing.T) {
	a, tt := screen(t)
	m := a.chat.messages[len(a.chat.messages)-1]
	m.Content = "预发布环境的文件预览有时打不开。\n\n出现时间　周二 16:30\n复现步骤　从消息列表打开附件，再切换到另一条会话。\n\n截图和录屏都在这里，麻烦大家在这个话题下补充测试结果。"
	m.Scope, m.Anchor, m.ThreadID, m.ThreadReplies = "topic", m.ID, "t", 1
	r := m
	r.ID, r.Root, r.Parent, r.Anchor, r.ThreadReplies = "testreply", m.ID, m.ID, "t", 0
	r.SenderName, r.Content, r.Created = "陆扬", "在小窗口复现了，切换会话后再打开附件就恢复了。我再用默认窗口试一下。", m.Created+1
	if _, err := a.db.Sync([]im.Message{m, r}); err != nil {
		t.Fatal(err)
	}
	if err := a.open(m.ChatID); err != nil {
		t.Fatal(err)
	}
	a.prefs.Dark = true
	tt.SetSize(1280, 810)
	tt.Frame()
	tt.Frame()
	snapshot(t, tt, "topic-post")
	click(t, tt, "1 条回复")
	tt.Frame()
	snapshot(t, tt, "dark-sidebar")
	if a.pane.topic.key.ID != m.ID || len(a.pane.topic.page.Messages) != 1 {
		t.Fatal("wrong discussion")
	}
}
