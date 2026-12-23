package desktop

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
)

func TestLocalDirectCandidatesOrderStable(t *testing.T) {
	a := &App{
		people: make(map[string]*contact),
		live:   &connection{inbox: make(map[string]*thread)},
	}
	for i := range 25 {
		chatID := fmt.Sprintf("c%02d", i)
		uid := fmt.Sprintf("u%02d", i)
		name := fmt.Sprintf("同事%02d", i)
		a.chats = append(a.chats, storage.ChatSummary{ID: chatID, Name: name})
		a.people[chatID] = &contact{name: name, members: 1}
		a.live.inbox[chatID] = &thread{peerID: uid}
	}
	first := a.localDirectCandidates("", map[string]bool{})
	if len(first) != 12 {
		t.Fatalf("expected 12 candidates, got %d", len(first))
	}
	for i := range 12 {
		want := fmt.Sprintf("u%02d", i)
		if first[i].id != want {
			t.Fatalf("expected recency order at %d: got %s, want %s", i, first[i].id, want)
		}
	}
	for range 30 {
		got := a.localDirectCandidates("", map[string]bool{})
		if !slices.Equal(got, first) {
			t.Fatalf("candidate order shuffled across frames: %+v vs %+v", got, first)
		}
	}
}

type groupManageTestService struct {
	batchAService
	added []string
}

func (s *groupManageTestService) CreateGroupChat(context.Context, string, string, []string) (string, error) {
	return "new-grp", nil
}
func (s *groupManageTestService) AddChatMembers(_ context.Context, _ string, ids []string) error {
	s.added = append(s.added, ids...)
	return nil
}
func (s *groupManageTestService) RemoveChatMembers(context.Context, string, []string) error {
	return nil
}
func (s *groupManageTestService) UpdateGroupChat(context.Context, string, protocol.GroupChatPatch) error {
	return nil
}

func TestProfileCardSendMessageNoCrash(t *testing.T) {
	svc := &groupManageTestService{batchAService: batchAService{fakeService: fakeService{allow: true}}}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	a.live.inbox["dm-201"] = &thread{
		peerID: "201",
		chat:   protocol.Chat{ID: "dm-201", Name: "张三", SelfID: "me", Type: im.Direct, Members: 2},
	}
	a.people["dm-201"] = &contact{name: "张三", members: 1}
	a.members.people = map[string]protocol.Profile{"201": {Name: "张三"}}
	m := im.Message{
		ID: "gmsg-1", ChatID: "a", ChatName: "测试工作群", ChatType: im.Group,
		From: "201", SenderName: "张三", Direction: "in", Scope: "chat", Type: 4,
		Position: 5, Created: 500, Content: "大家好",
	}
	if _, err := a.db.Save([]im.Message{m}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	click(t, tt, "打开名片 张三")
	tt.Frame()
	if !tt.HasText("发消息") {
		t.Fatal("profile popover did not open")
	}
	click(t, tt, "发消息")
	tt.Frame()
	if a.active != "dm-201" {
		t.Fatalf("expected active chat to switch to dm-201 without crashing, got %q", a.active)
	}
}

func TestGroupHeaderShowsMemberCountAndInvite(t *testing.T) {
	svc := &groupManageTestService{batchAService: batchAService{fakeService: fakeService{allow: true}}}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	a.people["a"].members = 25
	tt.Frame()
	if !tt.HasText("25") {
		t.Fatal("expected group header to show live member count 25")
	}
	click(t, tt, "邀请成员")
	tt.Frame()
	if a.pane.name != "会话信息" || !a.pane.groupEd.inviting {
		t.Fatalf("expected 邀请成员 to open 会话信息 with invite box open, pane=%q inviting=%v", a.pane.name, a.pane.groupEd.inviting)
	}
	if !tt.HasText("群成员（25）") {
		t.Fatal("expected member list header to show 群成员（25）")
	}
}
