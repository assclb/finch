package desktop

import (
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

func TestHasCandidateAtSkipsEmails(t *testing.T) {
	if hasCandidateAt("contact foo@example.com or a_b@test.cn") {
		t.Fatal("email addresses must not trigger inferred mention scanning")
	}
	if !hasCandidateAt("@张三 看下") || !hasCandidateAt("请 @李四 确认") || !hasCandidateAt("你好，@王五") {
		t.Fatal("expected valid mention candidates to return true")
	}
}

func TestVirtualizedSidebarAndGroupMemberListRender(t *testing.T) {
	chats := make([]protocol.Chat, 0, 40)
	for i := 0; i < 40; i++ {
		chats = append(chats, protocol.Chat{
			ID:       "g" + number(i),
			Name:     "研发群 " + number(i),
			Type:     im.Group,
			Members:  25,
			Position: 1,
		})
	}
	svc := &topNoticeFakeService{allow: true, chats: chats}
	a, tt := connected(t, svc)
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)
	tt.Frame()
	if !tt.HasText("研发群 0") {
		t.Fatal("expected top virtualized chat row visible")
	}
	// Open group info panel with a large synthetic member roster and ensure it renders cleanly.
	members := make([]colleague, 0, 150)
	for i := 0; i < 150; i++ {
		members = append(members, colleague{id: number(10000 + i), name: "成员" + number(i)})
	}
	if a.roster.chats == nil {
		a.roster.chats = map[string]*chatRoster{}
	}
	a.roster.chats[a.active] = &chatRoster{members: members, loaded: true}
	click(t, tt, "会话信息")
	tt.Frame()
	if !tt.HasText("成员0") {
		t.Fatal("expected virtualized group member list to display visible members")
	}
}
