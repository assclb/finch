package desktop

import (
	"context"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type threadFeedService struct {
	fakeService
	threadReplies []im.Message
	rootMsg       im.Message
	fetchedRoot   bool
	fetchedTopic  bool
}

func (s *threadFeedService) List(_ context.Context, _, _ string) (protocol.Inbox, error) {
	return protocol.Inbox{
		Account: protocol.Account{ID: "me", Name: "我", CanSend: true},
		Chats: []protocol.Chat{
			{
				ID:       protocol.ThreadFeedIDPrefix + "th-1",
				Name:     "排查线上告警",
				SelfID:   "me",
				Type:     im.TopicGroup,
				Members:  2,
				Unread:   2,
				Position: 5,
				Thread:   true,
				ThreadFeed: &protocol.ThreadFeed{
					ThreadID:      "th-1",
					ParentChatID:  "grp-1",
					ParentName:    "灭霸",
					RootMessageID: "root-1",
					Subtitle:      "排查线上告警",
					ReplyCount:    5,
					LastPos:       4,
					UpdateTime:    1000,
				},
				Last: im.Message{
					ID: "rep-5", ChatID: "grp-1", ChatType: im.Group,
					From: "201", SenderName: "同事A", Direction: "in", Type: 4,
					Scope: "topic", Anchor: "th-1", Root: "root-1", ThreadID: "th-1", ThreadOnly: true,
					Content: "我刚在看日志", Created: 1000,
				},
			},
			{
				ID: "grp-1", Name: "灭霸", SelfID: "me", Type: im.Group, Members: 5, Position: 10,
				Last: im.Message{ID: "m-10", ChatID: "grp-1", ChatType: im.Group, From: "202", Direction: "in", Scope: "chat", Type: 4, Content: "群里消息", Created: 900, Position: 10},
			},
		},
	}, nil
}

func (s *threadFeedService) History(_ context.Context, chat protocol.Chat, _ string) (protocol.HistoryPage, error) {
	return protocol.HistoryPage{
		Messages: []im.Message{
			{ID: "m-10", ChatID: chat.ID, ChatType: im.Group, From: "202", Direction: "in", Scope: "chat", Type: 4, Content: "群里消息", Created: 900, Position: 10},
		},
	}, nil
}

func (s *threadFeedService) MessageByID(_ context.Context, id string) (im.Message, error) {
	s.fetchedRoot = true
	return s.rootMsg, nil
}

func (s *threadFeedService) TopicReplies(_ context.Context, _ protocol.Chat, _ im.Message) ([]im.Message, error) {
	s.fetchedTopic = true
	return s.threadReplies, nil
}

func TestThreadFeedCardOpenAndPush(t *testing.T) {
	svc := &threadFeedService{
		fakeService: fakeService{allow: true},
		rootMsg: im.Message{
			ID: "root-1", ChatID: "grp-1", ChatType: im.Group, From: "201", Direction: "in",
			Scope: "topic", Anchor: "th-1", ThreadID: "th-1", Type: 4, Content: "排查线上告警原文", Created: 500, Position: 3,
		},
		threadReplies: []im.Message{
			{
				ID: "rep-5", ChatID: "grp-1", ChatType: im.Group, From: "201", Direction: "in",
				Scope: "topic", Anchor: "th-1", Root: "root-1", ThreadID: "th-1", ThreadOnly: true,
				Type: 4, Content: "我刚在看日志", Created: 1000,
			},
		},
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	tt.Frame()

	// Default active chat skips thread feed card and selects the real group chat.
	if a.active != "grp-1" {
		t.Fatalf("expected initial active chat grp-1, got %q", a.active)
	}
	if !tt.HasText("话题") || !tt.HasText("排查线上告警") {
		t.Fatal("expected thread feed card with 话题 badge in sidebar")
	}

	// Visible filter behavior: shown in 全部 & 未读, hidden in 群聊 & 单聊.
	a.sidebar.filter = unreadFilter
	if vis := a.visible(); len(vis) != 1 || vis[0].ID != "thread:th-1" {
		t.Fatalf("expected thread card in 未读 filter, got %+v", vis)
	}
	a.sidebar.filter = groupFilter
	if vis := a.visible(); len(vis) != 1 || vis[0].ID != "grp-1" {
		t.Fatalf("expected only real group in 群聊 filter, got %+v", vis)
	}
	a.sidebar.filter = allFilter

	// Clicking the thread feed card opens the topic panel, clears unread, and loads root + replies.
	a.choose("thread:th-1")
	waitJobs(t, a, tt, 0)
	tt.Frame()
	if a.pane.name != "话题" || a.pane.topic.key != (messageRef{Chat: "grp-1", ID: "root-1"}) {
		t.Fatalf("expected topic panel open for root-1, pane=%q key=%+v", a.pane.name, a.pane.topic.key)
	}
	if a.people["thread:th-1"].unread != 0 || !svc.fetchedRoot || !svc.fetchedTopic {
		t.Fatalf("expected unread cleared & root/replies fetched: unread=%d root=%v topic=%v",
			a.people["thread:th-1"].unread, svc.fetchedRoot, svc.fetchedTopic)
	}
	if !tt.HasText("话题 · 灭霸") || !tt.HasText("我刚在看日志") {
		t.Fatal("expected topic panel header with parent group and loaded reply")
	}

	// Close topic panel, hide window, and push a new reply into th-1 -> bumps thread card + alerts!
	a.selectPanel("")
	a.hidden = true
	a.prefs.Alerts = true
	alerts := 0
	a.Notify = func(_, _ string, _ func()) { alerts++ }
	newReply := im.Message{
		ID: "rep-6", ChatID: "grp-1", ChatType: im.Group, From: "202", Direction: "in",
		Scope: "topic", Anchor: "th-1", Root: "root-1", ThreadID: "th-1", ThreadOnly: true,
		Type: 4, Content: "问题已定位", Created: 1100,
	}
	if err := a.applyPush([]im.Message{newReply}); err != nil {
		t.Fatal(err)
	}
	if a.chats[0].ID != "thread:th-1" || a.people["thread:th-1"].unread != 1 || alerts != 1 {
		t.Fatalf("expected thread card bumped with unread=1 & alert=1, got top=%s unread=%d alerts=%d",
			a.chats[0].ID, a.people["thread:th-1"].unread, alerts)
	}
	// Parent group chat remains untouched!
	if a.people["grp-1"].unread != 0 || a.live.inbox["grp-1"].last.Content != "群里消息" {
		t.Fatalf("parent group chat should stay untouched: unread=%d last=%q",
			a.people["grp-1"].unread, a.live.inbox["grp-1"].last.Content)
	}
}
