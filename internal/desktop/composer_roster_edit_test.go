package desktop

import (
	"context"
	"errors"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"github.com/egoist/mygo/ui"
)

func TestEnterToSendAndShiftEnterNewline(t *testing.T) {
	a, tt := screen(t)
	if a.Preferences().CmdEnterToSend {
		t.Fatal("default should be Enter to send")
	}
	click(t, tt, "输入消息")
	tt.Type("第一行")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行")
	tt.Frame()
	if got := a.people[a.active].draft; got != "第一行\n第二行" {
		t.Fatalf("Shift+Enter should insert newline, got %q", got)
	}
	before := len(a.chat.messages)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.chat.messages) != before+1 || a.chat.messages[len(a.chat.messages)-1].Content != "第一行\n第二行" {
		t.Fatalf("Enter did not send message, msgs=%d draft=%q", len(a.chat.messages), a.people[a.active].draft)
	}
	if a.people[a.active].draft != "" {
		t.Fatalf("draft not cleared after Enter send: %q", a.people[a.active].draft)
	}

	// Switch to Cmd+Enter mode: plain Enter should break the line instead of sending.
	click(t, tt, "偏好设置")
	click(t, tt, "开启⌘Enter 发送")
	click(t, tt, "关闭面板")
	click(t, tt, "输入消息")
	tt.Type("A")
	tt.Key(0, ui.KeyEnter)
	tt.Type("B")
	tt.Frame()
	if got := a.people[a.active].draft; got != "A\nB" {
		t.Fatalf("CmdEnterToSend mode should newline on Enter, got %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if a.people[a.active].draft != "" || a.chat.messages[len(a.chat.messages)-1].Content != "A\nB" {
		t.Fatalf("Cmd+Enter did not send in CmdEnterToSend mode")
	}
}

type batchAService struct {
	fakeService
	rosterCalls int
	roster      []protocol.ChatMember
	editCalls   int
	editFail    bool
	lastEdit    string
}

func (s *batchAService) Post(context.Context, protocol.Chat, protocol.Draft) (string, error) {
	return "om_posted", nil
}

func (s *batchAService) ChatMembers(context.Context, string, int64, string, int32) (protocol.ChatMembersPage, error) {
	s.rosterCalls++
	return protocol.ChatMembersPage{Members: s.roster}, nil
}

func (s *batchAService) Edit(_ context.Context, _ protocol.Chat, m im.Message, text string) (im.Message, error) {
	s.editCalls++
	s.lastEdit = text
	if s.editFail {
		return im.Message{}, errors.New("server rejected")
	}
	m.Content = text
	m.Updated = m.Created + 10
	return m, nil
}

func TestOnDemandChatRosterAndMentionAll(t *testing.T) {
	svc := &batchAService{
		fakeService: fakeService{allow: true},
		roster: []protocol.ChatMember{
			{ID: "301", Name: "沉默成员", Nickname: "小沉"},
			{ID: "302", Name: "另一位"},
		},
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	// Opening a group chat must NOT eagerly fetch full roster.
	if svc.rosterCalls != 0 {
		t.Fatalf("roster fetched eagerly: %d", svc.rosterCalls)
	}

	// Opening the @ mention picker fetches roster on demand and exposes @all.
	click(t, tt, "提及成员")
	waitJobs(t, a, tt, 0)
	if svc.rosterCalls != 1 {
		t.Fatalf("expected 1 on-demand roster fetch, got %d", svc.rosterCalls)
	}
	if !tt.HasText("小沉") || !tt.HasText("所有人") {
		t.Fatal("missing fetched group member or @all in live mention picker")
	}
	click(t, tt, "@所有人")
	tt.Frame()
	if got := a.people[a.active].draft; got != "@所有人 " {
		t.Fatalf("draft = %q, want @所有人 ", got)
	}
	if len(a.people[a.active].mentions) != 1 || a.people[a.active].mentions[0].UserID != "all" {
		t.Fatalf("mentions = %+v", a.people[a.active].mentions)
	}

	// Roster cache trims cleanly on TrimImages.
	for i := 0; i < 8; i++ {
		id := "chat-" + string(rune('a'+i))
		a.roster.serial++
		a.roster.chats[id] = &chatRoster{used: a.roster.serial}
	}
	a.TrimImages()
	if len(a.roster.chats) > trimRosterKeep {
		t.Fatalf("roster cache not trimmed: %d", len(a.roster.chats))
	}
}

func TestLiveEditMessage(t *testing.T) {
	svc := &batchAService{fakeService: fakeService{allow: true}}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	// Seed an outgoing message from self ("me") into the active group chat "a".
	orig := im.Message{
		ID:        "90001",
		ChatID:    "a",
		ChatName:  "测试工作群",
		ChatType:  im.Group,
		From:      "me",
		Direction: "out",
		Scope:     "chat",
		Type:      4,
		Position:  9,
		Created:   500,
		Content:   "原始正文",
	}
	if _, err := a.db.Save([]im.Message{orig}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Failure path keeps editor open and shows error.
	svc.editFail = true
	menuChoice(t, tt, "原始正文", "编辑消息")
	a.people["a"].edit.text = "修改后的正文"
	tt.Frame()
	click(t, tt, "保存修改")
	waitJobs(t, a, tt, 0)
	if a.people["a"].edit == nil || a.people["a"].edit.problem == "" {
		t.Fatal("failed edit should preserve draft and show error")
	}

	// Retry succeeds, updates SQLite and displays 已编辑.
	svc.editFail = false
	click(t, tt, "保存修改")
	waitJobs(t, a, tt, 0)
	if a.people["a"].edit != nil || svc.editCalls != 2 || svc.lastEdit != "修改后的正文" {
		t.Fatalf("live edit did not complete: calls=%d last=%q edit=%v", svc.editCalls, svc.lastEdit, a.people["a"].edit)
	}
	stored, err := a.db.Get("a", "90001")
	if err != nil || stored.Content != "修改后的正文" || stored.Updated <= stored.Created {
		t.Fatalf("stored message not updated: %+v err=%v", stored, err)
	}
	if !tt.HasText("修改后的正文") || !tt.HasText("已编辑") {
		t.Fatal("UI missing updated text or edited marker")
	}
}
