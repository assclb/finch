package desktop

import (
	"context"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type liveProfileService struct {
	batchBService
	profiles map[string]protocol.Profile
}

func (s *liveProfileService) Profiles(_ context.Context, ids []string) (map[string]protocol.Profile, error) {
	out := make(map[string]protocol.Profile, len(ids))
	for _, id := range ids {
		if p, ok := s.profiles[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func TestLiveAvatarOpensProfileCardAndActions(t *testing.T) {
	svc := &liveProfileService{
		batchBService: batchBService{
			batchAService: batchAService{
				fakeService: fakeService{allow: true},
				roster:      []protocol.ChatMember{{ID: "201", Name: "张三"}},
			},
			accountID:  "10086",
			directChat: "dm-201",
			chatsByID: map[string]protocol.Chat{
				"dm-201": {ID: "dm-201", Name: "", SelfID: "10086", Type: im.Direct, Members: 2},
			},
		},
		profiles: map[string]protocol.Profile{
			"201": {
				Name:     "张三",
				EnName:   "zhang san",
				Bio:      "认真搬砖",
				Status:   "会议中",
				TimeZone: "Asia/Shanghai",
			},
		},
	}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	msg := im.Message{
		ID:         "m-201",
		ChatID:     "a",
		ChatName:   "测试工作群",
		ChatType:   im.Group,
		From:       "201",
		SenderName: "张三",
		Direction:  "in",
		Scope:      "chat",
		Type:       4,
		Position:   9,
		Created:    700,
		Content:    "大家好",
	}
	if _, err := a.db.Save([]im.Message{msg}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Click sender avatar to open floating profile popover without replacing chat view.
	click(t, tt, "打开名片 张三")
	waitJobs(t, a, tt, 0)
	if a.pane.name != "" || a.profileCard.userID != "201" || !tt.HasText("认真搬砖") || !tt.HasText("会议中") || !tt.HasText("Asia/Shanghai") {
		t.Fatalf("floating profile popover did not load cleanly: pane=%q card=%+v", a.pane.name, a.profileCard)
	}
	// Chat message remains visible behind the floating card!
	if !tt.HasText("大家好") {
		t.Fatal("chat timeline was hidden behind profile card")
	}

	// Mention button from popover inserts @张三 into group composer and closes popover.
	click(t, tt, "在群里 @张三")
	tt.Frame()
	if a.people["a"].draft != "@张三 " || a.profileCard.anchorKey != "" {
		t.Fatalf("draft=%q card=%+v", a.people["a"].draft, a.profileCard)
	}

	// Re-open popover and click 发消息 to open direct chat.
	click(t, tt, "打开名片 张三")
	waitJobs(t, a, tt, 0)
	click(t, tt, "发消息")
	waitJobs(t, a, tt, 0)
	if svc.openedUser != "201" || a.active != "dm-201" || a.profileCard.anchorKey != "" {
		t.Fatalf("failed to open direct chat from popover: user=%q active=%q card=%+v", svc.openedUser, a.active, a.profileCard)
	}
}
