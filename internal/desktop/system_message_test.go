package desktop

import (
	"testing"

	"finch/internal/im"
)

func TestSystemMessageRendersCenteredWithResolvedMember(t *testing.T) {
	a, tt := connected(t, &summaryFeed{})
	t.Cleanup(a.CloseMedia)
	tt.SetSize(1060, 680)
	waitJobs(t, a, tt, 0)

	sys := im.Message{
		ChatID:     "a",
		ID:         "sys-top",
		Scope:      "chat",
		From:       "1",
		SenderName: "1",
		Direction:  "in",
		Created:    30,
		Position:   30,
		Type:       im.SystemMessage,
		Content:    "202 置顶了一条消息",
		Fragments:  []im.Fragment{{Start: 0, End: 3, MentionID: "202"}},
	}
	if _, err := a.db.Sync([]im.Message{sys}); err != nil {
		t.Fatal(err)
	}
	if err := a.load("a", "", ""); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitJobs(t, a, tt, 0)

	if !tt.HasText("小周 置顶了一条消息") {
		t.Fatalf("expected resolved system notice text, members=%+v", a.members.people)
	}
	if tt.HasText("群成员") || tt.HasText("[系统消息]") || tt.HasText("202 置顶了一条消息") {
		t.Fatal("system message should not show raw numeric ID, placeholder, or 群成员 sender label")
	}

	// Self mention in system message renders as "你".
	selfSys := sys
	selfSys.ID = "sys-self"
	selfSys.Content = a.live.account.ID + " 移除了置顶内容"
	selfSys.Fragments = []im.Fragment{{Start: 0, End: len(a.live.account.ID), MentionID: a.live.account.ID}}
	if got := a.systemMessageText(selfSys); got != "你 移除了置顶内容" {
		t.Fatalf("expected self system notice to use 你, got %q", got)
	}
}
